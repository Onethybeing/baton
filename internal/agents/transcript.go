package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Transcript is one conversation's exportable content: metadata and ordered turns.
type Transcript struct {
	Agent   string
	Account string
	ID      string
	Title   string
	Folder  string
	Turns   []Turn
}

// Turn is one user or assistant turn in a Transcript.
type Turn struct {
	Role   string  // "user" or "assistant"
	Blocks []Block // ordered text and collapsed tool-call blocks
}

// Block is either a text block or a collapsed single-line list of tool names (no args or output).
type Block struct {
	Text  string
	Tools []string
}

// ChatRef identifies one chat on disk (or in OpenCode) so its full transcript can be read directly
// without scanning or loading other conversations.
type ChatRef struct {
	Agent   string
	Account string
	ID      string
	Title   string
	Folder  string
	Path    string
	Home    string
	MTime   int64
}

func isSafeID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func singleLine(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func normalizeText(v string) string {
	v = strings.ReplaceAll(v, "\r\n", "\n")
	v = strings.ReplaceAll(v, "\r", "\n")
	return strings.TrimSpace(v)
}

func cleanToolName(name string) string {
	name = singleLine(name)
	if name == "" {
		return "tool"
	}
	return name
}

// inlineCode wraps s in a CommonMark-compliant inline code span.
func inlineCode(s string) string {
	maxRun, cur := 0, 0
	for _, r := range s {
		if r == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	ticks := strings.Repeat("`", maxRun+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") ||
		(strings.HasPrefix(s, " ") && strings.HasSuffix(s, " ") && strings.TrimSpace(s) != "") {
		return ticks + " " + s + " " + ticks
	}
	return ticks + s + ticks
}

func formatToolLine(tools []string) string {
	type run struct {
		name  string
		count int
	}
	var runs []run
	for _, name := range tools {
		name = cleanToolName(name)
		if n := len(runs); n > 0 && runs[n-1].name == name {
			runs[n-1].count++
		} else {
			runs = append(runs, run{name: name, count: 1})
		}
	}
	parts := make([]string, len(runs))
	for i, r := range runs {
		code := inlineCode(r.name)
		if r.count > 1 {
			parts[i] = fmt.Sprintf("%s (x%d)", code, r.count)
		} else {
			parts[i] = code
		}
	}
	label := "Tools"
	if len(tools) == 1 {
		label = "Tool"
	}
	return "> " + label + ": " + strings.Join(parts, ", ")
}

// Keep printable text and Markdown whitespace, but show terminal controls literally.
func displayMarkdown(text string) string {
	var out strings.Builder
	start := 0
	for i, r := range text {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			continue
		}
		out.WriteString(text[start:i])
		q := strconv.QuoteRune(r)
		out.WriteString(q[1 : len(q)-1])
		start = i + len(string(r))
	}
	if start == 0 {
		return text
	}
	out.WriteString(text[start:])
	return out.String()
}

// Markdown formats t as readable, deterministic Markdown: user and assistant turns, with tool
// calls collapsed to one line (tool names only; no arguments, outputs or reasoning).
func (t Transcript) Markdown() string {
	var b strings.Builder
	title := singleLine(t.Title)
	if title == "" {
		title = "(untitled)"
	}
	b.WriteString("# ")
	b.WriteString(title)
	b.WriteString("\n\n")

	tool := singleLine(t.Agent)
	if tool == "" {
		tool = "unknown"
	}
	if acc := singleLine(t.Account); acc != "" {
		tool += " (" + acc + ")"
	}
	b.WriteString("- Tool: ")
	b.WriteString(tool)
	b.WriteString("\n")
	if id := singleLine(t.ID); id != "" {
		b.WriteString("- Session: ")
		b.WriteString(id)
		b.WriteString("\n")
	}
	if len(t.Turns) == 0 {
		b.WriteString("\n_No messages._\n")
		return displayMarkdown(b.String())
	}

	for _, turn := range t.Turns {
		if len(turn.Blocks) == 0 {
			continue
		}
		heading := "Assistant"
		if turn.Role == "user" {
			heading = "User"
		}
		b.WriteString("\n## ")
		b.WriteString(heading)
		b.WriteString("\n")
		for _, blk := range turn.Blocks {
			if len(blk.Tools) > 0 {
				b.WriteString("\n")
				b.WriteString(formatToolLine(blk.Tools))
				b.WriteString("\n")
			} else if txt := normalizeText(blk.Text); txt != "" {
				b.WriteString("\n")
				b.WriteString(txt)
				b.WriteString("\n")
			}
		}
	}
	return displayMarkdown(b.String())
}

type transcriptBuilder struct {
	turns []Turn
}

// Search excludes markup-like prompts from summaries. Full transcripts must
// preserve them, stripping only recognized leading context or command records.
func userTurnText(text string) string {
	text = normalizeText(text)
	for strings.HasPrefix(text, "<") {
		tag, _, ok := strings.Cut(text[1:], ">")
		if !ok {
			break
		}
		switch tag {
		case "system-reminder", "environment_context", "command-name", "command-message",
			"command-args", "local-command-caveat", "local-command-stdout", "local-command-stderr":
			_, tail, closed := strings.Cut(text, "</"+tag+">")
			if !closed {
				return ""
			}
			text = strings.TrimSpace(tail)
		default:
			return text
		}
	}
	return text
}

func (tb *transcriptBuilder) addUser(text string) {
	text = userTurnText(text)
	if text == "" {
		return
	}
	tb.turns = append(tb.turns, Turn{Role: "user", Blocks: []Block{{Text: text}}})
}

func (tb *transcriptBuilder) ensureAssistant() *Turn {
	if n := len(tb.turns); n > 0 && tb.turns[n-1].Role == "assistant" {
		return &tb.turns[n-1]
	}
	tb.turns = append(tb.turns, Turn{Role: "assistant"})
	return &tb.turns[len(tb.turns)-1]
}

func (tb *transcriptBuilder) addAssistantText(text string) {
	text = normalizeText(text)
	if text == "" {
		return
	}
	turn := tb.ensureAssistant()
	turn.Blocks = append(turn.Blocks, Block{Text: text})
}

func (tb *transcriptBuilder) addTool(name string) {
	name = cleanToolName(name)
	turn := tb.ensureAssistant()
	if n := len(turn.Blocks); n > 0 && len(turn.Blocks[n-1].Tools) > 0 {
		turn.Blocks[n-1].Tools = append(turn.Blocks[n-1].Tools, name)
		return
	}
	turn.Blocks = append(turn.Blocks, Block{Tools: []string{name}})
}

// FindClaudeByID locates Claude chat files named <id>.jsonl without reading other chats.
func FindClaudeByID(p paths.Paths, id string) []ChatSummary {
	if !isSafeID(id) {
		return nil
	}
	want := id + ".jsonl"
	projects := filepath.Join(p.ClaudeMain, "projects")
	dirs, _ := os.ReadDir(projects)
	var out []ChatSummary
	for _, d := range dirs {
		dir := filepath.Join(projects, d.Name())
		if st, err := os.Stat(dir); err != nil || !st.IsDir() { // Stat follows linked project folders
			continue
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() || e.Name() != want {
				continue
			}
			full := filepath.Join(dir, e.Name())
			var mt int64
			if info, err := e.Info(); err == nil {
				mt = info.ModTime().UnixMilli()
			}
			out = append(out, ChatSummary{ID: id, MTime: mt, Path: full})
		}
	}
	return out
}

// FindCodexByID locates Codex rollout files whose session_meta id matches id by reading up to
// the session_meta record. A rollout filename need not include the session ID.
func FindCodexByID(home, id string) []ChatSummary {
	if id == "" {
		return nil
	}
	var out []ChatSummary
	var titles map[string]string
	var dec *zstd.Decoder
	br := bufio.NewReader(nil)
	defer func() {
		if dec != nil {
			dec.Close()
		}
	}()
	for _, f := range codexFiles(home) {
		if strings.HasSuffix(f, ".zst") && dec == nil {
			var err error
			dec, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
			if err != nil {
				continue
			}
		}
		metaID, cwd, ok := codexSessionMeta(f, dec, br)
		if !ok || metaID != id {
			continue
		}
		if titles == nil {
			titles = codexTitles(home)
		}
		var mt int64
		if st, err := os.Stat(f); err == nil {
			mt = st.ModTime().UnixMilli()
		}
		out = append(out, ChatSummary{ID: id, Title: titles[id], Folder: cwd, MTime: mt, Path: f})
	}
	return out
}

func codexSessionMeta(f string, dec *zstd.Decoder, br *bufio.Reader) (id, cwd string, ok bool) {
	fh, err := os.Open(f)
	if err != nil {
		return "", "", false
	}
	defer fh.Close()
	var src io.Reader = fh
	if strings.HasSuffix(f, ".zst") {
		if err := dec.Reset(fh); err != nil {
			return "", "", false
		}
		src = dec
	}
	br.Reset(src)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && bytes.Contains(trimmed, []byte(`"session_meta"`)) {
			var rec struct {
				Type    string `json:"type"`
				Payload struct {
					ID        string `json:"id"`
					SessionID string `json:"session_id"`
					CWD       string `json:"cwd"`
				} `json:"payload"`
			}
			if json.Unmarshal(trimmed, &rec) == nil && rec.Type == "session_meta" {
				if rec.Payload.CWD != "" {
					cwd = rec.Payload.CWD
				}
				if x := firstNonEmpty(rec.Payload.ID, rec.Payload.SessionID); x != "" {
					return x, cwd, true
				}
			}
		}
		if err != nil {
			return "", "", false
		}
	}
}

// FindCopilotByID locates a Copilot chat under <home>/session-state/<id>/events.jsonl without
// reading any other Copilot session.
func FindCopilotByID(home, id string) []ChatSummary {
	if !isSafeID(id) {
		return nil
	}
	root := filepath.Join(home, "session-state")
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Name() != id { // exact name, even on case-insensitive disks; linked folders count too
			continue
		}
		f := filepath.Join(root, e.Name(), "events.jsonl")
		st, err := os.Stat(f)
		if err != nil || st.IsDir() {
			continue
		}
		return []ChatSummary{{ID: id, Title: copilotTitle(f), MTime: st.ModTime().UnixMilli(), Path: f}}
	}
	return nil
}

