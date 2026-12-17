package mcp

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/store"
)

func newStore(t *testing.T) *store.Store {
	st, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := htmlparse.FromPairs("XRotor 60A ESC", "Hobbywing", "https://www.hobbywing.com/en/products/x60",
		[][2]string{{"Continuous current", "60A"}, {"Input voltage", "6-14S"}, {"Protocol", "DShot600"}})
	c.Category = "esc"
	if _, err := st.Save(c); err != nil {
		t.Fatal(err)
	}
	return st
}

func roundTrip(t *testing.T, st *store.Store, lines ...string) []map[string]any {
	var out bytes.Buffer
	if err := New(st).Serve(strings.NewReader(strings.Join(lines, "\n")), &out); err != nil {
		t.Fatal(err)
	}
	var resps []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad json %q: %v", l, err)
		}
		resps = append(resps, m)
	}
	return resps
}

func toolText(t *testing.T, r map[string]any) (string, bool) {
	res := r["result"].(map[string]any)
	content := res["content"].([]any)
	return content[0].(map[string]any)["text"].(string), res["isError"].(bool)
}

func TestHandshakeAndTools(t *testing.T) {
	st := newStore(t)
	defer st.Close()
	resps := roundTrip(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_components","arguments":{"query":"xrotor"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_component","arguments":{"slug":"no-such-part"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"bogus"}`,
	)
	if len(resps) != 5 { // the notification gets no reply
		t.Fatalf("got %d responses, want 5", len(resps))
	}
	if v := resps[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Errorf("protocolVersion = %v", v)
	}
	if n := len(resps[1]["result"].(map[string]any)["tools"].([]any)); n != 6 {
		t.Errorf("tools = %d, want 6", n)
	}
	text, isErr := toolText(t, resps[2])
	if isErr || !strings.Contains(text, "hobbywing-xrotor-60a-esc") || !strings.Contains(text, `"total": 1`) {
		t.Errorf("search result wrong: %s", text)
	}
	text, isErr = toolText(t, resps[3])
	if !isErr || !strings.Contains(text, "do not invent") {
		t.Errorf("unknown part must be an explicit tool error: %s", text)
	}
	if resps[4]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Errorf("unknown method must be -32601")
	}
}
