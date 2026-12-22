package agent

import "testing"

// mcpToolToMethod labels a trace with the operation a tool performs, so an MCP
// trace reads the same as a client trace for the same action. map and
// highlight were mislabeled as page.eval; a11y_tree was already correct (#903).
func TestMcpToolToMethodLabels(t *testing.T) {
	cases := map[string]string{
		"browser_map":       "vibium:page.map",
		"browser_highlight": "vibium:element.highlight",
		"browser_a11y_tree": "vibium:page.a11yTree",
	}
	for tool, want := range cases {
		if got := mcpToolToMethod(tool); got != want {
			t.Errorf("mcpToolToMethod(%q) = %q, want %q", tool, got, want)
		}
	}
}
