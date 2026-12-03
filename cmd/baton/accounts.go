package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

// baton accounts list: one line per account, fields split by \x1f (empty fields keep their place):
// name dir model effort email folders('|'-joined) agent. Same output as the old `node accounts.js list`.
func cmdAccounts(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	if len(args) == 0 || args[0] != "list" {
		fmt.Fprintln(errOut, "usage: baton accounts list")
		return 2
	}
	list, err := accounts.Load(p)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	for _, a := range list {
		fmt.Fprintln(out, strings.Join([]string{a.Name, a.Dir, a.Model, a.Effort, accounts.Email(p, a), strings.Join(a.Folders, "|"), a.Agent}, "\x1f"))
	}
	return 0
}