// FindGeminiByID locates Gemini chat files whose sessionId matches id by inspecting only session
// headers, without replaying messages of unrelated conversations.
func FindGeminiByID(home, id string) []ChatSummary {
	if id == "" {
		return nil
	}
	var folders map[string]string
	var out []ChatSummary
	for _, f := range geminiAllChatFiles(home) {
		sid, title, ok := geminiFileHeader(f, id)
		if !ok || sid != id {
			continue
		}
		if folders == nil {
			folders = geminiFolders(home)
		}
		var mt int64
		if st, err := os.Stat(f); err == nil {
			mt = st.ModTime().UnixMilli()
		}
		out = append(out, ChatSummary{
			ID:     id,
			Title:  title,
			Folder: folders[filepath.Base(filepath.Dir(filepath.Dir(f)))],
			MTime:  mt,
			Path:   f,
		})
	}
	return out
}

// geminiFileHeader reads only the session metadata of f (first non-empty line for .jsonl; top-level
// sessionId/summary for .json) so non-matching conversations are not parsed.
func geminiFileHeader(f, wantID string) (id, title string, ok bool) {
	if strings.HasSuffix(f, ".json") {
		data, err := fsx.ReadFile(f)
		if err != nil || !bytes.Contains(data, []byte(wantID)) {
			return "", "", false
		}
		var hdr struct {
			SessionID string `json:"sessionId"`
			Summary   string `json:"summary"`
		}
		if json.Unmarshal(data, &hdr) != nil || hdr.SessionID == "" {
			return "", "", false
		}
		return hdr.SessionID, hdr.Summary, true
	}
	fh, err := os.Open(f)
	if err != nil {
		return "", "", false
	}
	defer fh.Close()
	r := bufio.NewReader(fh)
	for {
		line, err := r.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var hdr struct {
				SessionID string `json:"sessionId"`
				Summary   string `json:"summary"`
			}
			if json.Unmarshal(trimmed, &hdr) == nil && hdr.SessionID != "" {
				return hdr.SessionID, hdr.Summary, true
			}
			return "", "", false
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", "", false
			}
			return "", "", false
		}
	}
}

