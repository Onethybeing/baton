package fanout

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/nocolor"
	"github.com/Onethybeing/baton/internal/paths"
)

type tick struct{}

type dashRow struct {
	t     Task
	s     State
	who   string
	files int
	last  string
}

// dashModel is `baton fan`: state, files changed and last action per worker, refreshed every 1.5 s.
type dashModel struct {
	p       paths.Paths
	r       *Run
	rows    []dashRow
	sel     int
	details bool
	msg     string
	armed   ID // first k pressed on this worker
	width   int
	started int64
	filesAt time.Time
	action  string // "collect" when m was pressed
}

func newDash(p paths.Paths, r *Run) dashModel {
	m := dashModel{p: p, r: r, width: 100, started: time.Now().UnixMilli()}
	for _, t := range r.Tasks {
		if s := r.State(t.ID); s.StartedAt != 0 && s.StartedAt < m.started {
			m.started = s.StartedAt
		}
	}
	return m
}

func (m *dashModel) refresh() {
	files := time.Since(m.filesAt) > 3*time.Second
	if files {
		m.filesAt = time.Now()
	}
	old := map[ID]int{}
	for _, row := range m.rows {
		old[row.t.ID] = row.files
	}
	m.rows = m.rows[:0]
	for _, t := range m.r.Tasks {
		s := LiveState(m.r, t.ID)
		acc, _ := account(m.p, t.Account)
		row := dashRow{t: t, s: s, who: acc.Agent + "·" + t.Account, files: old[t.ID]}
		if files {
			row.files = FilesChanged(m.r, t.ID)
		}
		switch {
		case s.Status == "in terminal":
			row.last = "in its terminal pane"
		case s.Note != "":
			row.last = s.Note
		default:
			if a := LastActions(m.r, t.ID, 1); len(a) > 0 {
				row.last = a[0]
			}
		}
		m.rows = append(m.rows, row)
	}
}

func (m dashModel) Init() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}

func (m dashModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(msg.Width, 80)
	case tick:
		m.refresh()
		return m, tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
	case tea.KeyMsg:
		n := len(m.r.Tasks)
		k := msg.String()
		if k == "q" || k == "esc" || k == "ctrl+c" {
			return m, tea.Quit
		}
		m.msg = ""
		if k != "k" {
			m.armed = ""
		}
		var cur *Task
		if m.sel < n {
			cur = &m.r.Tasks[m.sel]
		}
		switch k {
		case "up", "K":
			m.sel = max(0, m.sel-1)
		case "down", "j", "J":
			m.sel = min(n-1, m.sel+1)
		case "enter":
			m.details = !m.details
		case "t":
			if cur != nil {
				m.msg = MoveToTerminal(m.r, cur.ID)
			}
		case "k":
			if cur != nil {
				if m.armed == cur.ID {
					Stop(m.r, cur.ID)
					m.msg, m.armed = fmt.Sprintf("Stopped worker %s.", cur.ID), ""
				} else {
					m.armed = cur.ID
					m.msg = fmt.Sprintf("%sPress k again to stop worker %s.%s", cY, cur.ID, cR)
				}
			}
		case "m":
			m.action = "collect"
			return m, tea.Quit
		}
		m.refresh()
	}
	return m, nil
}

func (m dashModel) View() string {
	w := m.width
	elapsed := time.Since(time.UnixMilli(m.started))
	var b strings.Builder
	fmt.Fprintf(&b, " %sbaton fan%s · %s   %s%s elapsed%s\n\n", cB, cR, short(m.r.Goal, w-40), cDim, ago(elapsed), cR)
	fmt.Fprintf(&b, " %s%s%s%s%s%s%sLast action%s\n", cDim, pad("", 2), pad("#", 4), pad("Task", 20), pad("Agent·account", 20), pad("State", 15), pad("Files", 7), cR)
	for i, row := range m.rows {
		marker := " "
		if i == m.sel {
			marker = cC + "›" + cR
		}
		line := pad(marker, 2) + pad(string(row.t.ID), 4) + pad(short(row.t.Title, 18), 20) + pad(short(row.who, 18), 20) +
			pad(Label(row.s, true), 15) + pad(fmt.Sprint(row.files), 7) + short(row.last, max(w-82, 20))
		if i == m.sel {
			line = "\x1b[7m" + strings.ReplaceAll(line, cR, cR+"\x1b[7m") + cR
		}
		b.WriteString(" " + line + "\n")
	}
	rule := " " + cDim + strings.Repeat("─", w-2) + cR + "\n"
	b.WriteString(rule)
	if m.details && m.sel < len(m.rows) {
		row := m.rows[m.sel]
		fmt.Fprintf(&b, " %s#%s %s%s  %s%s%s\n", cB, row.t.ID, row.t.Title, cR, cDim, m.r.Worktree(row.t.ID), cR)
		acts := LastActions(m.r, row.t.ID, 10)
		if len(acts) == 0 {
			acts = []string{"(no background log yet)"}
		}
		for _, a := range acts {
			b.WriteString("   " + short(a, w-6) + "\n")
		}
		b.WriteString(rule)
	}
	fmt.Fprintf(&b, " %s[↑↓] select  [Enter] details  [t] open in terminal  [k] stop  [m] merge finished  [q] quit%s\n", cDim, cR)
	if m.msg != "" {
		b.WriteString(" " + m.msg + "\n")
	}
	return b.String()
}

// Watch shows the dashboard; without a terminal it prints the status once. m runs collect after.
func Watch(p paths.Paths, r *Run, out io.Writer) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		Status(p, r, out)
		return nil
	}
	m := newDash(p, r)
	m.refresh()
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(nocolor.Writer(os.Stdout))).Run()
	if err != nil {
		return err
	}
	if fm, ok := final.(dashModel); ok && fm.action == "collect" {
		return Collect(p, r, out)
	}
	return nil
}
