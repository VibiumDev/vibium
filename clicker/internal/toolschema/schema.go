package toolschema

import (
	"sort"

	"github.com/vibium/clicker/internal/paths"
)

// Tool is an MCP tool definition: name, description, and JSON schema for
// its input. It lives here, below every surface, so the MCP server, the
// CLI, and the shared model-tool policy all describe one tool the same way
// (#571).
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

// noPageParam lists the tools that are not scoped to a page: session
// lifecycle, page management, recording control, and plain waits. Every
// other tool accepts an optional page argument (added in GetToolSchemas)
// that pins the call to one browsing context (#383).
var noPageParam = map[string]bool{
	"browser_start":              true,
	"browser_stop":               true,
	"browser_new_page":           true,
	"browser_list_pages":         true,
	"browser_switch_page":        true,
	"browser_sleep":              true,
	"browser_record_start":       true,
	"browser_record_stop":        true,
	"browser_record_start_group": true,
	"browser_record_stop_group":  true,
	"browser_record_start_chunk": true,
	"browser_record_stop_chunk":  true,
	"browser_download_set_dir":   true,
}

// Descriptions shared between a cobra flag's help text and the MCP tool
// schema live here, so the two surfaces cannot contradict each other again
// the way scroll's --selector did (#445). Surface-specific detail is
// appended at the use site, never restated.
const (
	ScrollSelectorDesc = "CSS selector for the element to scroll within"
	ScrollAmountDesc   = "Number of scroll increments"
)

