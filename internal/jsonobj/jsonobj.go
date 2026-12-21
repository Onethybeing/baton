// Package jsonobj edits JSON objects as ordered key lists, so files written by other programs
// (Claude Code's .claude.json and settings.json) keep their key order and untouched values byte-for-byte.
package jsonobj

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// KV is one key of a JSON object; objects are kept as ordered lists so .claude.json keeps its key
// order and every value byte-for-byte (only "mcpServers" is changed).
type KV struct {
	K string
	V json.RawMessage
}

func Parse(raw []byte) ([]KV, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}
	var out []KV
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, KV{k, v})
	}
	if _, err := dec.Token(); err != nil { // closing brace
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF { // dec.More misses a stray "}", which a rewrite would drop
		return nil, errors.New("trailing data")
	}
	return out, nil
}

func Encode(o []KV) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.K)
		b.Write(k)
		b.WriteByte(':')
		var c bytes.Buffer
		if json.Compact(&c, e.V) == nil {
			b.Write(c.Bytes())
		} else {
			b.Write(e.V)
		}
	}
	b.WriteByte('}')
	return b.Bytes()
}

func Get(o []KV, k string) (json.RawMessage, bool) {
	for _, e := range o {
		if e.K == k {
			return e.V, true
		}
	}
	return nil, false
}

func Set(o []KV, k string, v json.RawMessage) []KV {
	for i, e := range o {
		if e.K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, KV{k, v})
}

func Del(o []KV, k string) []KV {
	out := o[:0:0]
	for _, e := range o {
		if e.K != k {
			out = append(out, e)
		}
	}
	return out
}

func Compact(v json.RawMessage) string {
	var c bytes.Buffer
	if json.Compact(&c, v) != nil {
		return string(v)
	}
	return c.String()
}
