package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/vibium/clicker/internal/api"
	"github.com/vibium/clicker/internal/browser"
)

// installingMarker is printed to stderr right before a browser install starts.
// All three client libraries (JS, Python, Java) match this exact substring to
// extend their ready-signal deadline while the download runs — do not reword
// it without updating the clients.
const installingMarker = "[pipe] installing browser"

func newPipeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pipe",
		Short: "Run as a child process communicating via stdin/stdout pipes",
		Long: `Start vibium in pipe mode where protocol messages are exchanged
over stdin (commands) and stdout (responses/events) as newline-delimited JSON.
Diagnostic output goes to stderr. This mode is used by client libraries.

Use --connect to proxy to a remote BiDi endpoint instead of launching a local browser.`,
		Example: `  { echo '{"id":1,"method":"vibium:browser.page","params":{}}'; cat; } | vibium pipe --headless
  # Drive the protocol by hand; Ctrl-C when done. cat holds stdin open past
  # the browser launch. A bare echo closes it first and the command comes
  # back {"type":"error","message":"connection closed"}.

  # Read-only archive commands, no browser startup
  vibium pipe --no-browser

  # Connect to a remote browser
  vibium pipe --connect ws://remote:9515

  # Connect with auth header
  vibium pipe --connect wss://cloud.example.com/bidi --connect-header "Authorization: Bearer token"

  # Classic WebDriver endpoint (Selenium Grid, cloud grid): vibium creates
  # a session with webSocketUrl:true and connects to the BiDi URL it returns
  vibium pipe --connect https://USER:KEY@grid.example.com/wd/hub \
    --connect-caps '{"vendor:options":{"someOption":"value"}}'`,
		Run: func(cmd *cobra.Command, args []string) {
			connectURL, _ := cmd.Flags().GetString("connect")
			headerStrs, _ := cmd.Flags().GetStringArray("connect-header")
			capsJSON, _ := cmd.Flags().GetString("connect-caps")

			var connectHeaders http.Header
			if len(headerStrs) > 0 {
				connectHeaders = make(http.Header)
				for _, h := range headerStrs {
					parts := strings.SplitN(h, ":", 2)
					if len(parts) == 2 {
						connectHeaders.Add(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
					}
				}
			}

			noBrowser, _ := cmd.Flags().GetBool("no-browser")
			if noBrowser && connectURL != "" {
				printError(fmt.Errorf("--no-browser cannot be combined with --connect"))
				return
			}
			browserArgs, _ := cmd.Flags().GetStringArray("browser-arg")
			runPipe(connectURL, connectHeaders, noBrowser, parseConnectCaps(capsJSON), browserArgs)
		},
	}
	cmd.Flags().Bool("no-browser", false, "Start the existing pipe runtime for read-only archive commands without installing or launching a browser")
	cmd.Flags().String("connect", "", "Connect to a remote BiDi WebSocket URL instead of launching a local browser")
	cmd.Flags().StringArray("connect-header", nil, "HTTP header for WebSocket connect (repeatable, format: \"Key: Value\")")
	cmd.Flags().String("connect-caps", "", "Extra alwaysMatch capabilities for classic WebDriver endpoints (JSON object)")
	// Repeatable so each flag is one whole argument, no splitting or quoting:
	//   vibium pipe --browser-arg --user-agent=Bot/1 --browser-arg --lang=fr
	cmd.Flags().StringArray("browser-arg", nil, "Extra engine command-line flag for a locally launched browser (repeatable)")
	return cmd
}

func runPipe(connectURL string, connectHeaders http.Header, noBrowser bool, connectCaps map[string]interface{}, browserArgs []string) {
	// Save a reference to the real fd 1 for protocol output BEFORE redirecting.
	fd, err := dupFd(os.Stdout.Fd())
	if err != nil {
		fmt.Fprintf(os.Stderr, "[pipe] Failed to dup stdout: %v\n", err)
		os.Exit(1)
	}
	protocolOut := os.NewFile(fd, "protocolOut")

	// Redirect os.Stdout to stderr so any stray fmt.Print / log output
	// doesn't corrupt the protocol stream.
	os.Stdout = os.Stderr

	// Ensure the selected engine is installed before the router launches it,
	// so client libraries don't each orchestrate is-installed/install
	// themselves (#312). Runs after the redirect above: installer output and
	// download progress land on stderr, which clients already drain. The
	// marker line must precede any network call (EngineInstalled only stats
	// local paths) — clients see it and extend their ready deadline once,
	// covering the download.
	if !noBrowser && connectURL == "" && !browser.SkipBrowserDownload() && !browser.EngineInstalled(engineName) {
		fmt.Fprintf(os.Stderr, "%s (%s)\n", installingMarker, engineName)
		if err := browser.EnsureInstalled(engineName); err != nil {
			fmt.Fprintf(os.Stderr, "[pipe] Failed to install browser: %v\n", err)
			os.Exit(1)
		}
	}

	// Reclaim Chrome profile dirs orphaned by earlier crashed/killed sessions.
	// A clean shutdown removes a session's own dir, but any hard kill (crash,
	// test timeout, `make test`'s pkill -9) leaks it, and nothing swept them.
	// Parallel-safe: dirs referenced by a live process are spared (#706), and
	// the minAge filter covers a dir between creation and launch.
	// In the background: thousands of dirs take longer than the client waits.
	if !noBrowser {
		go browser.CleanupOrphanedBrowserTempDirs(time.Minute)
	}

	router := api.NewRouter(engineName, headless, connectURL, connectHeaders, connectCaps)
	router.SetBrowserArgs(browserArgs)
	router.SetUserDataDir(userDataDir)
	client := api.NewPipeClientConn(protocolOut)

	// OnClientConnect blocks until Chrome is launched, BiDi connected,
	// and events subscribed — the client won't see messages until it's ready.
	if !noBrowser {
		router.OnClientConnect(client)
	} else {
		// With no session, say and listen use this machine or a WAV file.
		router.SetSessionless(true)
	}

	// Send ready signal so the client knows it can start sending commands.
	ready := map[string]interface{}{
		"method": "vibium:lifecycle.ready",
		"params": map[string]interface{}{
			"version": version,
		},
	}
	readyJSON, _ := json.Marshal(ready)
	if err := client.Send(string(readyJSON)); err != nil {
		fmt.Fprintf(os.Stderr, "[pipe] Failed to send ready signal: %v\n", err)
		os.Exit(1)
	}

	// Handle signals for clean shutdown
	sigCh := make(chan os.Signal, 1)
	notifyShutdownSignals(sigCh)

	// Read commands from stdin line by line
	done := make(chan struct{})
	go func() {
		defer close(done)
		scanner := bufio.NewScanner(os.Stdin)
		// Allow large messages (10MB, matching WebSocket limit)
		scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				continue
			}
			router.OnClientMessage(client, line)
		}
	}()

	// Wait for stdin EOF or signal
	select {
	case <-done:
		// stdin closed (parent process ended or sent EOF)
	case <-sigCh:
		// Received SIGTERM/SIGINT
	}

	// Clean up: kill THIS process's chromedriver process tree, remove its
	// user-data-dir, and sweep any orphaned Chrome processes. Connect mode
	// launched nothing, so it has no orphans — and the sweep matches on
	// vibium's Chrome cache dir, which would kill a chromedriver the user
	// started themselves on this machine and handed us the URL for.
	router.OnClientDisconnect(client)
	router.CloseAll()
	if !noBrowser && connectURL == "" {
		browser.KillOrphanedChromeProcesses()
		browser.KillOrphanedFirefoxProcesses()
	}

	protocolOut.Close()
}
