package mlcore

import (
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef"

// The clear-tool vocabulary is data, with no silent default: a zero
// Minimiser (nil list) hashes every tool name, the harness's list comes
// only from HarnessMinimiser, and a caller's own list replaces it.
func TestMinimiser_ClearToolNames(t *testing.T) {
	h := NewHasherWithKey([]byte(testKey))
	hashed := func(got string) bool {
		return strings.HasPrefix(got, MCPToolPrefix) && len(got) == len(MCPToolPrefix)+16
	}

	zero := Minimiser{Hasher: h}
	for _, n := range []string{"kenaz__bash", "kenaz__read_file", "harness-self__harness_read_list_sessions"} {
		if got := zero.ToolName(n); !hashed(got) {
			t.Errorf("zero Minimiser: %s -> %q, want mcp:<16 hex> (nil ClearToolNames hashes every name)", n, got)
		}
	}

	harness := HarnessMinimiser(h)
	for _, n := range BuiltinToolNames {
		if got := harness.ToolName(n); got != n {
			t.Errorf("HarnessMinimiser: %s -> %q, want clear", n, got)
		}
	}
	if got := harness.ToolName("github__create_issue"); !hashed(got) {
		t.Errorf("HarnessMinimiser: github__create_issue -> %q, want hashed", got)
	}

	plugin := Minimiser{Hasher: h, ClearToolNames: []string{"Bash", "Edit"}}
	if got := plugin.ToolName("Bash"); got != "Bash" {
		t.Errorf("custom list: Bash -> %q", got)
	}
	if got := plugin.ToolName("kenaz__bash"); !hashed(got) {
		t.Errorf("custom list: kenaz__bash -> %q, want hashed (the harness list does not apply)", got)
	}
	none := Minimiser{Hasher: h, ClearToolNames: []string{}}
	if got := none.ToolName("kenaz__bash"); !hashed(got) {
		t.Errorf("empty list: kenaz__bash -> %q, want mcp:<16 hex>", got)
	}
}

// The Kenaz plugin's exact clear list (Fleet #707 vocabulary): these ten
// names ship in clear, and everything else, including an mcp__ tool and a
// host-native name such as "Bash", ships as mcp:h(name).
var pluginClearToolNames = []string{
	"kenaz__read_file", "kenaz__write_file", "kenaz__edit_file", "kenaz__bash",
	"kenaz__grep", "kenaz__glob", "kenaz__web_fetch", "kenaz__web_search",
	"mcp", "other",
}

func TestMinimiser_PluginClearToolNames(t *testing.T) {
	h := NewHasherWithKey([]byte(testKey))
	m := Minimiser{Hasher: h, ClearToolNames: pluginClearToolNames}
	for _, n := range pluginClearToolNames {
		if got := m.ToolName(n); got != n {
			t.Errorf("%s -> %q, want clear", n, got)
		}
	}
	for _, n := range []string{"mcp__x__y", "Bash"} {
		hv, err := h.H(n)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := m.ToolName(n), "mcp:"+hv; got != want {
			t.Errorf("%s -> %q, want %q", n, got, want)
		}
	}
	for _, n := range []string{"kenaz__list_dir", "harness-self__harness_read_list_sessions", "MCP", "Other"} {
		if got := m.ToolName(n); !strings.HasPrefix(got, MCPToolPrefix) || got == n {
			t.Errorf("%s -> %q, want hashed (not on the plugin list)", n, got)
		}
	}
}
