package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/search"
)

const exportUsage = "usage: baton export <id or search text> [--md] [-o file]"

func parseExportArgs(args []string) (query, outPath string, ok bool) {
	var words []string
	hasOut := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			words = append(words, args[i+1:]...)
			break
		}
		switch {
		case arg == "--md":
			continue
		case arg == "-o":
			if hasOut || i+1 >= len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "-") {
				return "", "", false
			}
			outPath = args[i+1]
			hasOut = true
			i++
		case strings.HasPrefix(arg, "-o="):
			val := strings.TrimPrefix(arg, "-o=")
			if hasOut || val == "" {
				return "", "", false
			}
			outPath = val
			hasOut = true
		case strings.HasPrefix(arg, "-"):
			return "", "", false
		default:
			words = append(words, arg)
		}
	}
	query = strings.TrimSpace(strings.Join(words, " "))
	return query, outPath, query != ""
}

// writeNewFile writes data exclusively to a new file so existing files, directories and symlinks
// are never overwritten.
func writeNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%s already exists; not overwriting it", path)
		}
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		// This name could already refer to another file. Never remove an
		// entry by path after the exclusive handle has been closed.
		return fmt.Errorf("export incomplete, a partial file may remain at %q: %w", path, errors.Join(werr, cerr))
	}
	return nil
}

func printAmbiguous(errOut io.Writer, amb *search.AmbiguousError) {
	if amb.ExactID {
		fmt.Fprintf(errOut, "multiple chats have id %q:\n", amb.Query)
	} else {
		fmt.Fprintf(errOut, "multiple chats match %q; specify a chat id:\n", amb.Query)
	}
	const maxShown = 20
	shown := amb.Hits
	if len(shown) > maxShown {
		shown = shown[:maxShown]
	}
	tw := tabwriter.NewWriter(errOut, 0, 0, 2, ' ', 0)
	for _, h := range shown {
		who := h.Agent
		if h.Account != "" {
			who += "·" + h.Account
		}
		title := h.Title
		if title == "" {
			title = "(untitled)"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", tableCell(who), tableCell(h.ID), tableCell(short(title, 42)), tableCell(h.Folder))
	}
	tw.Flush()
	if len(amb.Hits) > maxShown {
		fmt.Fprintf(errOut, "  ... and %d more\n", len(amb.Hits)-maxShown)
	}
}

// baton export <id or search text> [--md] [-o file]: write one chat as readable Markdown.
func cmdExport(args []string, out, errOut io.Writer) int {
	query, outPath, ok := parseExportArgs(args)
	if !ok {
		fmt.Fprintln(errOut, exportUsage)
		return 2
	}
	if outPath != "" {
		if _, err := os.Lstat(outPath); err == nil {
			fmt.Fprintf(errOut, "%s already exists; not overwriting it\n", outPath)
			return 1
		}
	}
	p := paths.FromEnv()
	hit, err := search.Resolve(p, query)
	if err != nil {
		var amb *search.AmbiguousError
		switch {
		case errors.Is(err, search.ErrNotFound):
			fmt.Fprintf(errOut, "no chats match %q\n", query)
		case errors.As(err, &amb):
			printAmbiguous(errOut, amb)
		default:
			fmt.Fprintln(errOut, err)
		}
		return 1
	}
	tr, err := agents.ReadTranscript(hit.Ref())
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	md := tr.Markdown()
	if outPath != "" {
		if err := writeNewFile(outPath, []byte(md)); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if _, err := fmt.Fprintf(out, "Wrote %s\n", outPath); err != nil {
			return 1
		}
		return 0
	}
	if _, err := io.WriteString(out, md); err != nil {
		return 1
	}
	return 0
}
