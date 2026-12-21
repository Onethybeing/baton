package jsonobj

import "testing"

func TestParseRejectsTrailingText(t *testing.T) {
	for _, s := range []string{`{"a": 1}}`, `{"a": 1} x`, `{"a": 1}{"b": 2}`} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("%q: text after the object would be lost on rewrite", s)
		}
	}
	if _, err := Parse([]byte("{\"a\": 1}\n\n")); err != nil {
		t.Errorf("trailing whitespace is fine: %v", err)
	}
}
