package ui

import (
	"fmt"
	"strings"

	"github.com/aur1/log_monitor/internal/config"
	"github.com/aur1/log_monitor/internal/sshconn"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const legendH = 1 // rows consumed by the top legend bar
const statusH = 1 // rows consumed by the bottom status bar
const minPaneH = 4 // minimum visible height for a pane (border+header+2 content)

type pane struct {
	log    config.Log
	lines  []string
	bufLim int
	offset int // 0 = follow tail; >0 = scrolled back N lines
	y0, y1 int // absolute terminal rows (set in View, used for mouse hit-testing)

	headerS lipgloss.Style
	borderS lipgloss.Style
}

func (p *pane) append(line string, isErr bool) {
	if isErr {
		line = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF6060")).Render(line)
	}
	p.lines = append(p.lines, line)
	if len(p.lines) > p.bufLim {
		p.lines = p.lines[len(p.lines)-p.bufLim:]
	}
}

func (p *pane) scrollUp(n int)   { p.offset += n }
func (p *pane) scrollDown(n int) { p.offset -= n; if p.offset < 0 { p.offset = 0 } }
func (p *pane) jumpTop()         { p.offset = p.bufLim }
func (p *pane) jumpBottom()      { p.offset = 0 }

// drag tracks an active mouse-drag resize operation.
type drag struct {
	active   bool
	border   int // index of the pane ABOVE the border being dragged
	startY   int
	startW   [2]int // weights of panes [border] and [border+1] at drag start
}

type LineMsg sshconn.Line

func channelReader(ch <-chan sshconn.Line) tea.Cmd {
	return func() tea.Msg {
		l, ok := <-ch
		if !ok {
			return nil
		}
		return LineMsg(l)
	}
}

func enableMouse() tea.Cmd  { return func() tea.Msg { return tea.EnableMouseAllMotion() } }
func disableMouse() tea.Cmd { return func() tea.Msg { return tea.DisableMouse() } }

type Model struct {
	panes   []*pane
	layout  string
	w, h    int
	focus   int
	weights []int // relative size weight per pane
	mouseOn bool
	drag    drag
	ch      <-chan sshconn.Line
}

func New(cfg *config.Config, ch <-chan sshconn.Line) Model {
	panes := make([]*pane, len(cfg.Logs))
	weights := make([]int, len(cfg.Logs))
	for i, l := range cfg.Logs {
		fg := lipgloss.Color(l.Color)
		if l.Color == "" {
			fg = lipgloss.Color("#7FBBFF")
		}
		panes[i] = &pane{
			log:     l,
			bufLim:  cfg.BufferLines,
			headerS: lipgloss.NewStyle().Foreground(fg).Bold(true).Padding(0, 1),
			borderS: lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#444444")),
		}
		weights[i] = 10 // start equal; integer units make +/- feel proportional
	}
	return Model{panes: panes, layout: cfg.Layout, weights: weights, mouseOn: true, ch: ch}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(channelReader(m.ch), enableMouse())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil

	case LineMsg:
		if msg.LogIndex >= 0 && msg.LogIndex < len(m.panes) {
			m.panes[msg.LogIndex].append(msg.Text, msg.Err)
		}
		return m, channelReader(m.ch)

	case tea.MouseMsg:
		if !m.mouseOn {
			return m, nil
		}
		return m.handleMouse(msg), nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "m":
			m.mouseOn = !m.mouseOn
			if m.mouseOn {
				return m, enableMouse()
			}
			return m, disableMouse()

		case "tab", "down", "j":
			m.focus = (m.focus + 1) % len(m.panes)
		case "shift+tab", "up", "k":
			m.focus = (m.focus - 1 + len(m.panes)) % len(m.panes)

		case "+", "=":
			m.weights[m.focus] += 2
		case "-":
			if m.weights[m.focus] > 2 {
				m.weights[m.focus] -= 2
			}
		case "r":
			for i := range m.weights {
				m.weights[i] = 10
			}

		case "pgup":
			m.panes[m.focus].scrollUp(m.focusedInnerH())
		case "pgdown":
			m.panes[m.focus].scrollDown(m.focusedInnerH())
		case "ctrl+u":
			m.panes[m.focus].scrollUp(m.focusedInnerH() / 2)
		case "ctrl+d":
			m.panes[m.focus].scrollDown(m.focusedInnerH() / 2)
		case "g":
			m.panes[m.focus].jumpTop()
		case "G", "end":
			m.panes[m.focus].jumpBottom()
		}
	}
	return m, nil
}

