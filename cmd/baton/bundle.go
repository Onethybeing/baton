package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/bundle"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/spin"
)

// baton handoff --export [file] | --import <file>: carry work (notes + uncommitted changes) to
// another PC or person.
func cmdBundle(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	cwd, _ := os.Getwd()
	file := ""
	if len(args) > 1 {
		file = args[1]
	}
	if args[0] == "--import" {
		if file == "" {
			fmt.Fprintln(errOut, "usage: baton handoff --import <bundle.zip>")
			return 2
		}
		stop := spin.Start("Applying the bundle")
		prompt, err := bundle.Import(p, cwd, file)
		stop()
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "Applied the changes and saved the notes. Start your agent here and give it this prompt:")
		fmt.Fprintln(out, prompt)
		return 0
	}
	root, err := bundle.Root(cwd)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	if file == "" {
		// next to the repository, not inside it (a zip inside would be picked up by the next export)
		file = filepath.Join(filepath.Dir(root), fmt.Sprintf("%s-handoff-%s.zip", filepath.Base(root), time.Now().Format("20060102-1504")))
	}
	stop := spin.Start("Writing the handoff bundle")
	err = bundle.Export(p, cwd, file, accounts.ReadLast(p))
	stop()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	fmt.Fprintf(out, "Wrote %s (handoff notes, uncommitted changes, new files). On the other side: baton handoff --import %s\n", file, filepath.Base(file))
	return 0
}