// ChatMeta fills lightweight title/folder metadata for a single matched ChatRef (used only when
// formatting an ambiguous-ID error list).
func ChatMeta(ref ChatRef) (title, folder string) {
	title, folder = ref.Title, ref.Folder
	if ref.Path == "" {
		return title, folder
	}
	switch ref.Agent {
	case "claude":
		if tr, err := readClaudeTranscript(ref); err == nil {
			return firstNonEmpty(tr.Title, title), firstNonEmpty(tr.Folder, folder)
		}
	case "copilot":
		if c, ok := parseCopilot(ref.Path); ok {
			return firstNonEmpty(c.Title, title), firstNonEmpty(c.Folder, folder)
		}
	case "gemini":
		if c, ok := parseGemini(ref.Path); ok {
			return firstNonEmpty(c.Title, title), firstNonEmpty(c.Folder, folder)
		}
	}
	return title, folder
}

// ReadTranscript reads the full exportable transcript for one specific chat without scanning or
// loading other conversations. Tool arguments, tool outputs and model reasoning are omitted.
func ReadTranscript(ref ChatRef) (Transcript, error) {
	var tr Transcript
	var err error
	switch ref.Agent {
	case "claude":
		tr, err = readClaudeTranscript(ref)
	case "codex":
		tr, err = readCodexTranscript(ref)
	case "copilot":
		tr, err = readCopilotTranscript(ref)
	case "gemini":
		tr, err = readGeminiTranscript(ref)
	case "opencode":
		tr, err = readOpenCodeTranscript(ref)
	default:
		return Transcript{}, fmt.Errorf("unsupported agent %q", ref.Agent)
	}
	if err != nil {
		return Transcript{}, err
	}
	if ref.ID != "" && tr.ID != "" && ref.ID != tr.ID {
		return Transcript{}, fmt.Errorf("%s session changed since selection, refusing to export %q", ref.Agent, ref.ID)
	}
	tr.Agent = ref.Agent
	tr.Account = ref.Account
	if tr.ID == "" {
		tr.ID = ref.ID
	}
	if tr.Title == "" {
		tr.Title = ref.Title
	}
	if tr.Folder == "" {
		tr.Folder = ref.Folder
	}
	return tr, nil
}

