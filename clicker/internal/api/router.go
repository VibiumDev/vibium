package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vibium/clicker/internal/bidi"
	"github.com/vibium/clicker/internal/browser"
	"github.com/vibium/clicker/internal/speech"
	"github.com/vibium/clicker/internal/webbotauth"
)

// DefaultTimeout is the default timeout for element resolution and actionability checks.
const DefaultTimeout = 30 * time.Second

// A healthy client drains its pipe in microseconds; a Send this slow means
// events are queuing behind a reader that has stalled. Well above scheduler
// jitter on a loaded CI runner so the log stays quiet in healthy runs.
const slowClientSend = time.Second

// BrowserSession represents a browser session connected to a client.
type BrowserSession struct {
	modelMu      sync.RWMutex
	modelContext context.Context         // guarded by mu; scoped to a serialized Check run
	modelReplies map[int]chan modelReply // internal Go calls, not another transport

	LaunchResult *browser.LaunchResult
	BidiConn     *bidi.Connection
	Client       ClientTransport
	ownsRemote   bool // remote session was created here, so closeSession ends it
	// classicSession is set when the connect URL was a classic WebDriver HTTP
	// endpoint and this router created the session there. Grids release the
	// slot on DELETE, so closeSession must delete it.
	classicSession *bidi.ClassicSession
	mu             sync.Mutex
	closed         bool
	stopChan       chan struct{}

	// Internal command tracking for vibium: extension commands
	internalCmds map[int]chan json.RawMessage
	// IDs of internal commands that timed out. A late response for one of
	// these must be dropped, but it cannot be recognised by magnitude: the
	// client owns its own id space and may legitimately use large numbers
	// (vibium pipe --connect starts its internal ids at 1000000, so a nested
	// router's commands were being swallowed here — #158).
	abandonedInternal map[int]struct{} // id -> response channel
	// Forwarded client commands are renumbered from nextInternalID before
	// they reach the browser, so a client id can never collide with an
	// in-flight internal command in the browser's single id namespace — a
	// nested vibium client numbers its commands from the same base (#723).
	// browser-side id -> the client's original id, restored on the response.
	forwardedIDs   map[int]int
	internalCmdsMu sync.Mutex
	nextInternalID int

	// WebSocket monitoring state
	wsPreloadScriptID string // "" if not installed
	// name -> preload script id, so page.expose survives navigation and a
	// repeated expose replaces its script instead of stacking a new one.
	exposedPreloadIDs map[string]string
	wsSubscribed      bool // whether script.message is subscribed

	// Download support
	downloadDir string // temp dir for downloads, cleaned up on close

	// Clock support
	clockPreloadScriptID string // "" if not installed

	// Say and listen, and what each recorded speech step's after event
	// carries, by call id.
	speech         *Speech
	speechOutcomes map[string]speechOutcome

	activeContext string // last context foregrounded for pointer input; "" = unknown

	// First-exchange instrumentation (#397): a session whose first command
	// is never answered looks identical in the logs to one that never
	// received a command at all. One line when the first command arrives and
	// one when the first response leaves name the wedged side.
	connectedAt   time.Time
	firstCommand  int32 // atomic; 1 = first client command logged
	firstResponse int32 // atomic; 1 = first response to the client logged

	// prompts records which contexts have an open user prompt, so a command
	// Chrome will not answer fails immediately instead of timing out.
	prompts *PromptTracker
	// dialogManual holds the contexts vibium:dialog.setPolicy has marked
	// "manual" because a client page has its own dialog handlers. A prompt in
	// any other context is dismissed by the router as it opens, so no client
	// implements that default itself (#446). Entries for destroyed contexts
	// are inert: context ids are never reused.
	dialogManual map[string]struct{}
	routes       *routeRegistry
	captures     *captureRegistry
	navigations  *NavigationTracker
	network      *NetworkTracker
	downloads    *downloadRegistry

	// Serializes recording start/stop across their async handlers (the
	// video screencast negotiation spans several browser commands).
	recordingMu sync.Mutex

	// Recording support
	recorder           *Recorder
	lastContext        string     // last browsing context resolved by a command
	lastURL            string     // last known page URL, updated from load/navigation events
	refs               RefTables  // @eN tables, one per browsing context
	lastElementBox     *BoxInfo   // last resolved element box, for recording
	screenshotInFlight int32      // atomic; 1 = screenshot capture in progress
	handlerScreenshot  int32      // atomic; 1 = handler already captured filmstrip screenshot
	dispatchMu         sync.Mutex // serializes dispatch goroutines so screenshots capture correct page state
}

func (s *BrowserSession) beginRecordingOperation() bool {
	s.recordingMu.Lock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		s.recordingMu.Unlock()
		return false
	}
	return true
}

func (s *BrowserSession) endRecordingOperation() {
	s.recordingMu.Unlock()
}

// SetLastElementBox stores the bounding box of the last resolved element for recording.
func (s *BrowserSession) SetLastElementBox(box *BoxInfo) {
	s.mu.Lock()
	s.lastElementBox = box
	s.mu.Unlock()
}

