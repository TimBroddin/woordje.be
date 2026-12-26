package main

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

const (
	revealEvery = 120 * time.Millisecond
	clockEvery  = 20 * time.Second
	idleAfter   = 20 * time.Minute

	// The menu is printed character by character, in a bit under a second
	printEvery = 25 * time.Millisecond
	printSteps = 32
)

type screen int

const (
	screenMenu screen = iota
	screenGame
	screenHelp
	screenStats
	screenShare
)

type (
	revealMsg struct{ seq int }
	printMsg  struct{}
	clockMsg  time.Time
)

var menuItems = []struct{ key, label string }{
	{"s", "Speel het woord van vandaag"},
	{"t", "Jouw statistieken"},
	{"u", "Uitleg en instellingen"},
	{"q", "Stoppen"},
}

type model struct {
	words   *Words
	profile *Profile
	now     func() time.Time
	online  func() int // how many people are playing
	visitor int        // their number on the visitor counter

	gameID  int
	length  int
	input   string
	message string
	screen  screen
	back    screen // where closing a window leads

	menuItem int
	printed  int // characters of the menu that came in so far, or -1 for all

	// The letters of the last guess turn over one by one. revealed counts how
	// many are open; it equals length when nothing is animating.
	revealed  int
	revealSeq int

	started map[int]time.Time     // word length → first letter typed
	elapsed map[int]time.Duration // word length → time to solve, this session only
	lastKey time.Time

	width, height int
	plain         bool // few or no colours: mark letters with brackets as well
}

func newModel(words *Words, profile *Profile, now func() time.Time) *model {
	m := &model{
		words:   words,
		profile: profile,
		now:     now,
		started: map[int]time.Time{},
		elapsed: map[int]time.Duration{},
		lastKey: now(),
		online:  func() int { return 1 },
	}
	m.length = profile.WordLength
	if m.length < minLength || m.length > maxLength {
		m.length = 6 // the website's default
	}
	m.startDay(gameIDAt(now()))
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(clock(), printMore())
}

func printMore() tea.Cmd {
	return tea.Tick(printEvery, func(time.Time) tea.Msg { return printMsg{} })
}

func clock() tea.Cmd {
	return tea.Tick(clockEvery, func(t time.Time) tea.Msg { return clockMsg(t) })
}

func (m *model) reveal() tea.Cmd {
	seq := m.revealSeq
	return tea.Tick(revealEvery, func(time.Time) tea.Msg { return revealMsg{seq} })
}

func (m *model) solution() string  { return m.words.solution(m.gameID, m.length) }
func (m *model) guesses() []string { return m.profile.Guesses[m.length] }
func (m *model) isPrinting() bool  { return m.printed >= 0 }
func (m *model) isRevealing() bool { return m.revealed < m.length }
func (m *model) isOver() bool      { return isOver(m.guesses(), m.solution()) }
func (m *model) showsResult() bool { return m.isOver() && !m.isRevealing() }
func (m *model) shareText() string {
	streak := m.profile.stats(m.length, m.gameID).Streak
	return shareText(&m.profile.Player, m.solution(), streak, m.elapsed[m.length])
}

func (m *model) startDay(gameID int) {
	m.gameID = gameID
	m.profile.startDay(gameID)
	clear(m.started)
	clear(m.elapsed)
	m.setLength(m.length)
}

func (m *model) setLength(length int) {
	m.length = length
	m.input = ""
	m.message = ""
	m.revealed = length
	m.revealSeq++ // drops a running animation
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ColorProfileMsg:
		m.plain = msg.Profile <= colorprofile.ANSI

	case printMsg:
		if m.isPrinting() {
			m.printed += max(m.width*m.height/printSteps, 1)
			if m.printed >= m.width*m.height && m.width > 0 {
				m.printed = -1
				return m, nil
			}
			return m, printMore()
		}

	case clockMsg:
		if m.now().Sub(m.lastKey) > idleAfter {
			return m, tea.Quit
		}
		if id := gameIDAt(m.now()); id != m.gameID {
			m.startDay(id)
			m.message = "Een nieuwe dag, een nieuw woord!"
			if m.screen == screenShare {
				m.screen = screenGame
			}
		}
		return m, clock()

	case revealMsg:
		if msg.seq == m.revealSeq && m.isRevealing() {
			m.revealed++
			return m, m.reveal()
		}

	case tea.PasteMsg:
		m.lastKey = m.now()
		if m.screen == screenGame {
			m.typeLetters(msg.Content)
		}

	case tea.KeyPressMsg:
		m.lastKey = m.now()
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" || key == "ctrl+d" {
		return tea.Quit
	}

	switch m.screen {
	case screenMenu:
		return m.handleMenuKey(key)
	case screenHelp, screenStats, screenShare:
		m.handleWindowKey(key)
		return nil
	}

	switch key {
	case "left":
		m.pickLength(m.length - 1)
	case "right":
		m.pickLength(m.length + 1)
	case "3", "4", "5", "6", "7", "8", "9":
		m.pickLength(int(key[0] - '0'))
	case "0":
		m.pickLength(10)
	case "tab":
		m.open(screenStats)
	case "?":
		m.open(screenHelp)
	case "backspace", "ctrl+h":
		if m.input != "" {
			m.input = m.input[:len(m.input)-1]
		}
		m.message = ""
	case "esc":
		if m.input == "" {
			m.screen = screenMenu
		}
		m.input = ""
		m.message = ""
	case "ctrl+u", "ctrl+w":
		m.input = ""
		m.message = ""
	case "enter":
		return m.submit()
	default:
		if m.showsResult() {
			if strings.EqualFold(key, "c") {
				m.open(screenShare)
				return tea.SetClipboard(m.shareText())
			}
			return nil
		}
		m.typeLetters(msg.Key().Text)
	}
	return nil
}