func askParts(v any, typ string) string {
	arr, _ := v.([]any)
	var out []string
	for _, p := range arr {
		pm := m(p)
		if pm == nil || s(pm["type"]) != typ {
			continue
		}
		if t := userTurnText(s(pm["text"])); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n\n")
}

func geminiAskParts(v any) string {
	if str, ok := v.(string); ok {
		return userTurnText(str)
	}
	arr, _ := v.([]any)
	var out []string
	for _, p := range arr {
		pm := m(p)
		if pm == nil {
			continue
		}
		if thought, _ := pm["thought"].(bool); thought {
			continue
		}
		if typ := s(pm["type"]); typ != "" && typ != "text" {
			continue
		}
		if t := userTurnText(s(pm["text"])); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n\n")
}

func readClaudeTranscript(ref ChatRef) (Transcript, error) {
	if ref.Path == "" {
		return Transcript{}, errors.New("missing claude chat path")
	}
	data, err := fsx.ReadFile(ref.Path)
	if err != nil {
		return Transcript{}, err
	}
	var tb transcriptBuilder
	var customTitle, aiTitle, lastPrompt, cwd string
	parsed := 0
	jsonLines(data, func(o map[string]any) {
		parsed++
		if c := s(o["cwd"]); c != "" && cwd == "" {
			cwd = c
		}
		typ := s(o["type"])
		switch typ {
		case "custom-title":
			if t := s(o["customTitle"]); t != "" {
				customTitle = t
			}
			return
		case "ai-title":
			if t := s(o["aiTitle"]); t != "" {
				aiTitle = t
			}
			return
		case "last-prompt":
			if t := s(o["lastPrompt"]); t != "" {
				lastPrompt = t
			}
			return
		}
		if meta, _ := o["isMeta"].(bool); meta {
			return
		}
		if side, _ := o["isSidechain"].(bool); side {
			return
		}
		msg := m(o["message"])
		if msg == nil {
			return
		}
		switch typ {
		case "user":
			var text string
			if str, ok := msg["content"].(string); ok {
				text = str
			} else {
				text = askParts(msg["content"], "text")
			}
			tb.addUser(text)
		case "assistant":
			if str, ok := msg["content"].(string); ok {
				tb.addAssistantText(str)
				return
			}
			arr, _ := msg["content"].([]any)
			for _, p := range arr {
				pm := m(p)
				if pm == nil {
					continue
				}
				switch s(pm["type"]) {
				case "text":
					tb.addAssistantText(s(pm["text"]))
				case "tool_use", "server_tool_use":
					tb.addTool(s(pm["name"]))
				}
			}
		}
	})
	if len(bytes.TrimSpace(data)) > 0 && parsed == 0 {
		return Transcript{}, fmt.Errorf("invalid claude transcript %s", ref.Path)
	}
	if !isAsk(lastPrompt) {
		lastPrompt = ""
	}
	title := singleLine(firstNonEmpty(customTitle, aiTitle, lastPrompt))
	id := ref.ID
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(ref.Path), ".jsonl")
	}
	return Transcript{ID: id, Title: title, Folder: cwd, Turns: tb.turns}, nil
}