// BiDi command structure for parsing incoming messages
type bidiCommand struct {
	modelDone   chan struct{}
	modelCallID *string

	ID     int                    `json:"id"`
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

// BiDi response structure for sending responses (follows WebDriver BiDi spec)
type bidiResponse struct {
	ID      int         `json:"id"`
	Type    string      `json:"type"` // "success" or "error"
	Result  interface{} `json:"result,omitempty"`
	Error   string      `json:"error,omitempty"`
	Message string      `json:"message,omitempty"`
}

// Router manages browser sessions for connected clients.
type Router struct {
	sessions       sync.Map // map[uint64]*BrowserSession (client ID -> session)
	engine         string
	headless       bool
	connectURL     string
	connectHeaders http.Header
	connectCaps    map[string]interface{} // extra alwaysMatch capabilities for classic endpoints
	browserArgs    []string               // extra engine flags for a locally launched browser (#640)
	userDataDir    string                 // persistent profile dir for a locally launched browser (#715)
	// signer, when set, signs every outgoing request with Web Bot Auth so a
	// site in Cloudflare's Verified Bots program can recognize the agent (#28).
	// nil disables signing and leaves the request path untouched.
	signer *webbotauth.Signer

	// sessionless serves say and listen to a client with no session, from
	// one Speech kept for the router's life.
	sessionless bool
	speechMu    sync.Mutex
	speech      *Speech
}

// SetBrowserArgs sets extra engine command-line flags applied to a locally
// launched browser. Call once before any client connects. No effect in
// connect mode, where the browser is someone else's.
func (r *Router) SetBrowserArgs(args []string) { r.browserArgs = args }

// SetUserDataDir sets a persistent profile directory for a locally launched
// browser (#715). Same contract as SetBrowserArgs.
func (r *Router) SetUserDataDir(dir string) { r.userDataDir = dir }

// NewRouter creates a new router. Web Bot Auth signing turns on here, from the
// environment, so every entry path that builds a router (pipe, daemon, serve,
// mcp) enables it the same way with no per-path plumbing (#28).
func NewRouter(engine string, headless bool, connectURL string, connectHeaders http.Header, connectCaps map[string]interface{}) *Router {
	return &Router{
		engine:         engine,
		headless:       headless,
		connectURL:     connectURL,
		connectHeaders: connectHeaders,
		connectCaps:    connectCaps,
		signer:         webBotAuthSignerFromEnv(),
	}
}

// SetWebBotAuthSigner overrides the signer (tests set a known key).
func (r *Router) SetWebBotAuthSigner(s *webbotauth.Signer) { r.signer = s }

// webBotAuthSignerFromEnv builds a signer when VIBIUM_WEB_BOT_AUTH_KEY is set,
// or nil when it is not. A key that is set but unreadable is reported loudly
// and signing stays off: the browser still works, but the operator sees why
// their requests are going unsigned rather than the binary refusing to start.
func webBotAuthSignerFromEnv() *webbotauth.Signer {
	keyPath := os.Getenv("VIBIUM_WEB_BOT_AUTH_KEY")
	if keyPath == "" {
		return nil
	}
	signer, err := webbotauth.LoadSigner(keyPath, os.Getenv("VIBIUM_WEB_BOT_AUTH_DIRECTORY"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[router] web-bot-auth disabled: %v\n", err)
		return nil
	}
	fmt.Fprintf(os.Stderr, "[router] web-bot-auth signing enabled (keyid %s)\n", signer.KeyID())
	return signer
}

// OnClientConnect is called when a new client connects.
// It launches a browser (or connects to a remote one) and establishes a BiDi connection.
func (r *Router) OnClientConnect(client ClientTransport) {
	var launchResult *browser.LaunchResult
	var bidiConn *bidi.Connection
	var ownsRemoteSession bool
	var classicSession *bidi.ClassicSession
	var err error

	if r.connectURL != "" {
		// Remote mode: connect to an existing BiDi endpoint and create a session
		fmt.Fprintf(os.Stderr, "[router] Connecting to remote browser for client %d: %s\n", client.ID(), bidi.RedactURL(r.connectURL))

		// http(s) URLs are classic WebDriver endpoints: create a session
		// there first and connect to the BiDi URL it hands back.
		var wsURL string
		wsURL, classicSession, err = bidi.ResolveEndpoint(r.connectURL, r.connectHeaders, r.connectCaps)

		if err == nil {
			// Handshake without a bidi.Client: this router reads the connection
			// itself in routeBrowserToClient, so no client reader may own it.
			bidiConn, err = bidi.ConnectWithHeaders(wsURL, r.connectHeaders)
		}
		if err == nil {
			var session *bidi.RemoteSession
			if session, err = bidi.AttachOrNewSessionOnConn(bidiConn, wsURL, map[string]interface{}{}); err != nil {
				bidiConn.Close()
			} else {
				ownsRemoteSession = session.Created
			}
		}
		if err != nil {
			classicSession.Delete()
			fmt.Fprintf(os.Stderr, "[router] Failed to connect to remote browser for client %d: %v\n", client.ID(), err)
			client.Send(fmt.Sprintf(`{"error":{"code":-32000,"message":"Failed to connect to remote browser: %s"}}`, err.Error()))
			client.Close()
			return
		}

		fmt.Fprintf(os.Stderr, "[router] Remote BiDi connection established for client %d\n", client.ID())
	} else {
		// Local mode: launch a browser
		fmt.Fprintf(os.Stderr, "[router] Launching browser for client %d...\n", client.ID())

		launchResult, err = browser.Launch(browser.LaunchOptions{
			Engine:      r.engine,
			Headless:    r.headless,
			Args:        r.browserArgs,
			UserDataDir: r.userDataDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "[router] Failed to launch browser for client %d: %v\n", client.ID(), err)
			client.Send(fmt.Sprintf(`{"error":{"code":-32000,"message":"Failed to launch browser: %s"}}`, err.Error()))
			client.Close()
			return
		}

		// Use BiDi connection from launch if available, otherwise connect via WebSocket URL
		if launchResult.BidiConn != nil {
			bidiConn = launchResult.BidiConn
			fmt.Fprintf(os.Stderr, "[router] Browser launched for client %d (BiDi session)\n", client.ID())
		} else {
			fmt.Fprintf(os.Stderr, "[router] Browser launched for client %d, WebSocket: %s\n", client.ID(), launchResult.WebSocketURL)

			bidiConn, err = bidi.Connect(launchResult.WebSocketURL)
			if err != nil {
				fmt.Fprintf(os.Stderr, "[router] Failed to connect to browser BiDi for client %d: %v\n", client.ID(), err)
				launchResult.Close()
				client.Send(fmt.Sprintf(`{"error":{"code":-32000,"message":"Failed to connect to browser: %s"}}`, err.Error()))
				client.Close()
				return
			}

			fmt.Fprintf(os.Stderr, "[router] BiDi connection established for client %d\n", client.ID())
		}
	}

	session := &BrowserSession{
		LaunchResult:      launchResult,
		BidiConn:          bidiConn,
		Client:            client,
		ownsRemote:        ownsRemoteSession,
		connectedAt:       time.Now(),
		classicSession:    classicSession,
		stopChan:          make(chan struct{}),
		internalCmds:      make(map[int]chan json.RawMessage),
		abandonedInternal: make(map[int]struct{}),
		forwardedIDs:      make(map[int]int),
		nextInternalID:    1000000, // Start at high number to avoid collision with client IDs
		prompts:           NewPromptTracker(),
		dialogManual:      make(map[string]struct{}),
		routes:            newRouteRegistry(),
		captures:          newCaptureRegistry(),
		network:           NewNetworkTracker(),
		exposedPreloadIDs: make(map[string]string),
		navigations:       NewNavigationTracker(),
		downloads:         newDownloadRegistry(),
		speech:            NewSpeech(),
		speechOutcomes:    make(map[string]speechOutcome),
	}

	r.sessions.Store(client.ID(), session)

	// Start routing messages from browser to client
	go r.routeBrowserToClient(session)

	// Subscribe to events synchronously — must complete before client commands
	// so the browser delivers events (contextCreated, beforeRequestSent, etc.)
	// from the very first navigation. Without this, a fast client could send
	// commands before the browser knows to forward events, causing missed
	// events or hangs. SubscribeEvents falls back to per-event subscription
	// when the batch fails: Firefox rejects the whole batch over the one name
	// it does not implement (navigationAborted), which used to silence every
	// event on the Firefox path (#348).
	bidi.SubscribeEvents(func(events []string) error {
		_, err := r.sendInternalCommand(session, "session.subscribe", map[string]interface{}{
			"events": events,
		})
		return err
	}, []string{
		"browsingContext.contextCreated",
		"network.beforeRequestSent",
		"network.responseCompleted",
		"network.fetchError",
		"browsingContext.userPromptOpened",
		"browsingContext.userPromptClosed",
		"log.entryAdded",
		"browsingContext.downloadWillBegin",
		"browsingContext.downloadEnd",
		"browsingContext.load",
		// navigationStarted/Failed/Aborted bracket an in-flight navigation, so
		// a filmstrip capture can wait it out instead of timing out (#289).
		"browsingContext.navigationStarted",
		"browsingContext.navigationFailed",
		"browsingContext.navigationAborted",
		"browsingContext.fragmentNavigated",
		// SPA routing via history.pushState/replaceState changes the URL
		// without a load or fragment event (#126).
		"browsingContext.historyUpdated",
	})

	// Establish download behavior synchronously, for the same reason
	// session.subscribe above is synchronous: OnClientConnect runs before the
	// transport starts reading client messages, so finishing here is what
	// guarantees no command is served first. Backgrounded, a client whose
	// first command started a download could beat it, and the file landed in
	// the browser's own download directory where download.saveAs could not
	// find it (#351). Bounded to 10s so a browser that wedges on the command
	// delays connect by that much at most; on timeout downloads degrade the
	// same way as any other failure here.
	r.setupDownloads(session)

	// Synchronous for the same reason: a page loaded by the first command
	// already has its virtual microphone.
	r.attachSpeech(session)

	// With signing on, install the global request intercept now, before any
	// client command navigates, so the first request is already signed (#28).
	if r.signer != nil {
		r.installSignatureIntercept(session)
	}
}

// closePersistentBrowser asks the browser itself to exit so a persistent
// profile is flushed before any process-level teardown (#715). Firefox
// implements BiDi natively, so browser.close is its clean shutdown. Chrome
// gets CDP Browser.close through chromedriver's goog:cdp extension instead:
// chromedriver's own teardown (BiDi browser.close included) hard-kills the
// browser, and only Chrome's own shutdown writes the profile out. No reply is
// expected on that path — the mapper dies with the browser — so the timeout
// is the normal exit. An immediate error means an engine without the
// extension; fall back to the spec command rather than closing nothing.
func (r *Router) closePersistentBrowser(session *BrowserSession) {
	if session.LaunchResult.Engine == "firefox" {
		r.sendInternalCommandWithTimeout(session, "browser.close", map[string]interface{}{}, 5*time.Second)
		return
	}
	_, err := r.sendInternalCommandWithTimeout(session, "goog:cdp.sendCommand", map[string]interface{}{
		"method": "Browser.close",
		"params": map[string]interface{}{},
	}, 2*time.Second)
	if err != nil && !strings.Contains(err.Error(), "timeout waiting for response") {
		r.sendInternalCommandWithTimeout(session, "browser.close", map[string]interface{}{}, 5*time.Second)
	}
}

// vibiumHandler is the signature for vibium: extension command handlers.
type vibiumHandler func(*BrowserSession, bidiCommand)

// handlerCapturesBefore returns true for interaction actions whose handlers
// capture the before-snapshot after scrolling the element into view (via
// resolveWithActionability). For these, dispatch() injects _recordCallId and
// the handler calls captureBeforeSnapshotAfterScroll between resolve and act.
// This includes both click-like actions (before-only) and fill-like actions
// (before in handler + after in dispatch).
func handlerCapturesBefore(method string) bool {
	switch method {
	case "vibium:element.click", "vibium:element.dblclick", "vibium:element.hover", "vibium:element.tap",
		"vibium:element.set", "vibium:element.unset", "vibium:element.dragTo",
		"vibium:element.fill", "vibium:element.type", "vibium:element.press", "vibium:element.clear",
		"vibium:element.selectOption":
		return true
	}
	return false
}

// dispatch wraps a vibium handler with automatic action recording.
// unblocksAnotherCommand reports whether a method exists to release a browser
// state that is blocking some other in-flight command. Such a method must never
// wait on dispatchMu: the command it would wait for is the one it is meant to
// unblock, which is a deadlock with a 60s fuse.
//
// Chrome is launched with unhandledPromptBehavior "ignore", so a dialog opened
// by a click stays open and Chrome answers nothing else for that context until
// browsingContext.handleUserPrompt arrives.
func unblocksAnotherCommand(method string) bool {
	switch method {
	case "vibium:dialog.accept", "vibium:dialog.dismiss":
		return true
	// Captures block until traffic another command produces arrives.
	case "vibium:page.captureRequest", "vibium:page.captureResponse":
		return true
	// A download await blocks until the browser finishes writing the file.
	case "vibium:download.await":
		return true
	// The command it unblocks is an evaluate stuck awaiting the exposed
	// function this result settles.
	case "vibium:expose.result":
		return true
	// A listen waits for sound another command makes the page play, and a
	// say runs for as long as its clip.
	case speechSayMethod, speechListenMethod:
		return true
	}
	return false
}

func (r *Router) dispatch(session *BrowserSession, cmd bidiCommand, handler vibiumHandler) {
	go func() {
		if cmd.modelDone != nil {
			defer close(cmd.modelDone)
		} else if !unblocksAnotherCommand(cmd.Method) {
			session.modelMu.RLock()
			defer session.modelMu.RUnlock()
		}
		session.mu.Lock()
		recorder := session.recorder
		session.mu.Unlock()

		// dispatchMu orders actions so a recording's before/after snapshots see
		// the page state its own action produced. Nothing outside recording
		// needs it — the BiDi client is already safe for concurrent commands,
		// and every session field this function touches (lastElementBox,
		// handlerScreenshot, screenshotInFlight) is read only while recording.
		// Taking it unconditionally serialized all 104 dispatched methods on
		// every session, recording or not.
		if cmd.modelDone == nil && recorder != nil && recorder.IsRecording() && !unblocksAnotherCommand(cmd.Method) {
			session.dispatchMu.Lock()
			defer session.dispatchMu.Unlock()
		}

		// A client may address an element by the @eN ref a find returned.
		if err := ResolveRefParams(session.refs.For(commandContextParam(cmd.Params)), cmd.Method, cmd.Params); err != nil {
			r.sendError(session, cmd.ID, err)
			return
		}

		var callId string

		if recorder != nil && recorder.IsRecording() {
			CaptureRecordingSecrets(NewAPISession(r, session, commandContextParam(cmd.Params)), recorder, cmd.Params)
			callId = recorder.NextCallId()
			if cmd.modelCallID != nil {
				*cmd.modelCallID = callId
			}
			opts := recorder.Options()

			// Interaction handlers (click, fill, etc.) capture the before-snapshot
			// inside the handler after scrolling the element into view, so the
			// screenshot matches the element overlay position. We inject the
			// callId so the handler knows the trace context.
			// All other actions get their before-snapshot captured here.
			var beforeSnapshot string
			if opts.Snapshots && handlerCapturesBefore(cmd.Method) {
				cmd.Params["_recordCallId"] = callId
			}

			session.mu.Lock()
			pageId := session.lastContext
			session.mu.Unlock()

			recorder.RecordAction(callId, cmd.Method, cmd.Params, beforeSnapshot, pageId)
			// After the step is recorded, so its params stay the caller's own.
			if isSpeechMethod(cmd.Method) {
				cmd.Params["_recordCallId"] = callId
			}
		}

		handler(session, cmd)

		// Clean up internal recording field so it doesn't appear in recording output
		delete(cmd.Params, "_recordCallId")

		// Capture endTime immediately after handler returns, before screenshot captures
		endTime := time.Now()

		// Read and clear the element box stashed by resolveWithActionability/ResolveElement
		session.mu.Lock()
		box := session.lastElementBox
		session.lastElementBox = nil
		session.mu.Unlock()

		if recorder != nil && recorder.IsRecording() {
			opts := recorder.Options()

			// Capture an after-snapshot to show the result of the action.
			var afterSnapshot string
			if opts.Snapshots {
				afterSnapshot = r.captureActionSnapshot(session, recorder, cmd.Params, callId, "after")
			}

			// Skip if handler already captured a screenshot (e.g. navigate).
			handlerCapturedSS := atomic.CompareAndSwapInt32(&session.handlerScreenshot, 1, 0)
			if opts.Screenshots && !handlerCapturedSS && atomic.CompareAndSwapInt32(&session.screenshotInFlight, 0, 1) {
				context, _ := cmd.Params["context"].(string)
				ps := NewAPISession(r, session, context)
				CaptureRecordingScreenshot(ps, recorder, endTime)
				atomic.StoreInt32(&session.screenshotInFlight, 0)
			}

			CaptureRecordingSecrets(NewAPISession(r, session, commandContextParam(cmd.Params)), recorder, nil)
			recorder.RecordActionEnd(callId, afterSnapshot, endTime, box)
			if o, ok := session.takeSpeechOutcome(callId); ok {
				recorder.RecordCallOutcome(callId, o.result, o.err)
			}
		}
	}()
}

// OnClientMessage is called when a message is received from a client.
// It handles custom vibium: extension commands or forwards to the browser.
func (r *Router) OnClientMessage(client ClientTransport, msg string) {
	if r.handleRecordedCheck(client, msg) {
		return
	}
	sessionVal, ok := r.sessions.Load(client.ID())
	if !ok && r.handleSessionlessSpeech(client, msg) {
		return
	}
	if !ok {
		// Answer instead of dropping: a command that races session teardown
		// (browser died, session already deleted) otherwise leaves the
		// client waiting out its full send timeout for a reply that will
		// never come (#316).
		fmt.Fprintf(os.Stderr, "[router] No session for client %d\n", client.ID())
		var cmd bidiCommand
		if err := json.Unmarshal([]byte(msg), &cmd); err == nil && cmd.ID > 0 {
			resp := bidiResponse{
				ID:      cmd.ID,
				Type:    "error",
				Error:   "invalid session id",
				Message: "browser session is closed",
			}
			data, _ := json.Marshal(resp)
			client.Send(string(data))
		}
		return
	}

	session := sessionVal.(*BrowserSession)

	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return
	}
	session.mu.Unlock()

	// Parse the command to check for custom vibium: extension methods
	var cmd bidiCommand
	if err := json.Unmarshal([]byte(msg), &cmd); err != nil {
		// Can't parse, forward as-is
		if err := session.BidiConn.Send(msg); err != nil {
			fmt.Fprintf(os.Stderr, "[router] Failed to send to browser for client %d: %v\n", client.ID(), err)
		}
		return
	}

	// A #397 incident starts as "the client hung": this line proves the
	// command reached the router, and its missing counterpart (the first
	// response line) then points at the browser side.
	if atomic.CompareAndSwapInt32(&session.firstCommand, 0, 1) {
		fmt.Fprintf(os.Stderr, "[router] first command from client %d: %s (%.1fs after connect)\n",
			client.ID(), cmd.Method, time.Since(session.connectedAt).Seconds())
	}

	// Handle vibium: extension commands (per WebDriver BiDi spec for extensions)
	switch cmd.Method {
	case "vibium:run.run":
		go r.handleRun(session, cmd)
		return
	case "vibium:check.run":
		go r.handleCheck(session, cmd)
		return
	case speechSayMethod, speechListenMethod:
		if cmd.Params == nil {
			cmd.Params = map[string]interface{}{}
		}
		r.dispatch(session, cmd, r.handleSpeech)
		return
	// Element interaction commands
	case "vibium:element.click":
		r.dispatch(session, cmd, r.handleVibiumClick)
		return
	case "vibium:element.dblclick":
		r.dispatch(session, cmd, r.handleVibiumDblclick)
		return
	case "vibium:element.fill":
		r.dispatch(session, cmd, r.handleVibiumFill)
		return
	case "vibium:element.type":
		r.dispatch(session, cmd, r.handleVibiumType)
		return
	case "vibium:element.press":
		r.dispatch(session, cmd, r.handleVibiumPress)
		return
	case "vibium:element.clear":
		r.dispatch(session, cmd, r.handleVibiumClear)
		return
	case "vibium:element.set":
		r.dispatch(session, cmd, r.handleVibiumCheck)
		return
	case "vibium:element.unset":
		r.dispatch(session, cmd, r.handleVibiumUncheck)
		return
	case "vibium:element.selectOption":
		r.dispatch(session, cmd, r.handleVibiumSelectOption)
		return
	case "vibium:element.hover":
		r.dispatch(session, cmd, r.handleVibiumHover)
		return
	case "vibium:element.focus":
		r.dispatch(session, cmd, r.handleVibiumFocus)
		return
	case "vibium:element.dragTo":
		r.dispatch(session, cmd, r.handleVibiumDragTo)
		return
	case "vibium:element.tap":
		r.dispatch(session, cmd, r.handleVibiumTap)
		return
	case "vibium:element.scrollIntoView":
		r.dispatch(session, cmd, r.handleVibiumScrollIntoView)
		return
	case "vibium:element.dispatchEvent":
		r.dispatch(session, cmd, r.handleVibiumDispatchEvent)
		return
	case "vibium:element.highlight":
		r.dispatch(session, cmd, r.handleVibiumElHighlight)
		return

	// Element finding commands (element-scoped and page-level)
	case "vibium:element.find", "vibium:page.find":
		r.dispatch(session, cmd, r.handleVibiumFind)
		return
	case "vibium:element.findAll", "vibium:page.findAll":
		r.dispatch(session, cmd, r.handleVibiumFindAll)
		return

	// Element state commands
	case "vibium:element.text":
		r.dispatch(session, cmd, r.handleVibiumElText)
		return
	case "vibium:element.innerText":
		r.dispatch(session, cmd, r.handleVibiumElInnerText)
		return
	case "vibium:element.html":
		r.dispatch(session, cmd, r.handleVibiumElHTML)
		return
	case "vibium:element.value":
		r.dispatch(session, cmd, r.handleVibiumElValue)
		return
	case "vibium:element.attr":
		r.dispatch(session, cmd, r.handleVibiumElAttr)
		return
	case "vibium:element.bounds":
		r.dispatch(session, cmd, r.handleVibiumElBounds)
		return
	case "vibium:element.isVisible":
		r.dispatch(session, cmd, r.handleVibiumElIsVisible)
		return
	case "vibium:element.isHidden":
		r.dispatch(session, cmd, r.handleVibiumElIsHidden)
		return
	case "vibium:element.isEnabled":
		r.dispatch(session, cmd, r.handleVibiumElIsEnabled)
		return
	case "vibium:element.isSet":
		r.dispatch(session, cmd, r.handleVibiumElIsChecked)
		return
	case "vibium:element.isEditable":
		r.dispatch(session, cmd, r.handleVibiumElIsEditable)
		return
	case "vibium:element.screenshot":
		r.dispatch(session, cmd, r.handleVibiumElScreenshot)
		return
	case "vibium:element.waitFor":
		r.dispatch(session, cmd, r.handleVibiumElWaitFor)
		return

	// Page-level input commands
	case "vibium:keyboard.press":
		r.dispatch(session, cmd, r.handleKeyboardPress)
		return
	case "vibium:keyboard.down":
		r.dispatch(session, cmd, r.handleKeyboardDown)
		return
	case "vibium:keyboard.up":
		r.dispatch(session, cmd, r.handleKeyboardUp)
		return
	case "vibium:keyboard.type":
		r.dispatch(session, cmd, r.handleKeyboardType)
		return
	case "vibium:mouse.click":
		r.dispatch(session, cmd, r.handleMouseClick)
		return
	case "vibium:mouse.move":
		r.dispatch(session, cmd, r.handleMouseMove)
		return
	case "vibium:mouse.down":
		r.dispatch(session, cmd, r.handleMouseDown)
		return
	case "vibium:mouse.up":
		r.dispatch(session, cmd, r.handleMouseUp)
		return
	case "vibium:mouse.wheel":
		r.dispatch(session, cmd, r.handleMouseWheel)
		return
	case "vibium:page.scroll":
		r.dispatch(session, cmd, r.handlePageScroll)
		return
	case "vibium:touch.tap":
		r.dispatch(session, cmd, r.handleTouchTap)
		return
	case "vibium:touch.swipe":
		r.dispatch(session, cmd, r.handleTouchSwipe)
		return
	case "vibium:touch.longPress":
		r.dispatch(session, cmd, r.handleTouchLongPress)
		return

	// Page-level capture commands
	case "vibium:page.screenshot":
		r.dispatch(session, cmd, r.handlePageScreenshot)
		return
	case "vibium:page.pdf":
		r.dispatch(session, cmd, r.handlePagePDF)
		return

	// Page-level evaluation commands
	case "vibium:page.eval":
		r.dispatch(session, cmd, r.handlePageEval)
		return
	case "vibium:page.addScript":
		r.dispatch(session, cmd, r.handlePageAddScript)
		return
	case "vibium:page.addStyle":
		r.dispatch(session, cmd, r.handlePageAddStyle)
		return
	case "vibium:page.expose":
		r.dispatch(session, cmd, r.handlePageExpose)
		return
	case "vibium:page.exposeFunction":
		r.dispatch(session, cmd, r.handlePageExposeFunction)
		return
	case "vibium:expose.result":
		r.dispatch(session, cmd, r.handleExposeResult)
		return

	// Page-level waiting commands
	case "vibium:page.waitFor":
		r.dispatch(session, cmd, r.handlePageWaitFor)
		return
	case "vibium:page.wait":
		r.dispatch(session, cmd, r.handlePageWait)
		return
	case "vibium:page.waitForFunction":
		r.dispatch(session, cmd, r.handlePageWaitForFunction)
		return

	// Navigation commands
	case "vibium:page.navigate":
		r.dispatch(session, cmd, r.handlePageNavigate)
		return
	case "vibium:page.back":
		r.dispatch(session, cmd, r.handlePageBack)
		return
	case "vibium:page.forward":
		r.dispatch(session, cmd, r.handlePageForward)
		return
	case "vibium:page.reload":
		r.dispatch(session, cmd, r.handlePageReload)
		return
	case "vibium:page.url":
		r.dispatch(session, cmd, r.handlePageURL)
		return
	case "vibium:page.title":
		r.dispatch(session, cmd, r.handlePageTitle)
		return
	case "vibium:page.content":
		r.dispatch(session, cmd, r.handlePageContent)
		return
	case "vibium:page.waitForURL":
		r.dispatch(session, cmd, r.handlePageWaitForURL)
		return
	case "vibium:page.waitForLoad":
		r.dispatch(session, cmd, r.handlePageWaitForLoad)
		return

	// Page & context lifecycle commands
	case "vibium:browser.page":
		r.dispatch(session, cmd, r.handleBrowserPage)
		return
	case "vibium:browser.newPage":
		r.dispatch(session, cmd, r.handleBrowserNewPage)
		return
	case "vibium:browser.newContext":
		r.dispatch(session, cmd, r.handleBrowserNewContext)
		return
	case "vibium:context.newPage":
		r.dispatch(session, cmd, r.handleContextNewPage)
		return
	case "vibium:browser.pages":
		r.dispatch(session, cmd, r.handleBrowserPages)
		return
	case "vibium:context.close":
		r.dispatch(session, cmd, r.handleContextClose)
		return

	// Cookie & storage commands
	case "vibium:context.cookies":
		r.dispatch(session, cmd, r.handleContextCookies)
		return
	case "vibium:context.setCookies":
		r.dispatch(session, cmd, r.handleContextSetCookies)
		return
	case "vibium:context.clearCookies":
		r.dispatch(session, cmd, r.handleContextClearCookies)
		return
	case "vibium:context.storage":
		r.dispatch(session, cmd, r.handleContextStorage)
		return
	case "vibium:context.setStorage":
		r.dispatch(session, cmd, r.handleContextSetStorage)
		return
	case "vibium:context.clearStorage":
		r.dispatch(session, cmd, r.handleContextClearStorage)
		return
	case "vibium:context.addInitScript":
		r.dispatch(session, cmd, r.handleContextAddInitScript)
		return

	// Frame commands
	case "vibium:page.frames":
		r.dispatch(session, cmd, r.handlePageFrames)
		return
	case "vibium:page.frame":
		r.dispatch(session, cmd, r.handlePageFrame)
		return

	// Emulation commands
	case "vibium:page.setViewport":
		r.dispatch(session, cmd, r.handlePageSetViewport)
		return
	case "vibium:page.viewport":
		r.dispatch(session, cmd, r.handlePageViewport)
		return
	case "vibium:page.emulateMedia":
		r.dispatch(session, cmd, r.handlePageEmulateMedia)
		return
	case "vibium:page.setContent":
		r.dispatch(session, cmd, r.handlePageSetContent)
		return
	case "vibium:page.setGeolocation":
		r.dispatch(session, cmd, r.handlePageSetGeolocation)
		return
	case "vibium:page.setPermission":
		r.dispatch(session, cmd, r.handlePageSetPermission)
		return
	case "vibium:page.setWindow":
		r.dispatch(session, cmd, r.handlePageSetWindow)
		return
	case "vibium:page.window":
		r.dispatch(session, cmd, r.handlePageWindow)
		return

	// Accessibility commands
	case "vibium:page.a11yTree":
		r.dispatch(session, cmd, r.handleVibiumPageA11yTree)
		return
	case "vibium:element.role":
		r.dispatch(session, cmd, r.handleVibiumElRole)
		return
	case "vibium:element.label":
		r.dispatch(session, cmd, r.handleVibiumElLabel)
		return

	case "vibium:browser.stop":
		r.dispatch(session, cmd, r.handleBrowserStop)
		return
	case "vibium:page.activate":
		r.dispatch(session, cmd, r.handlePageActivate)
		return
	case "vibium:page.close":
		r.dispatch(session, cmd, r.handlePageClose)
		return

	// Network interception commands
	case "vibium:page.route":
		r.dispatch(session, cmd, r.handlePageRoute)
		return
	case "vibium:page.unroute":
		r.dispatch(session, cmd, r.handlePageUnroute)
		return
	// Network captures register inline, in client message order, so the
	// capture exists before the client's next command can trigger its
	// traffic; only the wait runs on the dispatch goroutine.
	case "vibium:page.captureRequest":
		if wait := r.registerNetworkCapture(session, cmd, "network.beforeRequestSent", "request"); wait != nil {
			r.dispatch(session, cmd, wait)
		}
		return
	case "vibium:page.captureResponse":
		if wait := r.registerNetworkCapture(session, cmd, "network.responseCompleted", "response"); wait != nil {
			r.dispatch(session, cmd, wait)
		}
		return
	case "vibium:page.captureEvent":
		// Inline, not dispatched: registration must land before the client's
		// next command, which may be the trigger for the captured event.
		r.handlePageCaptureEvent(session, cmd)
		return
	case "vibium:network.continue":
		go r.handleNetworkContinue(session, cmd)
		return
	case "vibium:network.fulfill":
		go r.handleNetworkFulfill(session, cmd)
		return
	case "vibium:network.abort":
		go r.handleNetworkAbort(session, cmd)
		return
	case "vibium:page.setHeaders":
		r.dispatch(session, cmd, r.handlePageSetHeaders)
		return

	// Dialog commands
	case "vibium:dialog.accept":
		r.dispatch(session, cmd, r.handleDialogAccept)
		return
	case "vibium:dialog.dismiss":
		r.dispatch(session, cmd, r.handleDialogDismiss)
		return
	case "vibium:dialog.setPolicy":
		// Inline, not dispatched: ordering relative to the client's next
		// command is the guarantee this policy exists to provide. A client
		// registers a handler, flips the policy, then sends the command that
		// triggers the dialog; handled in message order, the dialog can never
		// open under the old policy.
		r.handleDialogSetPolicy(session, cmd)
		return

	// WebSocket monitoring
	case "vibium:page.onWebSocket":
		r.dispatch(session, cmd, r.handlePageOnWebSocket)
		return

	// Download & file commands
	case "vibium:download.await":
		r.dispatch(session, cmd, r.handleDownloadAwait)
		return
	case "vibium:download.saveAs":
		r.dispatch(session, cmd, r.handleDownloadSaveAs)
		return
	case "vibium:element.setFiles":
		r.dispatch(session, cmd, r.handleVibiumElSetFiles)
		return

	// Recording commands (not recorded — they control recording itself)
	case "vibium:recording.start":
		go r.handleRecordingStart(session, cmd)
		return
	case "vibium:recording.stop":
		go r.handleRecordingStop(session, cmd)
		return
	case "vibium:recording.startChunk":
		go r.handleRecordingStartChunk(session, cmd)
		return
	case "vibium:recording.stopChunk":
		go r.handleRecordingStopChunk(session, cmd)
		return
	case "vibium:recording.startGroup":
		go r.handleRecordingStartGroup(session, cmd)
		return
	case "vibium:recording.stopGroup":
		go r.handleRecordingStopGroup(session, cmd)
		return

	// Clock commands
	case "vibium:clock.install":
		r.dispatch(session, cmd, r.handleClockInstall)
		return
	case "vibium:clock.fastForward":
		r.dispatch(session, cmd, r.handleClockFastForward)
		return
	case "vibium:clock.runFor":
		r.dispatch(session, cmd, r.handleClockRunFor)
		return
	case "vibium:clock.pauseAt":
		r.dispatch(session, cmd, r.handleClockPauseAt)
		return
	case "vibium:clock.resume":
		r.dispatch(session, cmd, r.handleClockResume)
		return
	case "vibium:clock.setFixedTime":
		r.dispatch(session, cmd, r.handleClockSetFixedTime)
		return
	case "vibium:clock.setSystemTime":
		r.dispatch(session, cmd, r.handleClockSetSystemTime)
		return
	case "vibium:clock.setTimezone":
		r.dispatch(session, cmd, r.handleClockSetTimezone)
		return
	}

	// Forward standard BiDi commands to browser, renumbered so the client's
	// id cannot collide with an internal command's (#723). The response gets
	// the client's id back in routeBrowserToClient.
	if cmd.ID > 0 {
		if remapped, ok := session.remapForwardedCommand(msg, cmd.ID); ok {
			msg = remapped
		}
	}
	if err := session.BidiConn.Send(msg); err != nil {
		fmt.Fprintf(os.Stderr, "[router] Failed to send to browser for client %d: %v\n", client.ID(), err)
	}
}

// remapForwardedCommand rewrites a client command's id to a fresh id from the
// internal counter and records the mapping for the response. A message that
// cannot be rewritten is forwarded as-is, the pre-#723 behavior.
func (s *BrowserSession) remapForwardedCommand(msg string, clientID int) (string, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(msg), &fields); err != nil {
		return "", false
	}
	s.internalCmdsMu.Lock()
	browserID := s.nextInternalID
	s.nextInternalID++
	s.forwardedIDs[browserID] = clientID
	s.internalCmdsMu.Unlock()
	fields["id"], _ = json.Marshal(browserID)
	out, err := json.Marshal(fields)
	if err != nil {
		s.internalCmdsMu.Lock()
		delete(s.forwardedIDs, browserID)
		s.internalCmdsMu.Unlock()
		return "", false
	}
	return string(out), true
}

