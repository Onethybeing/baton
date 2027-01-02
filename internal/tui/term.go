// Package tui holds baton's menus: the account, chat and manage menus (menus.go) on top of a small
// terminal interface (Term), implemented with Bubble Tea (this file).
package tui

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Onethybeing/baton/internal/nocolor"
)

// Term is everything the menus need from the terminal.
type Term interface {
	// Menu shows numbered items; returns the picked index, or -1 when cancelled, or (-1, key)
	// when one of the extra letter keys was pressed.
	Menu(title string, items []string, selected int, hint, extraKeys string) (int, rune)
	Prompt(text string) string // one line of text; empty when cancelled
	Key() rune                 // one key press
	Print(color, text string)  // one line in a color ("" = plain)
}

var (
	styleTitle = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	styleHint  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	styleSel   = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	reANSI     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

func stripANSI(s string) string { return reANSI.ReplaceAllString(s, "") }

// ---- menu

type menuModel struct {
	title, hint string
	items       []string
	sel, width  int // width: natural width from items
	cols        int // terminal width once WindowSizeMsg arrives (0 = unknown)
	extraKeys   string
	result      int
	extra       rune
	cancelled   bool
}

func newMenu(title string, items []string, sel int, hint, extra string) menuModel {
	w := 40
	for _, it := range items {
		if n := lipgloss.Width(it) + 6; n > w {
			w = n
		}
	}
	if sel < 0 || sel >= len(items) {
		sel = 0
	}
	return menuModel{title: title, hint: hint, items: items, sel: sel, width: w, extraKeys: strings.ToUpper(extra), result: -1}
}

func (m menuModel) Init() tea.Cmd { return nil }

func (m menuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.cols = max(sz.Width, 0)
		return m, nil
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok || len(m.items) == 0 {
		return m, nil
	}
	n := len(m.items)
	switch k.Type {
	case tea.KeyUp:
		m.sel = (m.sel - 1 + n) % n
	case tea.KeyDown:
		m.sel = (m.sel + 1) % n
	case tea.KeyEnter:
		m.result = m.sel
		return m, tea.Quit
	case tea.KeyEsc, tea.KeyCtrlC:
		m.cancelled = true
		return m, tea.Quit
	case tea.KeyRunes:
		if len(k.Runes) != 1 {
			return m, nil
		}
		r := k.Runes[0]
		if up := []rune(strings.ToUpper(string(r)))[0]; strings.ContainsRune(m.extraKeys, up) {
			m.extra = up
			return m, tea.Quit
		}
		if r == 'q' || r == 'Q' { // as the old bash menus
			m.cancelled = true
			return m, tea.Quit
		}
		if r >= '1' && r <= '9' && int(r-'0') <= n {
			m.result, m.sel = int(r-'1'), int(r-'1')
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m menuModel) View() string {
	cols := m.cols
	itemW := m.width
	if cols > 0 {
		itemW = min(itemW, cols)
	}
	fit := func(s string, w int) string {
		if cols <= 0 {
			return s
		}
		return ansi.Truncate(s, w, "…")
	}
	var b strings.Builder
	b.WriteString("\n " + styleTitle.Render(fit(m.title, max(cols-1, 0))) + "\n")
	b.WriteString(" " + styleHint.Render(fit("Up/Down or number, Enter = pick, Esc/q = cancel"+m.hint, max(cols-1, 0))) + "\n")
	for i, it := range m.items {
		if i == m.sel {
			line := fit(fmt.Sprintf("  > %d. %s", i+1, stripANSI(it)), itemW) // a row's own colors would end the highlight
			b.WriteString(styleSel.Render(line+strings.Repeat(" ", max(0, itemW-lipgloss.Width(line)))) + "\n")
		} else {
			row := fmt.Sprintf("    %d. %s", i+1, it)
			line := fit(row, itemW)
			if line != row && strings.Contains(line, "\x1b[") { // ansi.Truncate drops a trailing reset after the cut
				line += "\x1b[0m"
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// ---- prompt (a small line editor; bubbles/textinput pulls in a clipboard package whose start-up
// scan of PATH cost over a second on systems with long PATHs)

type promptModel struct {
	label     string
	runes     []rune
	value     string
	cancelled bool
}

func newPrompt(text string) promptModel { return promptModel{label: text + ": "} }

func (m promptModel) Init() tea.Cmd { return nil }

func (m promptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch k.Type {
	case tea.KeyEnter:
		m.value = string(m.runes)
		return m, tea.Quit
	case tea.KeyEsc, tea.KeyCtrlC:
		m.cancelled = true
		return m, tea.Quit
	case tea.KeyBackspace:
		if len(m.runes) > 0 {
			m.runes = m.runes[:len(m.runes)-1]
		}
	case tea.KeyCtrlU:
		m.runes = nil
	case tea.KeySpace:
		if len(m.runes) < 200 {
			m.runes = append(m.runes, ' ')
		}
	case tea.KeyRunes:
		if len(m.runes)+len(k.Runes) <= 200 {
			m.runes = append(m.runes, k.Runes...)
		}
	}
	return m, nil
}

func (m promptModel) View() string { return m.label + string(m.runes) + "█\n" }

// ---- one key

type keyModel struct{ r rune }

func (m keyModel) Init() tea.Cmd { return nil }
func (m keyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.Type {
		case tea.KeyRunes:
			m.r = k.Runes[0]
		case tea.KeyEnter:
			m.r = '\r'
		default:
			m.r = 0
		}
		return m, tea.Quit
	}
	return m, nil
}
func (m keyModel) View() string { return "" }

// TeaTerm is the real terminal.
type TeaTerm struct {
	In  io.Reader
	Out io.Writer
}

// NewTeaTerm uses the process's stdin/stdout.
func NewTeaTerm() *TeaTerm { return &TeaTerm{In: os.Stdin, Out: nocolor.Writer(os.Stdout)} }

func (t *TeaTerm) run(m tea.Model) tea.Model {
	final, err := tea.NewProgram(m, tea.WithInput(t.In), tea.WithOutput(t.Out)).Run()
	if err != nil {
		return m
	}
	return final
}

func (t *TeaTerm) Menu(title string, items []string, sel int, hint, extra string) (int, rune) {
	m := t.run(newMenu(title, items, sel, hint, extra)).(menuModel)
	if m.extra != 0 {
		return -1, m.extra
	}
	if m.cancelled {
		return -1, 0
	}
	return m.result, 0
}

func (t *TeaTerm) Prompt(text string) string {
	m := t.run(newPrompt(text)).(promptModel)
	if m.cancelled {
		return ""
	}
	return m.value
}

func (t *TeaTerm) Key() rune { return t.run(keyModel{}).(keyModel).r }

func (t *TeaTerm) Print(color, text string) {
	if color == "" {
		fmt.Fprintln(t.Out, text)
		return
	}
	fmt.Fprintln(t.Out, lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text))
}
