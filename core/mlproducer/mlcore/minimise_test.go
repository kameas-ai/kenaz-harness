package mlcore

import (
	"strings"
	"testing"
)

// The clear-tool vocabulary is data: nil = the harness's list; a caller's
// own list replaces it; an empty list hashes every name.
func TestMinimiser_ClearToolNames(t *testing.T) {
	h := NewHasherWithKey([]byte("0123456789abcdef0123456789abcdef"))
	harness := Minimiser{Hasher: h}
	if got := harness.ToolName("kenaz__bash"); got != "kenaz__bash" {
		t.Errorf("harness default: kenaz__bash -> %q", got)
	}
	plugin := Minimiser{Hasher: h, ClearToolNames: []string{"Bash", "Edit"}}
	if got := plugin.ToolName("Bash"); got != "Bash" {
		t.Errorf("custom list: Bash -> %q", got)
	}
	if got := plugin.ToolName("kenaz__bash"); !strings.HasPrefix(got, MCPToolPrefix) {
		t.Errorf("custom list: kenaz__bash -> %q, want hashed (the harness list does not apply)", got)
	}
	none := Minimiser{Hasher: h, ClearToolNames: []string{}}
	if got := none.ToolName("kenaz__bash"); !strings.HasPrefix(got, MCPToolPrefix) || len(got) != len(MCPToolPrefix)+16 {
		t.Errorf("empty list: kenaz__bash -> %q, want mcp:<16 hex>", got)
	}
}