// restoreClientID puts the client's original id back on a response to a
// forwarded command. On a marshal failure the browser-side id stays: the
// client gets a response it cannot match, but the reader loop stays correct.
func restoreClientID(msg string, clientID int) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(msg), &fields); err != nil {
		return msg
	}
	fields["id"], _ = json.Marshal(clientID)
	out, err := json.Marshal(fields)
	if err != nil {
		return msg
	}
	return string(out)
}

// getContext retrieves the active browsing context. It checks lastContext first
// (set by page-switch / page-new), falling back to the first context from getTree.
func (r *Router) getContext(session *BrowserSession) (string, error) {
	session.mu.Lock()
	last := session.lastContext
	session.mu.Unlock()
	if last != "" {
		return last, nil
	}

	resp, err := r.sendInternalCommand(session, "browsingContext.getTree", map[string]interface{}{})
	if err != nil {
		return "", err
	}

	var result struct {
		Result struct {
			Contexts []struct {
				Context string `json:"context"`
			} `json:"contexts"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return "", fmt.Errorf("failed to parse getTree response: %w", err)
	}
	if len(result.Result.Contexts) == 0 {
		return "", fmt.Errorf("no browsing contexts available")
	}
	return result.Result.Contexts[0].Context, nil
}

// noteFirstResponse logs the first response this session sends its client,
// whoever produced it — a vibium: handler or a forwarded browser reply (#397).
func (s *BrowserSession) noteFirstResponse() {
	if atomic.CompareAndSwapInt32(&s.firstResponse, 0, 1) {
		fmt.Fprintf(os.Stderr, "[router] first response to client %d (%.1fs after connect)\n",
			s.Client.ID(), time.Since(s.connectedAt).Seconds())
	}
}

// sendSuccess sends a successful response to the client.
func (r *Router) sendSuccess(session *BrowserSession, id int, result interface{}) {
	if session.replyToModel(id, result, nil) {
		return
	}
	session.noteFirstResponse()
	resp := bidiResponse{ID: id, Type: "success", Result: result}
	data, _ := json.Marshal(resp)
	session.Client.Send(string(data))
}

// sendError sends an error response to the client (follows WebDriver BiDi spec).
func (r *Router) sendError(session *BrowserSession, id int, err error) {
	if session.replyToModel(id, nil, err) {
		return
	}
	session.noteFirstResponse()
	resp := bidiResponse{
		ID:      id,
		Type:    "error",
		Error:   errorCode(err),
		Message: errorMessage(err),
	}
	data, _ := json.Marshal(resp)
	session.Client.Send(string(data))
}

// errorCode categorizes an error for clients. Only genuine timeouts are tagged
// "timeout" (which clients map to a TimeoutError); everything else is a generic
// "error". Previously every error was hardcoded as "timeout", so validation and
// not-found failures surfaced as misleading TimeoutErrors (#64).
func errorCode(err error) string {
	// A say or listen failure keeps its own code, which clients raise as a
	// SpeechError.
	if code := speech.Code(err); code != "" {
		return code
	}
	if strings.Contains(strings.ToLower(err.Error()), "timeout") {
		return "timeout"
	}
	return "error"
}

// OnClientDisconnect is called when a client disconnects.
// It closes the browser session.
func (r *Router) OnClientDisconnect(client ClientTransport) {
	sessionVal, ok := r.sessions.LoadAndDelete(client.ID())
	if !ok {
		return
	}

	session := sessionVal.(*BrowserSession)
	r.closeSession(session, false)
}

// routeBrowserToClient reads messages from the browser and forwards them to the client.
func (r *Router) routeBrowserToClient(session *BrowserSession) {
	for {
		select {
		case <-session.stopChan:
			return
		default:
		}

		msg, err := session.BidiConn.Receive()
		if err != nil {
			session.mu.Lock()
			closed := session.closed
			session.mu.Unlock()

			if !closed {
				fmt.Fprintf(os.Stderr, "[router] Browser connection closed for client %d: %v\n", session.Client.ID(), err)
				// Browser died — close the full session so any pending
				// sendInternalCommand calls fail immediately with "session closed"
				// instead of waiting for the 60-second timeout.
				r.sessions.Delete(session.Client.ID())
				r.closeSession(session, true)
				// Close the client WebSocket so JS/Python clients see the
				// disconnect and can reject their pending commands.
				session.Client.Close()
			}
			return
		}

		// Check if this is a response to an internal command
		var resp struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal([]byte(msg), &resp); err == nil && resp.ID > 0 {
			session.internalCmdsMu.Lock()
			ch, isInternal := session.internalCmds[resp.ID]
			if isInternal {
				// Delete before sending, like bidi.Client: with the entry
				// gone a second response with this id cannot match it, so
				// the cap-1 send can never block this loop (#723).
				delete(session.internalCmds, resp.ID)
			}
			clientID, isForwarded := session.forwardedIDs[resp.ID]
			if isForwarded {
				delete(session.forwardedIDs, resp.ID)
			}
			session.internalCmdsMu.Unlock()

			if isInternal {
				// Route to internal handler
				ch <- json.RawMessage(msg)
				continue
			}

			// Drop late responses from internal commands that timed out;
			// forward anything else, whatever its id.
			session.internalCmdsMu.Lock()
			_, abandoned := session.abandonedInternal[resp.ID]
			if abandoned {
				delete(session.abandonedInternal, resp.ID)
			}
			session.internalCmdsMu.Unlock()
			if abandoned {
				continue
			}

			if isForwarded {
				msg = restoreClientID(msg, clientID)
			}

			// A browser reply about to be forwarded answers a client command.
			session.noteFirstResponse()
		}

		// Track page URL from load/navigation events (zero extra BiDi round-trips)
		var bidiEvent struct {
			Method string `json:"method"`
			Params struct {
				URL       string `json:"url"`
				IsBlocked bool   `json:"isBlocked"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(msg), &bidiEvent) == nil {
			if bidiEvent.Params.URL != "" && (bidiEvent.Method == "browsingContext.load" || bidiEvent.Method == "browsingContext.fragmentNavigated" || bidiEvent.Method == "browsingContext.historyUpdated") {
				session.mu.Lock()
				session.lastURL = bidiEvent.Params.URL
				session.mu.Unlock()
			}
		}

		// Track user prompts so prompt-sensitive commands can fail fast.
		session.prompts.Observe([]byte(msg))
		session.navigations.Observe([]byte(msg))
		session.network.Observe([]byte(msg))
		// Chrome 156 nulls navigation on link-click downloads (#604);
		// backfill it with the download id so shipped clients still get a
		// usable await handle off the event they are about to receive.
		msg = normalizeDownloadEvent(msg)
		// Track downloads before the forward: a client can only learn its
		// await handle from the willBegin event, so by the time it can send
		// download.await the registry has the entry.
		session.downloads.Observe(msg)

		// A prompt no client handler has claimed is dismissed here, so every
		// client shares one default instead of implementing it (#446). A
		// pending dialog capture claims the prompt the same way a handler
		// does: the capturer decides how it closes.
		if ctx := session.autoDismissContext(msg); ctx != "" && !session.captures.wantsPrompt(ctx) {
			go r.dismissUnhandledPrompt(session, ctx)
		}

		// Audio goes to the running capture, not to the recording's BiDi
		// log or the client.
		if session.speech.Event(msg) {
			continue
		}

		// Record event for recording (non-blocking)
		session.mu.Lock()
		recorder := session.recorder
		session.mu.Unlock()
		if recorder != nil && recorder.IsRecording() {
			recorder.RecordBidiEvent(msg)
		}

		// Check for WebSocket channel events (intercept, don't forward raw script.message)
		if r.isWsChannelEvent(session, msg) {
			continue
		}

		// Expose channel messages become vibium:expose.call events (#298).
		if r.isExposeChannelEvent(session, msg) {
			continue
		}

		// Blocked request events carry the matched route patterns, computed
		// here so clients share one glob dialect (#446).
		msg = session.routes.annotateBlockedRequest(msg)
		session.captures.offer(msg)

		// Web Bot Auth: when signing is on, the router owns the request
		// intercept, so it signs and continues each blocked request itself
		// rather than forwarding the block to the client (page.route is
		// refused in this mode, so no client handler is waiting for it).
		// Captures above still observed the event; only the forward is
		// replaced. Runs on its own goroutine so continueRequest can round
		// trip without stalling this read loop (#28).
		if r.signer != nil && bidiEvent.Method == "network.beforeRequestSent" && bidiEvent.Params.IsBlocked {
			go r.signAndContinue(session, msg)
			continue
		}

		// Forward message to client. A Send that blocks means the client has
		// stopped reading its pipe: every event after this one queues behind
		// it and reaches the client late, which shows up as flaky waiters and
		// listeners firing after removal (#397). Log the stall so an incident
		// names the wedged side instead of leaving only a hung test.
		sendStart := time.Now()
		if err := session.Client.Send(msg); err != nil {
			fmt.Fprintf(os.Stderr, "[router] Failed to send to client %d: %v\n", session.Client.ID(), err)
			return
		}
		if elapsed := time.Since(sendStart); elapsed >= slowClientSend {
			method := bidiEvent.Method
			if method == "" {
				method = "response"
			}
			fmt.Fprintf(os.Stderr, "[router] slow delivery to client %d: %s blocked %.1fs (client not reading?)\n",
				session.Client.ID(), method, elapsed.Seconds())
		}
	}
}

