package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// OpenCode keeps chats in a SQLite database, so baton asks OpenCode itself: `session list --format
// json` (id, title, updated, directory) and `session export <id>` (messages: user {text}, assistant
// {content: [{type: text, text}]}). Both run with --standalone, so they read the account's own data
// folder instead of joining the shared background server. Checked with opencode v2.4.4.

// openCodeRun runs `opencode <args>` in folder dir ("" = here) with XDG_DATA_HOME=dataHome (tests
// replace it). OpenCode lists only the sessions of the folder it runs in.
var openCodeRun = runOpenCode

func runOpenCode(dataHome, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := openCodeCmd(ctx, dataHome, dir, args...)
	if err != nil {
		return nil, err
	}
	out, err := c.Output()
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

// openCodeCmd builds the hidden `opencode <args>` command (keeping Command's cmd.exe line).
func openCodeCmd(ctx context.Context, dataHome, dir string, args ...string) (*exec.Cmd, error) {
	cmd, err := Command("opencode", args)
	if err != nil {
		return nil, err
	}
	c := exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	c.SysProcAttr = cmd.SysProcAttr
	c.Env, c.Dir = append(os.Environ(), "XDG_DATA_HOME="+dataHome), dir
	c.WaitDelay = time.Second
	hide(c)
	return c, nil
}

type openCodeSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Updated   int64  `json:"updated"`
	Directory string `json:"directory"`
}

func formatOpenCodeErr(action string, err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if msg := displayMarkdown(singleLine(string(ee.Stderr))); msg != "" {
			return fmt.Errorf("could not %s: %w (%s)", action, err, msg)
		}
	}
	return fmt.Errorf("could not %s: %w", action, err)
}

func openCodeSessionsErr(home, dir string, limit int) ([]openCodeSession, error) {
	args := []string{"session", "list", "--format", "json"}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	args = append(args, "--standalone")
	out, err := openCodeRun(filepath.Dir(home), dir, args...)
	if err != nil {
		return nil, formatOpenCodeErr("list opencode sessions", err)
	}
	out = bytes.TrimPrefix(out, []byte("\xEF\xBB\xBF"))
	var list []openCodeSession
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("invalid opencode session list: %w", err)
	}
	if list == nil {
		return nil, errors.New("invalid opencode session list: expected JSON array")
	}
	for i, ses := range list {
		if strings.TrimSpace(ses.ID) == "" {
			return nil, fmt.Errorf("invalid opencode session list: entry %d missing id", i)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Updated > list[j].Updated })
	return list, nil
}

func openCodeSessions(home, dir string, limit int) []openCodeSession {
	list, err := openCodeSessionsErr(home, dir, limit)
	if err != nil {
		return nil
	}
	return list
}

// OpenCodeChat: the newest OpenCode chat of folder, with its requests and last reply.
func OpenCodeChat(home, folder string) (ChatSummary, bool) {
	for _, ses := range openCodeSessions(home, folder, 50) {
		if !samePath(ses.Directory, folder) {
			continue
		}
		var exp struct {
			Messages []map[string]any `json:"messages"`
		}
		if out, err := openCodeRun(filepath.Dir(home), folder, "session", "export", ses.ID, "--standalone"); err == nil {
			json.Unmarshal(out, &exp)
		}
		var asks []string
		reply := ""
		for _, msg := range exp.Messages {
			switch s(msg["type"]) {
			case "user":
				if t := strings.TrimSpace(s(msg["text"])); isAsk(t) {
					asks = append(asks, t)
				}
			case "assistant":
				if t := strings.TrimSpace(textParts(msg["content"], "text")); t != "" {
					reply = t
				}
			}
		}
		sum := summary(ses.ID, ses.Title, asks, reply)
		sum.Folder, sum.MTime = folder, ses.Updated
		return sum, true
	}
	return ChatSummary{}, false
}

// OpenCodeChats: up to limit OpenCode chats of the current folder (all if limit <= 0; OpenCode
// lists one folder at a time), newest first; titles only, since reading every chat's messages would
// start OpenCode per chat.
func OpenCodeChats(home string, limit int) []ChatSummary {
	return openCodeSummaries(openCodeSessions(home, "", limit))
}

// ListOpenCodeChats lists OpenCode sessions in the current folder (all if limit <= 0) and returns
// an error if listing fails, times out, returns invalid JSON, or may be incomplete.
func ListOpenCodeChats(home string, limit int) ([]ChatSummary, error) {
	list, err := openCodeSessionsErr(home, "", limit)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(list) >= limit {
		return nil, fmt.Errorf("opencode session list reached limit %d and may be incomplete", limit)
	}
	return openCodeSummaries(list), nil
}

func openCodeSummaries(list []openCodeSession) []ChatSummary {
	var out []ChatSummary
	for _, ses := range list {
		out = append(out, ChatSummary{ID: ses.ID, Title: ses.Title, Folder: ses.Directory, MTime: ses.Updated})
	}
	return out
}

// FindOpenCodeByID finds OpenCode sessions in the current folder matching id exactly,
// using only `session list` so no conversations are exported during lookup.
func FindOpenCodeByID(home, id string, limit int) []ChatSummary {
	if id == "" {
		return nil
	}
	var out []ChatSummary
	for _, ses := range openCodeSessions(home, "", limit) {
		if ses.ID == id {
			out = append(out, ChatSummary{ID: ses.ID, Title: ses.Title, Folder: ses.Directory, MTime: ses.Updated})
		}
	}
	return out
}