// channelEnum is browser_start's channel enum: every channel of every
// engine, from the same table the CLI and the launch handler validate
// against. The schema cannot express per-engine enums, so the handler does
// that half; what matters here is that a real channel is never refused at
// the schema and a removed one never lingers (#525).
// findSchema is the one locator contract both find tools share.
func findSchema(all bool) map[string]interface{} {
	str := func(desc string) map[string]interface{} {
		return map[string]interface{}{"type": "string", "description": desc}
	}
	props := map[string]interface{}{
		"description": str("Natural-language description of the element, e.g. \"the Add to Cart button\". Stands alone."),
		"image":       str("Reference image as base64 PNG or JPEG (a data: URL is accepted), up to 4 MB. Stands alone. Matched locally; see strategy."),
		"css":         str("CSS selector; exact, never sent to a model. Next to a semantic locator it restricts the candidates"),
		"selector":    str("Same as css"),
		"tag":         str("HTML tag name, e.g. \"h1\""),
		"name":        str("Accessible name filter: the text, label, alt, or aria-label a person would read the element by"),
		"role":        str("ARIA role to match (e.g., \"button\", \"link\", \"textbox\", \"heading\", \"checkbox\")"),
		"text":        str("Find element containing this text"),
		"label":       str("Find input by associated label text or aria-label"),
		"placeholder": str("Find element by placeholder attribute"),
		"testid":      str("Find element by data-testid attribute"),
		"xpath":       str("Find element by XPath expression"),
		"alt":         str("Find element by alt attribute"),
		"title":       str("Find element by title attribute"),
		"strategy": map[string]interface{}{
			"type":        "string",
			"enum":        []string{"auto", "cv", "vlm", "tree"},
			"description": "auto (default): local evidence first, a vision model only when needed and configured. cv: local image matching only, nothing leaves the machine. vlm: vision model only; needs a configured provider. tree: the page's DOM/accessibility tree only",
		},
		"details": map[string]interface{}{
			"type":        "boolean",
			"description": "Include diagnostics: method, whether a model was called, provider and model, raw scores",
		},
		"timeout": map[string]interface{}{
			"type":        "number",
			"description": "Timeout in milliseconds (default: 30000)",
			"default":     30000,
		},
		"provider":        str("AI provider override for this call (same as vibium_check)"),
		"model":           str("Model override for this call; a vision-capable model"),
		"aiBaseURL":       str("AI provider base URL override for this call"),
		"reasoningEffort": str("Reasoning effort override for this call"),
	}
	if all {
		props["limit"] = map[string]interface{}{
			"type":        "number",
			"description": "Maximum number of elements to return (default: 10)",
			"default":     10,
		}
	}
	return map[string]interface{}{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
}

func channelEnum() []string {
	seen := map[string]bool{}
	var out []string
	for _, channels := range paths.EngineChannels {
		for _, c := range channels {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	sort.Strings(out)
	return out
}

// GetToolSchemas returns the list of available MCP tools with their schemas.
func GetToolSchemas() []Tool {
	tools := []Tool{
		{Name: "vibium_run", Description: "Accomplish a goal in the current local browser session using configured AI provider and constrained browser tools. Returns completed or not_completed with evidence. Live only; uses VIBIUM_AI_* configuration.", InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"goal": map[string]interface{}{"type": "string"}}, "required": []string{"goal"}, "additionalProperties": false}},
		{Name: "vibium_check", Description: "Independently verify an explicit claim against the current local Chrome/Firefox session, or a read-only recording zip. Returns passed, failed, or inconclusive with evidence. Recorded mode never launches a browser. Uses shared AI configuration from the server environment.", InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"claim": map[string]interface{}{"type": "string"}, "record": map[string]interface{}{"type": "string", "description": "Optional path to an existing version 8 Vibium record.zip or Playwright trace.zip on this host; selects archive mode instead of the live browser."}}, "required": []string{"claim"}, "additionalProperties": false}},
		{
			Name:        "vibium_say",
			Description: "Speak text into the target. The default is the current session: the phone on a Roadie, or the page's microphone in a browser. With no session open it is this machine's speakers. Returns when playback ends.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text":     map[string]interface{}{"type": "string", "description": "What to say. Give text or file"},
					"file":     map[string]interface{}{"type": "string", "description": "A WAV file to play as it is, in place of text"},
					"target":   map[string]interface{}{"type": "string", "description": "session, local, or a path ending in .wav"},
					"provider": map[string]interface{}{"type": "string", "description": "Text-to-speech provider or preset; the default comes from the server environment"},
					"model":    map[string]interface{}{"type": "string"},
					"voice":    map[string]interface{}{"type": "string"},
					"language": map[string]interface{}{"type": "string"},
					"speed":    map[string]interface{}{"type": "number"},
					"cache":    map[string]interface{}{"type": "boolean", "description": "false renders again instead of replaying cached audio"},
					"cacheDir": map[string]interface{}{"type": "string", "description": "Where rendered audio is kept"},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "vibium_listen",
			Description: "Listen to the target and return what was said. The default is the current session: what the phone or the page plays. With no session open it is this machine's microphone. Hears from the end of the last vibium_say, so a reply that began before this call is not missed. Stops after trailing silence.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"target":       map[string]interface{}{"type": "string", "description": "session, local, or a path ending in .wav"},
					"provider":     map[string]interface{}{"type": "string", "description": "Speech-to-text provider or preset; the default comes from the server environment"},
					"model":        map[string]interface{}{"type": "string"},
					"language":     map[string]interface{}{"type": "string"},
					"silence":      map[string]interface{}{"type": "number", "description": "Trailing silence that ends the reply, in ms (default 1000). 0 turns endpointing off"},
					"timeout":      map[string]interface{}{"type": "number", "description": "How long to wait for speech to start, from this call, in ms (default 10000)"},
					"duration":     map[string]interface{}{"type": "number", "description": "Maximum capture length from this call, in ms (default 30000)"},
					"allowSilence": map[string]interface{}{"type": "boolean", "description": "Return an empty transcript instead of an error when nothing is heard"},
					"path":         map[string]interface{}{"type": "string", "description": "Also save the captured audio as a WAV file"},
					"transcribe":   map[string]interface{}{"type": "boolean", "description": "false captures without a transcript; speech onset and reply latency are still measured"},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_start",
			Description: "Start a browser session",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"headless": map[string]interface{}{
						"type":        "boolean",
						"description": "Run browser in headless mode (no visible window)",
						"default":     false,
					},
					"engine": map[string]interface{}{
						"type":        "string",
						"description": "Browser engine to launch",
						"enum":        []string{"chrome", "firefox"},
						"default":     "chrome",
					},
					"channel": map[string]interface{}{
						"type":        "string",
						"description": "Release channel of the selected engine; chrome: stable (default), beta, dev, canary; firefox: release (default), beta",
						"enum":        channelEnum(),
					},
					"userDataDir": map[string]interface{}{
						"type":        "string",
						"description": "Persistent browser profile directory, created if missing and reused across sessions (cookies, logins survive); omit for a temporary profile wiped on close",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_navigate",
			Description: "Navigate to a URL in the browser",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"url": map[string]interface{}{
						"type":        "string",
						"description": "The URL to navigate to",
					},
				},
				"required":             []string{"url"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_click",
			Description: "Click an element by CSS selector. Waits for element to be visible, stable, and enabled.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to click",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_type",
			Description: "Type text into an element by CSS selector, or, with no selector, into whatever has focus. With a selector, waits for the element to be visible, stable, enabled, and editable.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to type into. Omit it to type into the focused element, or on a device with no DOM.",
					},
					"text": map[string]interface{}{
						"type":        "string",
						"description": "The text to type",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"text"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_screenshot",
			Description: "Capture a screenshot of the current page",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"filename": map[string]interface{}{
						"type":        "string",
						"description": "Optional filename to save the screenshot (e.g., screenshot.png)",
					},
					"fullPage": map[string]interface{}{
						"type":        "boolean",
						"description": "Capture the full page (entire document) instead of just the viewport (default: false)",
						"default":     false,
					},
					"annotate": map[string]interface{}{
						"type":        "boolean",
						"description": "Annotate interactive elements with numbered labels (default: false)",
						"default":     false,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_find",
			Description: "Find one element and register it as an @eN ref for later tools. Give a natural-language description, a reference image, or an exact locator: css (a CSS selector), tag, or a semantic locator (role, text, label, placeholder, testid, xpath, alt, title); role combines with text and the others. A description is matched against the page's names and roles first; when that is not enough and an AI provider is configured, the screenshot goes to a vision model. An image is matched locally first and only then, if a provider is configured, sent to the model with the screenshot. Explicit locators never call a model.",
			InputSchema: findSchema(false),
		},
		{
			Name:        "browser_find_all",
			Description: "Find every element matching a description, reference image, or locator, each registered as an @eN ref. Returns an empty list when nothing matches.",
			InputSchema: findSchema(true),
		},
		{
			Name:        "browser_evaluate",
			Description: "Execute JavaScript in the browser to extract data, query the DOM, or inspect page state. Returns the evaluated result. Use this to get text content, attributes, element data, or any information from the page.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"expression": map[string]interface{}{
						"type":        "string",
						"description": "JavaScript expression to evaluate",
					},
				},
				"required":             []string{"expression"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_stop",
			Description: "Stop the browser session",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_html",
			Description: "Get the HTML content of the page or a specific element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for a specific element (optional, defaults to full page HTML)",
					},
					"outer": map[string]interface{}{
						"type":        "boolean",
						"description": "Return outerHTML instead of innerHTML (default: false)",
						"default":     false,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_wait",
			Description: "Wait for an element to reach a specified state (attached, visible, or hidden)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to wait for",
					},
					"state": map[string]interface{}{
						"type":        "string",
						"description": "State to wait for: \"attached\" (exists in DOM), \"visible\" (visible on page), or \"hidden\" (not found or not visible)",
						"enum":        []string{"attached", "visible", "hidden"},
						"default":     "attached",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_new_page",
			Description: "Open a new browser page, optionally navigating to a URL",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"url": map[string]interface{}{
						"type":        "string",
						"description": "URL to navigate to in the new page (optional)",
					},
					"isolated": map[string]interface{}{
						"type": "boolean",
						"description": "Open the page in its own isolated context with separate cookies and storage (default: false). " +
							"Concurrent callers sharing this server should open an isolated page and pass its id as the page argument on every call.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_list_pages",
			Description: "List all open browser pages with their URLs",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_switch_page",
			Description: "Switch to a browser page by index or URL substring",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"index": map[string]interface{}{
						"type":        "number",
						"description": "Page index (0-based) from browser_list_pages",
					},
					"url": map[string]interface{}{
						"type":        "string",
						"description": "URL substring to match (alternative to index)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_close_page",
			Description: "Close a browser page by id or index (default: current page)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"index": map[string]interface{}{
						"type":        "number",
						"description": "Page index to close; omit to close the current page; ignored when a page id is given",
						"default":     0,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_hover",
			Description: "Hover over an element by CSS selector",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to hover over",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_select",
			Description: "Select an option in a <select> element by value",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the <select> element",
					},
					"value": map[string]interface{}{
						"type":        "string",
						"description": "The value to select",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector", "value"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_scroll",
			Description: "Scroll the page or a specific element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"direction": map[string]interface{}{
						"type":        "string",
						"description": "Scroll direction: up, down, left, right (default: down)",
						"enum":        []string{"up", "down", "left", "right"},
						"default":     "down",
					},
					"amount": map[string]interface{}{
						"type":        "number",
						"description": ScrollAmountDesc + " (default: 3)",
						"default":     3,
					},
					"selector": map[string]interface{}{
						"type":        "string",
						"description": ScrollSelectorDesc + " (optional; without it the page scrolls at the viewport center)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_keys",
			Description: "Press a key or key combination (e.g., \"Enter\", \"Control+a\", \"Shift+Tab\")",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"keys": map[string]interface{}{
						"type":        "string",
						"description": "Key or key combination to press (e.g., \"Enter\", \"Control+a\", \"Shift+ArrowDown\")",
					},
				},
				"required":             []string{"keys"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_text",
			Description: "Get the text content of the page or a specific element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for a specific element (optional, defaults to full page text)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_url",
			Description: "Get the current page URL",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_title",
			Description: "Get the current page title",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_a11y_tree",
			Description: "Get the accessibility tree of the current page. Returns a tree of ARIA roles, names, and states — useful for understanding page structure without visual rendering.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"everything": map[string]interface{}{
						"type":        "boolean",
						"description": "Show all nodes including generic containers. Default: false",
						"default":     false,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_install",
			Description: "Install a fake clock on the page, overriding Date, setTimeout, setInterval, requestAnimationFrame, and performance.now",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"time": map[string]interface{}{
						"type":        "number",
						"description": "Initial time as epoch milliseconds (optional)",
					},
					"timezone": map[string]interface{}{
						"type":        "string",
						"description": "IANA timezone ID to override (e.g. 'America/New_York', 'Europe/London')",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_fast_forward",
			Description: "Jump the fake clock forward by N milliseconds, firing each due timer at most once",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"ticks": map[string]interface{}{
						"type":        "number",
						"description": "Number of milliseconds to fast-forward",
					},
				},
				"required":             []string{"ticks"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_run_for",
			Description: "Advance the fake clock by N milliseconds, firing all time-related callbacks systematically",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"ticks": map[string]interface{}{
						"type":        "number",
						"description": "Number of milliseconds to advance",
					},
				},
				"required":             []string{"ticks"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_pause_at",
			Description: "Jump the fake clock to a specific time and pause — no timers fire until resumed or advanced",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"time": map[string]interface{}{
						"type":        "number",
						"description": "Time as epoch milliseconds to pause at",
					},
				},
				"required":             []string{"time"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_resume",
			Description: "Resume real-time progression from the current fake clock time",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_set_fixed_time",
			Description: "Freeze Date.now() at a specific value permanently. Timers still run.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"time": map[string]interface{}{
						"type":        "number",
						"description": "Time as epoch milliseconds to freeze at",
					},
				},
				"required":             []string{"time"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_set_system_time",
			Description: "Set Date.now() to a specific value without triggering any timers",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"time": map[string]interface{}{
						"type":        "number",
						"description": "Time as epoch milliseconds to set",
					},
				},
				"required":             []string{"time"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "page_clock_set_timezone",
			Description: "Override the browser timezone. Pass an IANA timezone ID (e.g. 'America/New_York'), or empty string to reset to system default",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"timezone": map[string]interface{}{
						"type":        "string",
						"description": "IANA timezone ID (e.g. 'America/New_York', 'Europe/London', 'Asia/Tokyo'). Empty string resets to system default.",
					},
				},
				"required":             []string{"timezone"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_fill",
			Description: "Clear an input field and type new text. Waits for element to be editable, clears existing value, then types. Use this instead of browser_type when you want to replace the field contents.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the input element",
					},
					"text": map[string]interface{}{
						"type":        "string",
						"description": "The text to fill in",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector", "text"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_press",
			Description: "Press a key or key combination on a specific element or the focused element. If selector is given, clicks the element first to focus it, then presses the key.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"key": map[string]interface{}{
						"type":        "string",
						"description": "Key or key combination to press (e.g., \"Enter\", \"Control+a\", \"Escape\")",
					},
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to focus before pressing (optional, defaults to currently focused element)",
					},
				},
				"required":             []string{"key"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_back",
			Description: "Navigate back in browser history (like clicking the back button)",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_forward",
			Description: "Navigate forward in browser history (like clicking the forward button)",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_reload",
			Description: "Reload the current page. Waits for the page to fully load.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_value",
			Description: "Get the current value of an input, textarea, or select element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the form element",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_attribute",
			Description: "Get the value of an HTML attribute on an element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element",
					},
					"attribute": map[string]interface{}{
						"type":        "string",
						"description": "Attribute name to retrieve (e.g., \"href\", \"src\", \"class\", \"data-id\")",
					},
				},
				"required":             []string{"selector", "attribute"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_is_visible",
			Description: "Check if an element is visible on the page. Returns true/false without throwing errors.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set",
			Description: "Set checkbox/radio selection. Defaults to true; false clears a checkbox. Idempotent.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"value": map[string]interface{}{"type": "boolean", "default": true, "description": "Desired selection state; false clears a checkbox"},
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the checkbox or radio button",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_unset",
			Description: "Uncheck a checkbox. Idempotent — does nothing if already unchecked.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the checkbox",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_scroll_into_view",
			Description: "Scroll an element into view, centering it on screen",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the element to scroll into view",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_wait_for_url",
			Description: "Wait until the page URL contains a given substring",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"pattern": map[string]interface{}{
						"type":        "string",
						"description": "Substring to match in the URL",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"pattern"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_wait_for_load",
			Description: "Wait until the page reaches the \"complete\" ready state (all resources loaded)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_sleep",
			Description: "Pause execution for a specified number of milliseconds. Use sparingly — prefer browser_wait or browser_wait_for_url when possible.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"ms": map[string]interface{}{
						"type":        "number",
						"description": "Number of milliseconds to sleep (max 30000)",
					},
				},
				"required":             []string{"ms"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_map",
			Description: "Map interactive page elements with @refs for targeting. Returns a list of interactive elements (buttons, links, inputs, etc.) each with a short @ref like @e1, @e2. Use these refs as selectors in other commands (click, fill, etc.).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector to scope element discovery to a subtree (e.g. \"nav\", \"#sidebar\")",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_diff_map",
			Description: "Compare current page state vs last map. Shows additions (+) and removals (-) since the last browser_map call.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_pdf",
			Description: "Save the current page as a PDF file",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"filename": map[string]interface{}{
						"type":        "string",
						"description": "Output filename for the PDF (e.g., page.pdf)",
					},
					"landscape": map[string]interface{}{
						"type":        "boolean",
						"description": "Landscape orientation (default: portrait)",
					},
					"scale": map[string]interface{}{
						"type":        "number",
						"description": "Print scale, 0.1-2 (default: 1)",
					},
					"background": map[string]interface{}{
						"type":        "boolean",
						"description": "Print background graphics (default: false)",
					},
					"marginTop": map[string]interface{}{
						"type":        "number",
						"description": "Top margin in cm (default: 1)",
					},
					"marginBottom": map[string]interface{}{
						"type":        "number",
						"description": "Bottom margin in cm (default: 1)",
					},
					"marginLeft": map[string]interface{}{
						"type":        "number",
						"description": "Left margin in cm (default: 1)",
					},
					"marginRight": map[string]interface{}{
						"type":        "number",
						"description": "Right margin in cm (default: 1)",
					},
					"pageWidth": map[string]interface{}{
						"type":        "number",
						"description": "Page width in cm (default: 21.59)",
					},
					"pageHeight": map[string]interface{}{
						"type":        "number",
						"description": "Page height in cm (default: 27.94)",
					},
					"pageRanges": map[string]interface{}{
						"type":        "array",
						"items":       map[string]interface{}{"type": []string{"string", "integer"}},
						"description": "Pages to print, e.g. [1, \"3-5\"] (default: all)",
					},
					"shrinkToFit": map[string]interface{}{
						"type":        "boolean",
						"description": "Shrink content to fit the page width (default: true)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_highlight",
			Description: "Highlight an element with a red outline for 3 seconds. Useful for visual debugging.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the element to highlight",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_dblclick",
			Description: "Double-click an element by CSS selector or @ref",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the element to double-click",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_focus",
			Description: "Focus an element by CSS selector or @ref",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the element to focus",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_count",
			Description: "Count the number of elements matching a CSS selector",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector to count matches for",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_is_enabled",
			Description: "Check if an element is enabled (not disabled). Returns true/false.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the element",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_is_set",
			Description: "Check if a checkbox or radio button is checked. Returns true/false.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the checkbox/radio element",
					},
				},
				"required":             []string{"selector"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_wait_for_text",
			Description: "Wait until specific text appears on the page",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "Text to wait for on the page",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"text"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_wait_for_fn",
			Description: "Wait until a JavaScript expression returns a truthy value",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"expression": map[string]interface{}{
						"type":        "string",
						"description": "JavaScript expression to evaluate (e.g., \"window.ready === true\")",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"expression"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_dialog_accept",
			Description: "Accept a dialog (alert, confirm, prompt). Optionally provide text for prompt dialogs.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "Text to enter in the prompt dialog (optional)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_dialog_dismiss",
			Description: "Dismiss a dialog (cancel/close)",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_cookies",
			Description: "List all cookies for the current page",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_cookie",
			Description: "Set a cookie",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Cookie name",
					},
					"value": map[string]interface{}{
						"type":        "string",
						"description": "Cookie value",
					},
					"domain": map[string]interface{}{
						"type":        "string",
						"description": "Cookie domain (optional, defaults to current page domain)",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Cookie path (optional, defaults to /)",
					},
				},
				"required":             []string{"name", "value"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_delete_cookies",
			Description: "Delete cookies. If name is given, deletes that cookie. Otherwise deletes all cookies.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Cookie name to delete (optional, omit to delete all)",
					},
				},
				"additionalProperties": false,
			},
		},
		// --- Mouse primitives ---
		{
			Name:        "browser_mouse_move",
			Description: "Move the mouse to specific coordinates",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"x": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate",
					},
					"y": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate",
					},
				},
				"required":             []string{"x", "y"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_mouse_down",
			Description: "Press a mouse button down at the current position",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"button": map[string]interface{}{
						"type":        "number",
						"description": "Mouse button (0=left, 1=middle, 2=right). Default: 0",
						"default":     0,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_mouse_up",
			Description: "Release a mouse button at the current position",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"button": map[string]interface{}{
						"type":        "number",
						"description": "Mouse button (0=left, 1=middle, 2=right). Default: 0",
						"default":     0,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_mouse_click",
			Description: "Click at coordinates or at the current mouse position. If x and y are provided, moves the mouse there first.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"x": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate to click at",
					},
					"y": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate to click at",
					},
					"button": map[string]interface{}{
						"type":        "number",
						"description": "Mouse button (0=left, 1=middle, 2=right). Default: 0",
						"default":     0,
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_tap",
			Description: "Tap a touch pointer at coordinates, or on an element given as a selector or @ref (for touchscreen devices and phones)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref to tap at its center, instead of x and y",
					},
					"x": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate to tap at",
					},
					"y": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate to tap at",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_swipe",
			Description: "Swipe a touch pointer, finger held down for the move (for touchscreen devices and phones). Give a direction, or x1, y1, x2, y2. A direction swipe starts at the viewport center, or at an edge with from, and moves half the viewport unless distance says otherwise. On a phone through Roadie, from: bottom with direction: up goes home, from: top with direction: down opens Notification Center or the notification shade, and from: top-right with direction: down opens Control Center on an iPhone",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"direction": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"up", "down", "left", "right"},
						"description": "Which way the finger moves. Instead of x1, y1, x2, y2",
					},
					"from": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"top", "bottom", "left", "right", "top-left", "top-right", "bottom-left", "bottom-right", "center"},
						"description": "Where a direction swipe starts: an edge or corner of the viewport, or its center (default)",
					},
					"fromX": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate a direction swipe starts at, with fromY. Instead of from",
					},
					"fromY": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate a direction swipe starts at, with fromX",
					},
					"distance": map[string]interface{}{
						"type":        "number",
						"description": "How far a direction swipe moves, in pixels (default: half the viewport)",
					},
					"x1": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate to start from",
					},
					"y1": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate to start from",
					},
					"x2": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate to end at",
					},
					"y2": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate to end at",
					},
					"speed": map[string]interface{}{
						"type":        []string{"string", "number"},
						"description": "slow, normal, fast, or pixels per second. Instead of duration",
					},
					"duration": map[string]interface{}{
						"type":        "number",
						"description": "How long the move takes in milliseconds (default: 300)",
						"default":     300,
					},
					"hold": map[string]interface{}{
						"type":        "number",
						"description": "Milliseconds the finger rests at the end before lifting (a slow swipe up from the bottom with a hold opens the app switcher)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_long_press",
			Description: "Press and hold a touch pointer at coordinates (for touchscreen devices and phones)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"x": map[string]interface{}{
						"type":        "number",
						"description": "X coordinate to press at",
					},
					"y": map[string]interface{}{
						"type":        "number",
						"description": "Y coordinate to press at",
					},
					"duration": map[string]interface{}{
						"type":        "number",
						"description": "How long to hold the press in milliseconds (default: 500)",
						"default":     500,
					},
				},
				"required":             []string{"x", "y"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_drag",
			Description: "Drag from one element to another",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"source": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the source element",
					},
					"target": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector or @ref for the target element",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"source", "target"},
				"additionalProperties": false,
			},
		},
		// --- Emulation ---
		{
			Name:        "browser_set_locale",
			Description: "Make the page report a locale, so a site that follows the browser language (navigator.language, Accept-Language, number and date formats) can be pinned to one",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"locale": map[string]interface{}{
						"type":        "string",
						"description": "Language tag, e.g. \"de-DE\" or \"ja\". An empty string removes the override",
					},
				},
				"required":             []string{"locale"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_viewport",
			Description: "Set the browser viewport size",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"width": map[string]interface{}{
						"type":        "number",
						"description": "Viewport width in pixels",
					},
					"height": map[string]interface{}{
						"type":        "number",
						"description": "Viewport height in pixels",
					},
					"devicePixelRatio": map[string]interface{}{
						"type":        "number",
						"description": "Device pixel ratio (optional, e.g., 2 for Retina)",
					},
				},
				"required":             []string{"width", "height"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_viewport",
			Description: "Get the current viewport dimensions",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_get_window",
			Description: "Get the OS browser window dimensions and state",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_window",
			Description: "Set the OS browser window size, position, or state",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"width": map[string]interface{}{
						"type":        "number",
						"description": "Window width in pixels",
					},
					"height": map[string]interface{}{
						"type":        "number",
						"description": "Window height in pixels",
					},
					"x": map[string]interface{}{
						"type":        "number",
						"description": "Window x position in pixels",
					},
					"y": map[string]interface{}{
						"type":        "number",
						"description": "Window y position in pixels",
					},
					"state": map[string]interface{}{
						"type":        "string",
						"description": "Window state: normal, maximized, minimized, or fullscreen",
						"enum":        []string{"normal", "maximized", "minimized", "fullscreen"},
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_emulate_media",
			Description: "Override CSS media features (color scheme, reduced motion, etc.)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"media": map[string]interface{}{
						"type":        "string",
						"description": "Media type: \"screen\" or \"print\"",
						"enum":        []string{"screen", "print"},
					},
					"colorScheme": map[string]interface{}{
						"type":        "string",
						"description": "Color scheme: \"light\", \"dark\", or \"no-preference\"",
						"enum":        []string{"light", "dark", "no-preference"},
					},
					"reducedMotion": map[string]interface{}{
						"type":        "string",
						"description": "Reduced motion: \"reduce\" or \"no-preference\"",
						"enum":        []string{"reduce", "no-preference"},
					},
					"forcedColors": map[string]interface{}{
						"type":        "string",
						"description": "Forced colors: \"active\" or \"none\"",
						"enum":        []string{"active", "none"},
					},
					"contrast": map[string]interface{}{
						"type":        "string",
						"description": "Contrast preference: \"more\", \"less\", or \"no-preference\"",
						"enum":        []string{"more", "less", "no-preference"},
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_geolocation",
			Description: "Override the browser geolocation",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"latitude": map[string]interface{}{
						"type":        "number",
						"description": "Latitude (-90 to 90)",
					},
					"longitude": map[string]interface{}{
						"type":        "number",
						"description": "Longitude (-180 to 180)",
					},
					"accuracy": map[string]interface{}{
						"type":        "number",
						"description": "Accuracy in meters (default: 1)",
						"default":     1,
					},
				},
				"required":             []string{"latitude", "longitude"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_permission",
			Description: "Grant, deny or reset a browser permission (geolocation, notifications, camera, microphone, ...) for an origin, so a page that asks for it gets an answer without a prompt",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Permission name, e.g. \"geolocation\", \"notifications\", \"camera\", \"microphone\", \"clipboard-read\". The browser decides which names it knows",
					},
					"state": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"granted", "denied", "prompt"},
						"description": "granted or denied answers the request; prompt resets it to asking",
					},
					"origin": map[string]interface{}{
						"type":        "string",
						"description": "Origin the permission applies to, e.g. \"https://example.com\" (default: the current page's origin)",
					},
				},
				"required":             []string{"name", "state"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_set_content",
			Description: "Replace the page HTML content",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"html": map[string]interface{}{
						"type":        "string",
						"description": "HTML content to set",
					},
				},
				"required":             []string{"html"},
				"additionalProperties": false,
			},
		},
		// --- Frames ---
		{
			Name:        "browser_frames",
			Description: "List all child frames (iframes) on the current page",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_frame",
			Description: "Find a frame by name (exact match) or URL (substring match)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"nameOrUrl": map[string]interface{}{
						"type":        "string",
						"description": "Frame name (exact match) or URL substring to find",
					},
				},
				"required":             []string{"nameOrUrl"},
				"additionalProperties": false,
			},
		},
		// --- Upload ---
		{
			Name:        "browser_upload",
			Description: "Set files on an input[type=file] element",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"selector": map[string]interface{}{
						"type":        "string",
						"description": "CSS selector for the file input element",
					},
					"files": map[string]interface{}{
						"type":        "array",
						"description": "Array of absolute file paths to upload",
						"items": map[string]interface{}{
							"type": "string",
						},
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Timeout in milliseconds (default: 30000)",
						"default":     30000,
					},
				},
				"required":             []string{"selector", "files"},
				"additionalProperties": false,
			},
		},
		// --- Recording ---
		{
			Name:        "browser_record_start",
			Description: "Start a browser recording (screenshots and/or HTML snapshots). Output is Playwright trace viewer compatible.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name for the recording (default: \"record\"; also seeds the default filename stem)",
					},
					"title": map[string]interface{}{
						"type":        "string",
						"description": "Title shown in trace viewer (defaults to name)",
					},
					"screenshots": map[string]interface{}{
						"type":        "boolean",
						"description": "Capture screenshots after each action (default: true)",
						"default":     true,
					},
					"snapshots": map[string]interface{}{
						"type":        "boolean",
						"description": "Capture HTML snapshots (default: false)",
						"default":     false,
					},
					"sources": map[string]interface{}{
						"type":        "boolean",
						"description": "Include source information (default: false)",
						"default":     false,
					},
					"bidi": map[string]interface{}{
						"type":        "boolean",
						"description": "Record raw BiDi commands in the recording (default: false)",
						"default":     false,
					},
					"format": map[string]interface{}{
						"type":        "string",
						"description": "Screenshot format: \"jpeg\" or \"png\" (default: \"jpeg\")",
						"enum":        []string{"jpeg", "png"},
						"default":     "jpeg",
					},
					"quality": map[string]interface{}{
						"type":        "number",
						"description": "JPEG quality 0.0-1.0 (default: 0.5, ignored for png)",
						"default":     0.5,
					},
					"video": map[string]interface{}{
						"type":        "boolean",
						"description": "Omit to record video when it can be had: the engine's screencast (Firefox 154+), or the device's screen stream on a station or Roadie session. Set true to require video — fails with an explanatory error on Chrome. Set false to disable.",
					},
					"video_width": map[string]interface{}{
						"type":        "number",
						"description": "Video width in pixels (defaults to the viewport)",
					},
					"video_height": map[string]interface{}{
						"type":        "number",
						"description": "Video height in pixels (defaults to the viewport)",
					},
					"video_frame_rate": map[string]interface{}{
						"type":        "number",
						"description": "Video frame rate (engine default if omitted)",
					},
					"video_remote": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"keep"},
						"description": "On a remote browser connection, \"keep\" records anyway and leaves the video on the remote host; the stop result reports its remote path. Retrieval and cleanup are the caller's.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Where the recording ZIP lands at stop (default: a timestamped record-<timestamp>.zip in the server's working directory, or ~/Documents/Vibium when that isn't writable)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_record_stop",
			Description: "Stop recording and save to a Playwright-compatible trace ZIP file (with the video track when one was recorded). With upload, the ZIP also goes to the Record Store of the station the browser is connected through.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Output file path (overrides the path declared at start; default: record.zip)",
					},
					"upload": map[string]interface{}{
						"type":        "boolean",
						"description": "Also upload the ZIP to the station the browser is connected through (its Record Store) and report its URL. Needs a remote connection with an API key; the file is saved locally either way.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_record_start_group",
			Description: "Start a named group in the recording (groups nest actions in the trace viewer)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name for the group",
					},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_record_stop_group",
			Description: "End the current recording group",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_record_start_chunk",
			Description: "Start a new chunk within the current recording (for splitting long recordings)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name for the chunk",
					},
					"title": map[string]interface{}{
						"type":        "string",
						"description": "Title shown in trace viewer (defaults to name)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_record_stop_chunk",
			Description: "Package the current recording chunk into a ZIP file (recording remains active)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Output file path (default: chunk.zip)",
					},
				},
				"additionalProperties": false,
			},
		},
		// --- Storage state ---
		{
			Name:        "browser_storage_state",
			Description: "Export cookies, localStorage, and sessionStorage as JSON",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "browser_restore_storage",
			Description: "Restore cookies and storage from a JSON state file",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Path to the JSON state file",
					},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
		},
		// --- Downloads ---
		{
			Name:        "browser_download_set_dir",
			Description: "Set the download directory for the browser",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Directory path for downloads",
					},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
		},
	}

	// One definition of the page argument for every page-scoped tool, added
	// here instead of once per literal so a new tool cannot forget it.
	for i := range tools {
		if noPageParam[tools[i].Name] {
			continue
		}
		props, ok := tools[i].InputSchema["properties"].(map[string]interface{})
		if !ok {
			continue
		}
		props["page"] = map[string]interface{}{
			"type": "string",
			"description": "Page id (from browser_new_page or browser_list_pages) that pins this call to that page instead of the globally current one. " +
				"Concurrent callers sharing this server should create their own page and pass its id on every call.",
		}
	}
	for i := range tools {
		if tools[i].Name == "vibium_check" || tools[i].Name == "vibium_run" {
			props := tools[i].InputSchema["properties"].(map[string]interface{})
			props["baseURL"] = map[string]interface{}{"type": "string", "description": "Site under test: opened first unless the current page already shares its origin, and relative browser_navigate paths resolve against it. Not the AI provider endpoint; that is aiBaseURL."}
			for _, name := range []string{"provider", "model", "aiBaseURL", "reasoningEffort"} {
				description := "Per-call model setting override. Changing provider clears inherited model, endpoint, and reasoning effort. Credentials come from the runtime environment."
				if name == "aiBaseURL" {
					description = "Per-call override for the AI provider's API base URL (the model endpoint, not the site under test). Changing provider clears it. Credentials come from the runtime environment."
				}
				props[name] = map[string]interface{}{"type": "string", "description": description}
			}
		}
	}

	return tools
}