func codexUserItemText(pl map[string]any) (string, bool) {
	if s(pl["type"]) != "item_completed" || s(m(pl["item"])["type"]) != "UserMessage" {
		return "", false
	}
	t := askParts(m(pl["item"])["content"], "text")
	return t, t != ""
}

func codexUserEventText(pl map[string]any) (string, bool) {
	if s(pl["type"]) != "user_message" {
		return "", false
	}
	t, ok := pl["message"].(string)
	if !ok {
		return "", false
	}
	t = userTurnText(t)
	return t, t != ""
}

func codexRespUserText(pl map[string]any) (string, bool) {
	if s(pl["type"]) != "message" || s(pl["role"]) != "user" {
		return "", false
	}
	t := askParts(pl["content"], "input_text")
	if t == "" {
		t = askParts(pl["content"], "text")
	}
	return t, t != ""
}

func codexRespAssistantText(pl map[string]any) (string, bool) {
	if s(pl["type"]) != "message" || s(pl["role"]) != "assistant" {
		return "", false
	}
	t := normalizeText(textParts(pl["content"], "output_text"))
	if t == "" {
		t = normalizeText(textParts(pl["content"], "text"))
	}
	return t, t != ""
}

func readCodexTranscript(ref ChatRef) (Transcript, error) {
	if ref.Path == "" {
		return Transcript{}, errors.New("missing codex chat path")
	}
	data, err := readLog(ref.Path)
	if err != nil {
		return Transcript{}, err
	}
	var objs []map[string]any
	var id, cwd string
	var hasItemUser, hasEventUser, hasRespAsst bool
	jsonLines(data, func(o map[string]any) {
		objs = append(objs, o)
		pl := m(o["payload"])
		switch s(o["type"]) {
		case "session_meta":
			if c := s(pl["cwd"]); c != "" {
				cwd = c
			}
			if x := firstNonEmpty(s(pl["id"]), s(pl["session_id"])); x != "" {
				id = x
			}
		case "event_msg":
			if _, ok := codexUserItemText(pl); ok {
				hasItemUser = true
			}
			if _, ok := codexUserEventText(pl); ok {
				hasEventUser = true
			}
		case "response_item":
			if _, ok := codexRespAssistantText(pl); ok {
				hasRespAsst = true
			}
		}
	})
	if len(bytes.TrimSpace(data)) > 0 && len(objs) == 0 {
		return Transcript{}, fmt.Errorf("invalid codex transcript %s", ref.Path)
	}
	var tb transcriptBuilder
	for _, o := range objs {
		pl := m(o["payload"])
		switch s(o["type"]) {
		case "event_msg":
			switch {
			case hasItemUser:
				if t, ok := codexUserItemText(pl); ok {
					tb.addUser(t)
				}
			case hasEventUser:
				if t, ok := codexUserEventText(pl); ok {
					tb.addUser(t)
				}
			}
			if !hasRespAsst && s(pl["type"]) == "agent_message" {
				tb.addAssistantText(s(pl["message"]))
			}
		case "response_item":
			switch s(pl["type"]) {
			case "message":
				if !hasItemUser && !hasEventUser {
					if t, ok := codexRespUserText(pl); ok {
						tb.addUser(t)
					}
				}
				if hasRespAsst {
					if t, ok := codexRespAssistantText(pl); ok {
						tb.addAssistantText(t)
					}
				}
			case "function_call", "custom_tool_call":
				tb.addTool(s(pl["name"]))
			case "local_shell_call":
				tb.addTool(firstNonEmpty(s(pl["name"]), "shell"))
			case "web_search_call":
				tb.addTool("web_search")
			case "mcp_call":
				tb.addTool(firstNonEmpty(s(pl["name"]), "mcp"))
			}
		}
	}
	if id == "" {
		id = ref.ID
	}
	title := ref.Title
	if title == "" && ref.Home != "" && id != "" {
		title = codexTitles(ref.Home)[id]
	}
	return Transcript{ID: id, Title: title, Folder: cwd, Turns: tb.turns}, nil
}