func (m Model) handleMouse(msg tea.MouseMsg) Model {
	switch msg.Button {

	case tea.MouseButtonLeft:
		switch msg.Action {
		case tea.MouseActionPress:
			// Start drag if clicking on a border row between two panes.
			if b := m.borderAt(msg.Y); b >= 0 {
				m.drag = drag{
					active: true,
					border: b,
					startY: msg.Y,
					startW: [2]int{m.weights[b], m.weights[b+1]},
				}
			} else if idx := m.paneAtY(msg.Y); idx >= 0 {
				m.focus = idx
			}
		case tea.MouseActionRelease:
			m.drag.active = false
		case tea.MouseActionMotion:
			if m.drag.active {
				delta := msg.Y - m.drag.startY
				newA := m.drag.startW[0] + delta*2
				newB := m.drag.startW[1] - delta*2
				if newA >= 2 && newB >= 2 {
					m.weights[m.drag.border] = newA
					m.weights[m.drag.border+1] = newB
				}
			}
		}

	case tea.MouseButtonWheelUp:
		if idx := m.paneAtY(msg.Y); idx >= 0 {
			m.focus = idx
			m.panes[idx].scrollUp(3)
		}
	case tea.MouseButtonWheelDown:
		if idx := m.paneAtY(msg.Y); idx >= 0 {
			m.focus = idx
			m.panes[idx].scrollDown(3)
		}
	}
	return m
}

// borderAt returns the index of the pane above the border at row y,
// or -1 if row y is not a draggable border.
func (m Model) borderAt(y int) int {
	for i := 0; i < len(m.panes)-1; i++ {
		// the bottom border of pane i is at y1-1
		if y == m.panes[i].y1-1 || y == m.panes[i].y1 {
			return i
		}
	}
	return -1
}

func (m Model) paneAtY(y int) int {
	for i, p := range m.panes {
		if y >= p.y0 && y < p.y1 {
			return i
		}
	}
	return -1
}

// paneSizes distributes availH rows among panes proportionally to weights,
// respecting minPaneH for each pane.
func (m Model) paneSizes(availH int) []int {
	n := len(m.panes)
	sizes := make([]int, n)
	total := 0
	for _, w := range m.weights {
		total += w
	}
	allocated := 0
	for i, w := range m.weights {
		if i == n-1 {
			sizes[i] = availH - allocated
		} else {
			sizes[i] = availH * w / total
		}
		if sizes[i] < minPaneH {
			sizes[i] = minPaneH
		}
		allocated += sizes[i]
	}
	return sizes
}

// focusedInnerH returns the content height of the focused pane for scroll math.
func (m Model) focusedInnerH() int {
	if m.h == 0 {
		return 1
	}
	sizes := m.paneSizes(m.h - legendH - statusH)
	if m.focus >= len(sizes) {
		return 1
	}
	h := sizes[m.focus] - 3
	if h < 1 {
		return 1
	}
	return h
}

func (m Model) View() string {
	if m.w == 0 || m.h == 0 || len(m.panes) == 0 {
		return "loading…"
	}

	cols, _ := m.gridDims()
	paneW := m.w / cols
	availH := m.h - legendH - statusH
	sizes := m.paneSizes(availH)

	// Assign y positions and render panes.
	rendered := make([]string, len(m.panes))
	y := legendH
	for i, p := range m.panes {
		p.y0 = y
		p.y1 = y + sizes[i]
		y = p.y1
		rendered[i] = m.renderPane(i, p, paneW, sizes[i])
	}

	body := lipgloss.JoinVertical(lipgloss.Left, rendered...)
	return lipgloss.JoinVertical(lipgloss.Left, m.legendBar(), body, m.statusBar())
}