func (m *model) handleMenuKey(key string) tea.Cmd {
	m.printed = -1 // any key skips the printing
	switch key {
	case "up", "shift+tab":
		m.menuItem = (m.menuItem + len(menuItems) - 1) % len(menuItems)
	case "down", "tab":
		m.menuItem = (m.menuItem + 1) % len(menuItems)
	case "enter", "space":
		return m.choose(menuItems[m.menuItem].key)
	case "?":
		return m.choose("u")
	default:
		return m.choose(strings.ToLower(key))
	}
	return nil
}

func (m *model) choose(key string) tea.Cmd {
	for i, item := range menuItems {
		if item.key == key {
			m.menuItem = i
		}
	}
	switch key {
	case "s":
		m.screen = screenGame
		if !m.profile.SeenHelp {
			m.open(screenHelp)
		}
	case "t":
		m.open(screenStats)
	case "u":
		m.open(screenHelp)
	case "q":
		return tea.Quit
	}
	return nil
}

// open shows a window on top of the menu or the game.
func (m *model) open(window screen) {
	if m.screen == screenMenu || m.screen == screenGame {
		m.back = m.screen
	}
	m.screen = window
	if window == screenHelp && !m.profile.SeenHelp {
		m.save(func(p *Player) { p.SeenHelp = true })
	}
}

func (m *model) handleWindowKey(key string) {
	switch key {
	case "enter", "esc", "space", "q":
		m.screen = m.back
		return
	}

	switch m.screen {
	case screenStats:
		switch key {
		case "tab":
			m.screen = m.back
		case "?":
			m.open(screenHelp)
		case "left":
			m.pickLength(m.length - 1)
		case "right":
			m.pickLength(m.length + 1)
		}
	case screenHelp:
		switch key {
		case "?":
			m.screen = m.back
		case "tab":
			m.open(screenStats)
		case "m":
			m.save(func(p *Player) { p.HardMode = !p.HardMode })
		case "h":
			m.save(func(p *Player) { p.HighContrast = !p.HighContrast })
		}
	}
}

func (m *model) save(fn func(*Player)) {
	_ = m.profile.update(func(p *Player) error {
		p.startDay(m.gameID)
		fn(p)
		return nil
	})
}

func (m *model) pickLength(length int) {
	if length < minLength {
		length = maxLength
	} else if length > maxLength {
		length = minLength
	}
	if length != m.length {
		m.setLength(length)
	}
}

func (m *model) typeLetters(text string) {
	if m.isOver() {
		return
	}
	for _, r := range strings.ToLower(text) {
		if r < 'a' || r > 'z' || len(m.input) >= m.length {
			continue
		}
		m.input += string(r)
		m.message = ""
		// No time for a game that was started in an earlier session
		if m.started[m.length].IsZero() && len(m.guesses()) == 0 {
			m.started[m.length] = m.now()
		}
	}
}

func (m *model) submit() tea.Cmd {
	if m.isOver() || m.isRevealing() || m.input == "" {
		return nil
	}
	if len(m.input) < m.length {
		m.message = "Te weinig letters"
		return nil
	}

	// Guessing right after midnight, before the clock noticed
	if id := gameIDAt(m.now()); id != m.gameID {
		m.startDay(id)
		m.message = "Een nieuwe dag, een nieuw woord!"
		return nil
	}

	err := m.profile.update(func(p *Player) error {
		p.WordLength = m.length
		return p.guess(m.words, m.gameID, m.length, m.input)
	})
	if err != nil {
		m.message = err.Error()
		return nil
	}

	if start := m.started[m.length]; !start.IsZero() && isWon(m.guesses(), m.solution()) {
		m.elapsed[m.length] = m.now().Sub(start)
	}
	m.input = ""
	m.message = ""
	m.revealed = 0
	m.revealSeq++
	return m.reveal()
}