func readCopilotTranscript(ref ChatRef) (Transcript, error) {
	if ref.Path == "" {
		return Transcript{}, errors.New("missing copilot chat path")
	}
	data, err := fsx.ReadFile(ref.Path)
	if err != nil {
		return Transcript{}, err
	}
	var tb transcriptBuilder
	var cwd string
	seenTools := map[string]bool{}
	parsed := 0
	jsonLines(data, func(o map[string]any) {
		parsed++
		d := m(o["data"])
		switch s(o["type"]) {
		case "session.start", "session.resume":
			if c := s(m(d["context"])["cwd"]); c != "" {
				cwd = c
			}
		case "user.message":
			if t, ok := d["content"].(string); ok {
				tb.addUser(t)
			}
		case "assistant.message":
			if t, ok := d["content"].(string); ok {
				tb.addAssistantText(t)
			}
			if reqs, ok := d["toolRequests"].([]any); ok {
				for _, r := range reqs {
					rm := m(r)
					if rm == nil {
						continue
					}
					if cid := s(rm["toolCallId"]); cid != "" {
						seenTools[cid] = true
					}
					tb.addTool(firstNonEmpty(s(rm["name"]), s(rm["toolName"])))
				}
			}
		case "tool.execution_start":
			cid := s(d["toolCallId"])
			if cid != "" && seenTools[cid] {
				return
			}
			if cid != "" {
				seenTools[cid] = true
			}
			tb.addTool(firstNonEmpty(s(d["toolName"]), s(d["name"])))
		}
	})
	if len(bytes.TrimSpace(data)) > 0 && parsed == 0 {
		return Transcript{}, fmt.Errorf("invalid copilot transcript %s", ref.Path)
	}
	id := ref.ID
	if id == "" {
		id = filepath.Base(filepath.Dir(ref.Path))
	}
	title := firstNonEmpty(copilotTitle(ref.Path), ref.Title)
	return Transcript{ID: id, Title: title, Folder: cwd, Turns: tb.turns}, nil
}