func (s *BrowserSession) activeContextID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeContext
}

func (s *BrowserSession) setActiveContext(ctx string) {
	s.mu.Lock()
	s.activeContext = ctx
	s.mu.Unlock()
}

// pointerInputContext returns the browsing context a pointer-input command
// targets, or "" if the command is not pointer input. Keyboard input needs no
// hit-testing and does not stall, so it is deliberately excluded.
func pointerInputContext(method string, params map[string]interface{}) string {
	if method != "input.performActions" {
		return ""
	}
	actions, ok := params["actions"].([]map[string]interface{})
	if !ok {
		return ""
	}
	for _, a := range actions {
		if t, _ := a["type"].(string); t == "pointer" {
			ctx, _ := params["context"].(string)
			return ctx
		}
	}
	return ""
}

// sendInternalCommand sends a BiDi command and waits for the response (60s timeout).
func (r *Router) sendInternalCommand(session *BrowserSession, method string, params map[string]interface{}) (json.RawMessage, error) {
	return r.sendInternalCommandWithTimeout(session, method, params, 60*time.Second)
}

// sendInternalCommandWithTimeout sends a BiDi command and waits for the response with a custom timeout.
func (r *Router) sendInternalCommandWithTimeout(session *BrowserSession, method string, params map[string]interface{}, timeout time.Duration) (json.RawMessage, error) {
	return bidi.RetryStaleRealm(method, func() (json.RawMessage, error) {
		return r.sendInternalCommandOnce(session, method, params, timeout)
	})
}