func (m Model) gridDims() (cols, rows int) {
	n := len(m.panes)
	switch m.layout {
	case "grid":
		cols = 1
		for cols*cols < n {
			cols++
		}
		rows = (n + cols - 1) / cols
	case "columns":
		cols = n
		rows = 1
	default: // rows / stacked
		cols = 1
		rows = n
	}
	return
}

func (m Model) renderPane(idx int, p *pane, w, h int) string {
	if w < 6 || h < minPaneH {
		return strings.Repeat("\n", h)
	}
	innerW := w - 2
	innerH := h - 3 // border(2) + header(1)

	mode := "↓ LIVE"
	if p.offset > 0 {
		mode = fmt.Sprintf("↑ +%d", p.offset)
	}
	sizeHint := fmt.Sprintf("w:%d", m.weights[idx])
	header := fmt.Sprintf(" %s  %s  [%s] %s ", p.log.Label, p.log.Path, mode, sizeHint)
	if len([]rune(header)) > innerW {
		header = string([]rune(header)[:innerW])
	}
	headerLine := p.headerS.Width(innerW).Render(header)

	body := p.lines
	if p.offset > 0 {
		end := len(body) - p.offset
		if end < 0 {
			end = 0
		}
		body = body[:end]
	}
	if len(body) > innerH {
		body = body[len(body)-innerH:]
	}
	wrapped := wrapLines(body, innerW)
	if len(wrapped) > innerH {
		wrapped = wrapped[len(wrapped)-innerH:]
	}
	for len(wrapped) < innerH {
		wrapped = append(wrapped, "")
	}

	border := p.borderS
	if idx == m.focus {
		border = border.BorderForeground(lipgloss.Color("#FFFFFF"))
	}
	// Highlight border when being dragged.
	if m.drag.active && (m.drag.border == idx || m.drag.border+1 == idx) {
		border = border.BorderForeground(lipgloss.Color("#FFD27F"))
	}
	content := lipgloss.JoinVertical(lipgloss.Left, headerLine, strings.Join(wrapped, "\n"))
	return border.Width(innerW).Height(innerH + 1).Render(content)
}

func key(k, desc string) string {
	kStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#555555")).Bold(true).Padding(0, 1)
	dStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#AAAAAA"))
	return kStyle.Render(k) + dStyle.Render(" "+desc)
}

func (m Model) legendBar() string {
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color("#444444")).Render("  │  ")
	keys := strings.Join([]string{
		key("m", "mouse scroll/select"),
		key("+/-", "resize pane"),
		key("r", "reset sizes"),
		key("tab", "next pane"),
		key("PgUp/Dn", "scroll"),
		key("G", "live"),
		key("q", "quit"),
	}, sep)
	return lipgloss.NewStyle().
		Width(m.w).
		Background(lipgloss.Color("#111111")).
		Padding(0, 1).
		Render(keys)
}

func (m Model) statusBar() string {
	mouseLabel := "scroll"
	mouseHint := "m → select mode"
	mouseColor := lipgloss.Color("#A0FFA0")
	if !m.mouseOn {
		mouseLabel = "select"
		mouseHint = "m → scroll mode"
		mouseColor = lipgloss.Color("#FFD27F")
	}

	modeTag := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#000000")).
		Background(mouseColor).
		Bold(true).
		Padding(0, 1).
		Render("mouse:" + mouseLabel)

	dragHint := ""
	if m.mouseOn {
		dragHint = "  drag border to resize"
	}
	hint := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#888888")).
		Render(fmt.Sprintf("  %s%s", mouseHint, dragHint))

	return lipgloss.NewStyle().Width(m.w).Background(lipgloss.Color("#1a1a1a")).Render(modeTag + hint)
}

func wrapLines(in []string, w int) []string {
	if w <= 0 {
		return in
	}
	var out []string
	for _, l := range in {
		runes := []rune(l)
		for len(runes) > w {
			out = append(out, string(runes[:w]))
			runes = runes[w:]
		}
		out = append(out, string(runes))
	}
	return out
}