func readGeminiTranscript(ref ChatRef) (Transcript, error) {
	if ref.Path == "" {
		return Transcript{}, errors.New("missing gemini chat path")
	}
	id, title, g, ok := replayGemini(ref.Path)
	if !ok {
		return Transcript{}, fmt.Errorf("could not read gemini transcript %s", ref.Path)
	}
	var tb transcriptBuilder
	for _, mid := range g.order {
		o := g.msgs[mid]
		switch s(o["type"]) {
		case "user":
			tb.addUser(geminiAskParts(o["content"]))
		case "gemini":
			toolCalls, _ := o["toolCalls"].([]any)
			if str, ok := o["content"].(string); ok {
				tb.addAssistantText(str)
			} else if arr, ok := o["content"].([]any); ok {
				for _, p := range arr {
					pm := m(p)
					if pm == nil {
						continue
					}
					if thought, _ := pm["thought"].(bool); thought {
						continue
					}
					if fc := m(pm["functionCall"]); fc != nil && len(toolCalls) == 0 {
						tb.addTool(s(fc["name"]))
						continue
					}
					if typ := s(pm["type"]); typ == "" || typ == "text" {
						tb.addAssistantText(s(pm["text"]))
					}
				}
			}
			for _, tc := range toolCalls {
				tcm := m(tc)
				if tcm == nil {
					continue
				}
				tb.addTool(firstNonEmpty(s(tcm["name"]), s(tcm["displayName"])))
			}
		}
	}
	folder := ref.Folder
	if folder == "" && ref.Home != "" {
		folder = geminiFolders(ref.Home)[filepath.Base(filepath.Dir(filepath.Dir(ref.Path)))]
	}
	return Transcript{ID: id, Title: title, Folder: folder, Turns: tb.turns}, nil
}

func readOpenCodeTranscript(ref ChatRef) (Transcript, error) {
	if ref.ID == "" {
		return Transcript{}, errors.New("missing opencode session id")
	}
	out, err := openCodeRun(filepath.Dir(ref.Home), ref.Folder, "session", "export", ref.ID, "--standalone")
	if err != nil {
		return Transcript{}, fmt.Errorf("could not export opencode session %s: %w", ref.ID, err)
	}
	var exp struct {
		Info struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Directory string `json:"directory"`
		} `json:"info"`
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(out, &exp); err != nil {
		return Transcript{}, fmt.Errorf("invalid opencode export for session %s: %w", ref.ID, err)
	}
	var tb transcriptBuilder
	for _, msg := range exp.Messages {
		role := firstNonEmpty(s(msg["type"]), s(m(msg["info"])["role"]), s(msg["role"]))
		switch role {
		case "user":
			text := s(msg["text"])
			if text == "" {
				if str, ok := msg["content"].(string); ok {
					text = str
				} else if msg["content"] != nil {
					text = askParts(msg["content"], "text")
				} else if msg["parts"] != nil {
					text = askParts(msg["parts"], "text")
				}
			}
			tb.addUser(text)
		case "assistant":
			partsVal := msg["content"]
			if partsVal == nil {
				partsVal = msg["parts"]
			}
			if str, ok := partsVal.(string); ok {
				tb.addAssistantText(str)
			} else if parts, ok := partsVal.([]any); ok {
				for _, p := range parts {
					pm := m(p)
					if pm == nil {
						continue
					}
					switch s(pm["type"]) {
					case "text":
						tb.addAssistantText(s(pm["text"]))
					case "tool_use", "tool", "tool-invocation", "tool_call":
						name := firstNonEmpty(s(pm["name"]), s(pm["tool"]), s(m(pm["toolInvocation"])["toolName"]))
						tb.addTool(name)
					}
				}
			} else if t := s(msg["text"]); strings.TrimSpace(t) != "" {
				tb.addAssistantText(t)
			}
		}
	}
	id := firstNonEmpty(exp.Info.ID, ref.ID)
	title := firstNonEmpty(exp.Info.Title, ref.Title)
	folder := firstNonEmpty(exp.Info.Directory, ref.Folder)
	return Transcript{ID: id, Title: title, Folder: folder, Turns: tb.turns}, nil
}