func (r *Router) sendInternalCommandOnce(session *BrowserSession, method string, params map[string]interface{}, timeout time.Duration) (json.RawMessage, error) {
	session.mu.Lock()
	operationContext := session.modelContext
	session.mu.Unlock()
	if operationContext != nil {
		if err := operationContext.Err(); err != nil {
			return nil, err
		}
	}
	// An open user prompt means Chrome will never answer this command, so
	// report it now rather than after the timeout.
	if err := checkPromptBlocked(session.prompts, method, params); err != nil {
		return nil, err
	}
	promptOpened, stopWatch := session.prompts.watch(method, params)
	defer stopWatch()

	// Chrome blocks ~5s dispatching pointer input to a backgrounded tab (#248),
	// so foreground the target first — but only on a change of context. An
	// activate round-trip between the two clicks of a dblclick would push them
	// past the double-click threshold.
	switch {
	case method == "browsingContext.create":
		session.setActiveContext("") // the new tab takes focus
	case method == "browsingContext.activate":
		if ctx, _ := params["context"].(string); ctx != "" {
			session.setActiveContext(ctx)
		}
	default:
		if ctx := pointerInputContext(method, params); ctx != "" && session.activeContextID() != ctx {
			// Best-effort: a nested context cannot be activated, and the
			// dispatch below works regardless — so only record on success.
			if _, err := r.sendInternalCommandWithTimeout(session, "browsingContext.activate",
				map[string]interface{}{"context": ctx}, timeout); err != nil {
				session.setActiveContext("")
			}
		}
	}

	// Record BiDi command in recording (opt-in via bidi: true)
	session.mu.Lock()
	recorder := session.recorder
	session.mu.Unlock()
	if recorder != nil && recorder.IsRecording() && recorder.Options().Bidi {
		callId := recorder.RecordBidiCommand(method, params)
		defer recorder.RecordBidiCommandEnd(callId)
	}

	session.internalCmdsMu.Lock()
	id := session.nextInternalID
	session.nextInternalID++
	ch := make(chan json.RawMessage, 1)
	session.internalCmds[id] = ch
	session.internalCmdsMu.Unlock()

	defer func() {
		session.internalCmdsMu.Lock()
		delete(session.internalCmds, id)
		session.internalCmdsMu.Unlock()
	}()

	// Send the command
	cmd := map[string]interface{}{
		"id":     id,
		"method": method,
		"params": params,
	}
	cmdBytes, _ := json.Marshal(cmd)
	if err := session.BidiConn.Send(string(cmdBytes)); err != nil {
		return nil, err
	}

	// Wait for response (with timeout). Check scopes cancellation to this session.
	session.mu.Lock()
	modelCtx := session.modelContext
	session.mu.Unlock()
	if modelCtx == nil {
		modelCtx = context.Background()
	}
	select {
	case <-modelCtx.Done():
		session.internalCmdsMu.Lock()
		session.abandonedInternal[id] = struct{}{}
		session.internalCmdsMu.Unlock()
		return nil, modelCtx.Err()
	case resp := <-ch:
		// An engine-level rejection arrives as a normal response whose
		// payload is an error envelope, invisible to callers that only
		// check err (#509). Return it as a Go error so every call site
		// gets the check by default, matching bidi.Client, the other
		// Session transport.
		if bidiErr := checkBidiError(resp); bidiErr != nil {
			return nil, bidiErr
		}
		return resp, nil
	case <-time.After(timeout):
		session.internalCmdsMu.Lock()
		session.abandonedInternal[id] = struct{}{}
		session.internalCmdsMu.Unlock()
		return nil, fmt.Errorf("timeout waiting for response to %s", method)
	case <-promptOpened:
		session.internalCmdsMu.Lock()
		session.abandonedInternal[id] = struct{}{}
		session.internalCmdsMu.Unlock()
		return nil, session.prompts.blockedError(params)
	case <-session.stopChan:
		return nil, fmt.Errorf("session closed")
	}
}

