package tui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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

func checkMenuLinesFit(t *testing.T, m menuModel, termWidth int) {
	t.Helper()
	lines := strings.Split(m.View(), "\n")
	if len(lines) != len(m.items)+4 { // "", title, hint, one line per item, trailing ""
		t.Fatalf("window width %d: got %d lines, want %d item rows plus title/hint:\n%q", termWidth, len(lines), len(m.items), m.View())
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > termWidth {
			t.Errorf("window width %d: line %d has display width %d: %q", termWidth, i, w, stripANSI(line))
		}
		if w, plain := lipgloss.Width(line), lipgloss.Width(stripANSI(line)); w != plain {
			t.Errorf("window width %d: line %d width %d differs without colour (%d)", termWidth, i, w, plain)
		}
	}
	for i := range m.items {
		row := lines[i+3]
		if i != m.sel {
			continue
		}
		want := m.width
		if want > termWidth {
			want = termWidth
		}
		if got := lipgloss.Width(row); got != want {
			t.Errorf("window width %d: selected highlight width %d, want %d: %q", termWidth, got, want, stripANSI(row))
		}
		if strings.Contains(row, "\x1b[32m") {
			t.Errorf("window width %d: selected row kept its own colours inside the highlight", termWidth)
		}
	}
}

func TestMenuFitsWindowSizeMsg(t *testing.T) {
	items := []string{
		"main        main@example.com  folder/subfolder/that/is/really/quite/long",
		"work        work@example.com  another/very/long/folder/path/for/work",
		"\x1b[32mpersonal    personal@example.com  green-bar-that-must-reset-after-cutting\x1b[0m",
	}
	for _, width := range []int{80, 40, 32, 20, 10, 4, 2, 1} {
		m := newMenu("Accounts with long titles", items, 0, ", M = manage", "M")
		updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
		m = updated.(menuModel)
		checkMenuLinesFit(t, m, width)

		if width < 75 {
			row := stripANSI(strings.Split(m.View(), "\n")[4])
			if !strings.Contains(row, "…") {
				t.Errorf("window width %d: long row was not cut with …: %q", width, row)
			}
		}
	}

	m := newMenu("Accounts", items, 0, "", "")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 32, Height: 20})
	m = updated.(menuModel)
	greenRow := strings.Split(m.View(), "\n")[5]
	if !strings.Contains(greenRow, "…") || !strings.HasSuffix(greenRow, "\x1b[0m") {
		t.Errorf("cut coloured row must keep … and reset its colour: %q", greenRow)
	}

	teatestM := teatest.NewTestModel(t, newMenu("Accounts", items, 1, "", ""), teatest.WithInitialTermSize(40, 12))
	teatestM.Send(key("enter"))
	final := teatestM.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(menuModel)
	checkMenuLinesFit(t, final, 40)
}

func TestMenuWideCharactersCutByDisplayWidth(t *testing.T) {
	items := []string{
		"日本語のとても長いチャットタイトルですよこれは折り返しません",
		"🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀",
		"main",
	}
	for _, width := range []int{40, 24} {
		m := newMenu("チャットを選択", items, 0, "", "")
		updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
		m = updated.(menuModel)
		checkMenuLinesFit(t, m, width)
		v := m.View()
		if !utf8.ValidString(v) {
			t.Fatalf("window width %d: view is not valid UTF-8 after cutting wide characters", width)
		}
		lines := strings.Split(v, "\n")
		if !strings.Contains(stripANSI(lines[3]), "…") || !strings.Contains(stripANSI(lines[4]), "…") {
			t.Errorf("window width %d: wide rows were not cut with …:\n%s", width, stripANSI(v))
		}
	}
}

func TestMenuEmptyItemsNarrowWindow(t *testing.T) {
	m := newMenu("No chats found here", nil, 0, "", "")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 12, Height: 10})
	m = updated.(menuModel)
	updated, _ = m.Update(key("down"))
	m = updated.(menuModel)
	checkMenuLinesFit(t, m, 12)
}
