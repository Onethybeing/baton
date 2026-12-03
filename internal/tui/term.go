// Package tui holds baton's menus: the account, chat and manage menus (menus.go) on top of a small
// terminal interface (Term), implemented with Bubble Tea (this file).
package tui

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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
	sel, width  int
	extraKeys   string
	result      int
	extra       rune
	cancelled   bool
}

func newMenu(title string, items []string, sel int, hint, extra string) menuModel {
	w := 40
	for _, it := range items {
		if n := len([]rune(it)) + 6; n > w {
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
	var b strings.Builder
	b.WriteString("\n " + styleTitle.Render(m.title) + "\n")
	b.WriteString(" " + styleHint.Render("Up/Down or number, Enter = pick, Esc/q = cancel"+m.hint) + "\n")
	for i, it := range m.items {
		if i == m.sel {
			line := fmt.Sprintf("  > %d. %s", i+1, it)
			b.WriteString(styleSel.Render(line+strings.Repeat(" ", max(0, m.width-len([]rune(line))))) + "\n")
		} else {
			b.WriteString(fmt.Sprintf("    %d. %s", i+1, it) + "\n")
		}
	}
	return b.String()
}

// ---- prompt

type promptModel struct {
	input     textinput.Model
	value     string
	cancelled bool
}

func newPrompt(text string) promptModel {
	ti := textinput.New()
	ti.Prompt = text + ": "
	ti.CharLimit = 200
	ti.Focus()
	return promptModel{input: ti}
}

func (m promptModel) Init() tea.Cmd { return textinput.Blink }

func (m promptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.Type {
		case tea.KeyEnter:
			m.value = m.input.Value()
			return m, tea.Quit
		case tea.KeyEsc, tea.KeyCtrlC:
			m.cancelled = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m promptModel) View() string { return m.input.View() + "\n" }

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
func NewTeaTerm() *TeaTerm { return &TeaTerm{In: os.Stdin, Out: os.Stdout} }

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