// probeBrowser reports whether the browser still answers commands, bounded
// to two seconds. getTree is the cheapest command every engine implements.
// A slow-but-alive browser misjudged as dead loses only its recording's
// clean finalize, not the session teardown.
func (r *Router) probeBrowser(session *BrowserSession) bool {
	if session.BidiConn == nil {
		return false
	}
	_, err := r.sendInternalCommandWithTimeout(session, "browsingContext.getTree", map[string]interface{}{}, 2*time.Second)
	return err == nil
}

// closeSession closes a browser session and cleans up resources.
// browserDead skips the liveness probe when the caller already knows the
// browser connection is gone (the routing goroutine saw it die), so an
// active recording finalizes from memory immediately instead of after a
// probe timeout.
func (r *Router) closeSession(session *BrowserSession, browserDead bool) {
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return
	}
	session.closed = true
	session.mu.Unlock()

	// A dead browser cannot answer the commands recording teardown sends,
	// and a wedged in-flight recording operation holds recordingMu until
	// its command times out. Probe first, before taking any lock: if the
	// browser answers, close proceeds in an order that lets the recording
	// finalize over the connection; if it does not, closing stopChan now
	// aborts every pending command so the mutex frees immediately and no
	// further browser talk is attempted (#316).
	alive := false
	if !browserDead {
		alive = r.probeBrowser(session)
	}
	if !alive {
		close(session.stopChan)
	}

	// A recording command owns this lock until its browser commands and state
	// update are complete. Taking it after marking the session closed drains an
	// active operation and prevents a queued start from creating a recording
	// after cleanup has already run.
	session.recordingMu.Lock()
	defer session.recordingMu.Unlock()

	fmt.Fprintf(os.Stderr, "[router] Closing browser session for client %d\n", session.Client.ID())

	// An active recording auto-finalizes to its declared path, as if
	// recording.stop() had been called; bytes-only recordings are lost.
	// With a live browser this runs before stopChan closes, because it
	// needs the connection; with a dead one, what memory holds still
	// delivers — the trace, and the live-muxed video file if readable.
	if session.recorder != nil {
		if alive {
			FinalizeRecordingOnClose(NewAPISession(r, session, ""), session.recorder)
		} else {
			FinalizeRecordingOffline(session.recorder)
		}
	}

	// A persistent profile (#715) needs the browser to exit on its own or
	// the profile writes it has not flushed (cookies, localStorage) are
	// lost: every process-level teardown chromedriver runs is a hard kill.
	// Ask the browser to close itself while the connection still routes;
	// LaunchResult.Close then waits for the exit before killing anything.
	if alive && session.LaunchResult != nil && session.LaunchResult.Persistent {
		r.closePersistentBrowser(session)
	}

	// Signal the routing goroutine to stop
	if alive {
		close(session.stopChan)
	}

	// Stop screenshot loop before closing BiDi (captures use the connection)
	if session.recorder != nil {
		session.recorder.StopScreenshots()
	}

	// Remote mode: end the BiDi session so chromedriver closes Chrome — but
	// only one we created. An attached session belongs to whoever handed us
	// the URL, and ending it would close their browser.
	// stopChan is already closed, so this sends the command and returns
	// without waiting for the response; the connection is closed next anyway.
	if session.ownsRemote && session.BidiConn != nil {
		r.sendInternalCommandWithTimeout(session, "session.end", map[string]interface{}{}, 5*time.Second)
	}

	// Close the browser before the BiDi connection: chromedriver reacts to
	// its BiDi socket closing by force-killing Chrome, which loses profile
	// writes a persistent session (#715) needs flushed. Close quits the
	// session gracefully first; the dead socket below is then harmless.
	// LaunchResult is nil for remote sessions, whose browser is not ours.
	if session.LaunchResult != nil {
		session.LaunchResult.Close()
	}

	// Close BiDi connection
	if session.BidiConn != nil {
		session.BidiConn.Close()
	}

	// A session we created on a classic endpoint is also ours to end;
	// DELETE is what releases the slot on grids and cloud providers.
	if session.classicSession != nil {
		session.classicSession.Delete()
	}

	// Clean up download temp dir
	if session.downloadDir != "" {
		os.RemoveAll(session.downloadDir)
	}

	fmt.Fprintf(os.Stderr, "[router] Browser session closed for client %d\n", session.Client.ID())
}

// CloseAll closes all browser sessions.
func (r *Router) CloseAll() {
	r.sessions.Range(func(key, value interface{}) bool {
		session := value.(*BrowserSession)
		r.closeSession(session, false)
		r.sessions.Delete(key)
		return true
	})
}

func commandContextParam(params map[string]interface{}) string {
	value, _ := params["context"].(string)
	return value
}
