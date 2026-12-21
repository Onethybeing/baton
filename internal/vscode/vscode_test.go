package vscode

import (
	"encoding/json"
	"strings"
	"testing"
)

const existing = `{
    "editor.fontSize": 14,
    "claudeCode.environmentVariables": [
        {"name": "HTTPS_PROXY", "value": "http://proxy:8080"}
    ]
}`

func TestSetKeepsEverythingElse(t *testing.T) {
	out, changed, err := Set([]byte(existing), `C:\Users\me\.claude-work`)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	s := string(out)
	if !strings.Contains(s, "\n    \"editor.fontSize\"") {
		t.Errorf("the file's 4-space indentation must be kept:\n%s", s)
	}
	if dir, _ := Current(out); dir != `C:\Users\me\.claude-work` {
		t.Errorf("current = %q", dir)
	}
	var v map[string]any
	if json.Unmarshal(out, &v) != nil || v["editor.fontSize"] != float64(14) || !strings.Contains(s, "HTTPS_PROXY") {
		t.Errorf("other settings lost:\n%s", s)
	}
	again, changed, _ := Set(out, `C:\Users\me\.claude-work`)
	if changed || string(again) != s {
		t.Error("setting the same account again must not touch the file")
	}
	off, changed, _ := Set(out, "")
	if !changed || strings.Contains(string(off), "CLAUDE_CONFIG_DIR") || !strings.Contains(string(off), "HTTPS_PROXY") {
		t.Errorf("off must remove only our variable:\n%s", off)
	}
}

func TestSetOnEmptyOrMissingFile(t *testing.T) {
	for _, raw := range []string{"", "  ", "{}"} {
		out, changed, err := Set([]byte(raw), "/home/me/.claude-work")
		if err != nil || !changed {
			t.Fatalf("%q: changed=%v err=%v", raw, changed, err)
		}
		if dir, _ := Current(out); dir != "/home/me/.claude-work" {
			t.Fatalf("%q: %s", raw, out)
		}
	}
}

func TestSetRefusesFilesItCannotRead(t *testing.T) {
	for _, raw := range []string{"{ // comment\n \"a\": 1 }", `{"a": 1,}`, `[1]`} {
		if _, _, err := Set([]byte(raw), "/x"); err == nil {
			t.Errorf("%q must not be rewritten (comments or trailing commas would be lost)", raw)
		}
	}
}

func TestSnippet(t *testing.T) {
	s := Snippet(`C:\a b\.claude-work`)
	var v map[string][]map[string]string
	if json.Unmarshal([]byte("{"+s+"}"), &v) != nil || v["claudeCode.environmentVariables"][0]["value"] != `C:\a b\.claude-work` {
		t.Fatalf("snippet is not valid JSON to paste: %s", s)
	}
}

func TestSetSameValueInPlace(t *testing.T) {
	raw := []byte(`{"claudeCode.environmentVariables": [{"name": "CLAUDE_CONFIG_DIR", "value": "/w"}, {"name": "A", "value": "1"}]}`)
	if _, changed, _ := Set(raw, "/w"); changed {
		t.Fatal("same account, different position: nothing to change")
	}
	out, _, _ := Set(raw, "/v")
	if strings.Index(string(out), "CLAUDE_CONFIG_DIR") > strings.Index(string(out), `"A"`) {
		t.Fatalf("the variable keeps its place:\n%s", out)
	}
}

func TestOtherEntriesKeptByteForByte(t *testing.T) {
	raw := []byte(`{"claudeCode.environmentVariables": [{"name": "A", "value": 42, "note": "x"}]}`)
	out, _, err := Set(raw, "/w")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"value": 42`) || !strings.Contains(string(out), `"note": "x"`) {
		t.Fatalf("an unrelated entry was changed:\n%s", out)
	}
}

func TestManualStepKeepsOtherVariables(t *testing.T) {
	if s := ManualStep("/w"); !strings.Contains(s, "only") || !strings.Contains(s, `"CLAUDE_CONFIG_DIR"`) {
		t.Fatalf("%s", s)
	}
	if s := ManualStep(""); !strings.Contains(s, "Remove only") {
		t.Fatalf("off: %s", s)
	}
}
