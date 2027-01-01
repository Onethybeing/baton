package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
)

func runMenu(t *testing.T, keys ...tea.KeyMsg) menuModel {
	t.Helper()
	m := newMenu("Claude account", []string{"main   a@x", "work   b@x", "+ add account"}, 1, ", M = manage accounts", "M")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 20))
	for _, k := range keys {
		tm.Send(k)
	}
	return tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(menuModel)
}

func key(s string) tea.KeyMsg {
	switch s {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestMenuKeys(t *testing.T) {
	if m := runMenu(t, key("down"), key("enter")); m.result != 2 || m.cancelled {
		t.Fatalf("down+enter: %+v", m)
	}
	if m := runMenu(t, key("up"), key("up"), key("enter")); m.result != 2 { // wraps around
		t.Fatalf("up wrap: %d", m.result)
	}
	if m := runMenu(t, key("1")); m.result != 0 {
		t.Fatalf("number: %d", m.result)
	}
	if m := runMenu(t, key("9"), key("esc")); !m.cancelled {
		t.Fatal("out of range number accepted / esc ignored")
	}
	if m := runMenu(t, key("m")); m.extra != 'M' {
		t.Fatalf("extra key: %q", m.extra)
	}
}

func TestMenuView(t *testing.T) {
	m := newMenu("Claude account", []string{"main", "work"}, 1, "", "")
	v := stripANSI(m.View())
	for _, want := range []string{" Claude account", " Up/Down or number, Enter = pick, Esc/q = cancel", "    1. main", "  > 2. work"} {
		if !strings.Contains(v, want) {
			t.Fatalf("view missing %q:\n%s", want, v)
		}
	}
}

func TestMenuColoredItems(t *testing.T) {
	plain := "work      b@example.com  " + strings.Repeat("x", 30)
	colored := "work      b@example.com  \x1b[32m" + strings.Repeat("x", 30) + "\x1b[0m"
	m := newMenu("Claude account", []string{colored, "main"}, 0, "", "")
	if m.width != len(plain)+6 {
		t.Fatalf("width %d counts the color codes; want %d", m.width, len(plain)+6)
	}
	if v := m.View(); strings.Contains(v, "\x1b[32m") || !strings.Contains(v, "  > 1. "+plain) {
		t.Fatalf("the selected row keeps its own colors, which cut the highlight:\n%q", v)
	}
	m.sel = 1
	if v := m.View(); !strings.Contains(v, colored) {
		t.Fatalf("an unselected row lost its colors:\n%q", v)
	}
}

func TestPromptModel(t *testing.T) {
	tm := teatest.NewTestModel(t, newPrompt(" New account name"), teatest.WithInitialTermSize(80, 5))
	tm.Type("Work 2")
	tm.Send(key("enter"))
	if p := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(promptModel); p.value != "Work 2" || p.cancelled {
		t.Fatalf("got %+v", p)
	}
	tm = teatest.NewTestModel(t, newPrompt(" x"), teatest.WithInitialTermSize(80, 5))
	tm.Type("abc")
	tm.Send(key("esc"))
	if p := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(promptModel); !p.cancelled {
		t.Fatal("esc did not cancel")
	}
}

func TestMenuQCancels(t *testing.T) {
	if m := runMenu(t, key("q")); !m.cancelled {
		t.Fatal("q should cancel a menu (the old bash menus did)")
	}
}
