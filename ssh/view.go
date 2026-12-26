package main

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Woordje like an old DOS program: 16 colours, a bar at the top and the bottom,
// windows with double lines and a drop shadow. It fills the whole terminal; the
// bigger that is, the bigger everything gets.

// Belgian layout, like woordje.be
var keyboardRows = []string{"azertyuiop", "qsdfghjklm", "wxcvbn"}

const (
	minWidth  = 41 // ten 3-wide tiles or keys, with a gap between them
	minHeight = 21 // ten letters: eleven rows of tiles
)

// The colours of a DOS screen. Terminals let people restyle their own 16
// colours, so these are looked up in the fixed part of the 256 instead.
type dos int

const (
	black dos = iota
	blue
	green
	cyan
	red
	magenta
	brown
	lightGray
	darkGray
	lightBlue
	lightGreen
	lightCyan
	lightRed
	lightMagenta
	yellow
	white
)

var (
	dosIn256 = [16]string{"16", "18", "28", "37", "124", "127", "136", "250", "240", "63", "83", "87", "203", "207", "227", "231"}
	dosIn16  = [16]string{"0", "4", "2", "6", "1", "5", "3", "7", "8", "12", "10", "14", "9", "13", "11", "15"}
)

func (m *model) color(c dos) color.Color {
	if m.plain {
		return lipgloss.Color(dosIn16[c])
	}
	return lipgloss.Color(dosIn256[c])
}

func (m *model) fg(c dos) lipgloss.Style { return lipgloss.NewStyle().Foreground(m.color(c)) }

func (m *model) on(fg, bg dos) lipgloss.Style { return m.fg(fg).Background(m.color(bg)) }

// paint puts a background behind everything in s that doesn't have its own.
func (m *model) paint(s string, bg dos) string {
	code := "\x1b[48;5;" + dosIn256[bg] + "m"
	if m.plain {
		code = "\x1b[48;5;" + dosIn16[bg] + "m"
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = code + strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+code) + "\x1b[m"
	}
	return strings.Join(lines, "\n")
}

func (m *model) isNarrow() bool { return m.width < 66 }

// isTall is when there's room to put some air between things.
func (m *model) isTall() bool { return m.height >= 30 }

func (m *model) View() tea.View {
	var content string
	switch {
	case m.width == 0:
		// no size yet
	case m.width < minWidth || m.height < minHeight:
		content = lipgloss.NewStyle().Width(m.width).Align(lipgloss.Center).Render(fmt.Sprintf(
			"Maak je venster iets groter (%d×%d, nodig: %d×%d)", m.width, m.height, minWidth, minHeight))
	case m.screen == screenMenu:
		content = m.viewMenu()
	case m.screen == screenHelp:
		content = m.viewHelp()
	case m.screen == screenStats:
		content = m.viewStats()
	case m.screen == screenShare:
		content = m.viewShare()
	default:
		content = m.viewGame()
	}

	v := tea.NewView("")
	if m.width > 0 {
		v.SetContent(m.paint(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content), black))
	}
	v.AltScreen = true
	v.WindowTitle = "Woordje"
	v.BackgroundColor = lipgloss.Color("#000000")
	return v
}

// ─── Building blocks ────────────────────────────────────────────────────────

// page is one screenful: title bar, content in the middle, status bar.
func (m *model) page(content string, keys ...string) string {
	middle := lipgloss.Place(m.width, m.height-2, lipgloss.Center, lipgloss.Center, content)
	return m.titleBar() + "\n" + middle + "\n" + m.statusBar(keys...)
}

func (m *model) titleBar() string {
	left := " ░▒▓█ WOORDJE █▓▒░"
	right := fmt.Sprintf("woord #%d │ %d online ", m.gameID, m.online())
	if m.isNarrow() {
		left, right = " ▓ WOORDJE ▓", fmt.Sprintf("#%d │ %d online ", m.gameID, m.online())
	}
	gap := max(0, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return m.on(lightCyan, blue).Bold(true).Render(left) +
		m.on(white, blue).Render(strings.Repeat(" ", gap)+right)
}

// statusBar takes pairs: key, what it does. It drops what doesn't fit. The
// time until the next word goes on the right.
func (m *model) statusBar(keys ...string) string {
	key, text := m.on(red, lightGray).Bold(true), m.on(black, lightGray)
	bar, used := text.Render(" "), 1
	for i := 0; i < len(keys); i += 2 {
		separator := ""
		if i > 0 {
			separator = " │ "
			if m.isNarrow() {
				separator = "│"
			}
		}
		width := lipgloss.Width(separator + keys[i] + " " + keys[i+1])
		if used+width > m.width {
			break
		}
		bar += text.Render(separator) + key.Render(keys[i]) + text.Render(" "+keys[i+1])
		used += width
	}
	left := timeLeft(m.gameID, m.now())
	clock := fmt.Sprintf("volgend woord %du %02dm ", int(left.Hours()), int(left.Minutes())%60)
	if m.isNarrow() || used+len(clock) > m.width {
		clock = ""
	}
	return bar + text.Render(strings.Repeat(" ", m.width-used-len(clock))+clock)
}

// window draws content on blue, in a double frame with a shadow.
func (m *model) window(title, content string) string {
	if m.isTall() {
		content = "\n" + content + "\n"
	}
	if !m.isNarrow() {
		sides := 2
		if m.isTall() {
			sides = 4
		}
		content = lipgloss.NewStyle().Padding(0, sides).Render(content)
	}
	width := max(lipgloss.Width(content), lipgloss.Width(title)+6)
	line := m.fg(lightCyan)

	dashes := width - lipgloss.Width(title) - 4
	top := line.Render("╔"+strings.Repeat("═", dashes/2)+"╡ ") + m.fg(yellow).Bold(true).Render(title) +
		line.Render(" ╞"+strings.Repeat("═", dashes-dashes/2)+"╗")
	rows := []string{top}
	for _, row := range strings.Split(content, "\n") {
		rows = append(rows, line.Render("║")+row+strings.Repeat(" ", width-lipgloss.Width(row))+line.Render("║"))
	}
	rows = append(rows, line.Render("╚"+strings.Repeat("═", width)+"╝"))
	framed := strings.Split(m.paint(strings.Join(rows, "\n"), blue), "\n")
	if m.isNarrow() {
		return strings.Join(framed, "\n")
	}

	shadow := m.fg(darkGray).Render("▒▒")
	for i := range framed {
		if i == 0 {
			framed[i] += "  "
		} else {
			framed[i] += shadow
		}
	}
	framed = append(framed, "  "+m.fg(darkGray).Render(strings.Repeat("▒", width+2)))
	return strings.Join(framed, "\n")
}

// banner fades in and out: ░▒▓█ like this █▓▒░
func (m *model) banner(text string, c dos) string {
	return m.fg(c).Render("░▒▓█ ") + m.fg(white).Bold(true).Render(text) + m.fg(c).Render(" █▓▒░")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func timeLeft(gameID int, now time.Time) time.Duration {
	return max(nextGameAt(gameID).Sub(now), time.Minute).Round(time.Minute)
}

func untilNext(gameID int, now time.Time) string {
	left := timeLeft(gameID, now)
	hours, minutes := int(left.Hours()), int(left.Minutes())%60
	if hours == 0 {
		return plural(minutes, "minuut", "minuten")
	}
	return fmt.Sprintf("%du %02dm", hours, minutes)
}

// ─── Main menu ──────────────────────────────────────────────────────────────

func (m *model) viewMenu() string {
	items := make([]string, len(menuItems))
	for i, item := range menuItems {
		bracket, key, text := m.fg(lightCyan), m.fg(yellow).Bold(true), m.fg(white)
		pointer := "  "
		if i == m.menuItem {
			bracket, key, text = m.on(black, cyan), m.on(white, cyan).Bold(true), m.on(white, cyan).Bold(true)
			pointer = "► "
		}
		items[i] = text.Render(pointer) + bracket.Render("[") + key.Render(strings.ToUpper(item.key)) + bracket.Render("] ") +
			text.Render(fmt.Sprintf("%-28s", item.label))
	}

	// The logo gets as big as it can, with 24 lines for everything else
	scale := 0
	if !m.isNarrow() {
		scale = max(1, min((m.width-4)/logoWidth, (m.height-24)/5, maxLogo))
	}
	air, between := []string{}, "\n"
	if m.isTall() {
		air, between = []string{""}, "\n\n"
	}
	parts := append([]string{logo(logoKind{scale: scale, plain: m.plain})}, air...)
	parts = append(parts,
		m.banner("het dagelijkse woordspel", magenta),
		"",
		m.window("Hoofdmenu", strings.Join(items, between)),
	)
	parts = append(append(parts, air...), m.viewToday())
	if m.isNarrow() { // no room for it in the status bar
		parts = append(parts, m.fg(lightGray).Render("nieuw woord over "+untilNext(m.gameID, m.now())))
	}
	parts = append(append(parts, air...), m.viewVisitor())

	page := m.page(lipgloss.JoinVertical(lipgloss.Center, parts...), "▲▼", "kies", "ENTER", "ok", "^C", "stoppen")
	if m.isPrinting() {
		page = printed(page, m.printed)
	}
	return page
}

// viewVisitor is the visitor counter, with digits like the ones that used to
// roll by at the bottom of every website.
func (m *model) viewVisitor() string {
	digits := strings.Split(fmt.Sprintf("%06d", m.visitor), "")
	wheel := m.on(yellow, red).Bold(true)
	for i, digit := range digits {
		digits[i] = wheel.Render(digit)
	}
	edge := m.on(black, red)
	return m.fg(lightGray).Render("je bent bezoeker ") +
		edge.Render(" ") + strings.Join(digits, edge.Render("│")) + edge.Render(" ")
}

// viewToday sums up which of today's words are done: "vandaag: 4√ 6×".
func (m *model) viewToday() string {
	done := ""
	for n := minLength; n <= maxLength; n++ {
		if mark, st := m.outcome(n); mark != "" {
			done += st.Render(fmt.Sprintf(" %d%s", n, mark))
		}
	}
	if done == "" {
		return m.fg(lightCyan).Render("je hebt vandaag nog niets gespeeld")
	}
	return m.fg(lightCyan).Render("vandaag:") + done
}

// outcome marks the words of today that are finished.
func (m *model) outcome(length int) (string, lipgloss.Style) {
	solution := m.words.solution(m.gameID, length)
	if guesses := m.profile.Guesses[length]; isWon(guesses, solution) {
		return "√", m.fg(lightGreen)
	} else if isOver(guesses, solution) {
		return "×", m.fg(lightRed)
	}
	return "", m.fg(lightCyan)
}

// printed cuts a screen off after a number of characters, as if the rest is
// still coming in.
func printed(page string, chars int) string {
	lines := strings.Split(page, "\n")
	for i, line := range lines {
		width := lipgloss.Width(line)
		if chars < width {
			lines[i] = ansi.Truncate(line, chars, "") + "█" + strings.Repeat(" ", width-chars-1)
			for j := i + 1; j < len(lines); j++ {
				lines[j] = strings.Repeat(" ", width)
			}
			break
		}
		chars -= width
	}
	return strings.Join(lines, "\n")
}

// ─── Game ───────────────────────────────────────────────────────────────────

// layout is a size for the tiles and the keyboard that go together.
type layout struct {
	tile tileSize
	key  keySize
}

// Biggest first; the last one fits in the smallest window.
var layouts = []layout{
	{tileSize{16, 8, true}, keySize{7, 3, 1}},
	{tileSize{11, 5, true}, keySize{7, 3, 1}},
	{tileSize{11, 5, true}, keySize{5, 1, 1}},
	{tileSize{7, 3, true}, keySize{7, 3, 1}},
	{tileSize{7, 3, true}, keySize{5, 1, 1}},
	{tileSize{7, 3, true}, keySize{3, 1, 0}},
	{tileSize{5, 1, true}, keySize{5, 1, 1}},
	{tileSize{5, 1, true}, keySize{3, 1, 0}},
	{tileSize{3, 1, true}, keySize{3, 1, 0}},
	{tileSize{5, 1, false}, keySize{3, 1, 0}},
	{tileSize{3, 1, false}, keySize{3, 1, 0}},
}

// pickLayout also tells how many lines are left over.
func (m *model) pickLayout() (layout, int) {
	const others = 4 // bars, lengths and message
	best, spare := layouts[len(layouts)-1], 0
	for _, l := range layouts {
		spare = m.height - others - maxGuesses(m.length)*l.tile.rows() - l.key.rows()
		air := 0
		if l.key.gap > 0 { // don't squeeze the bigger ones in between the bars
			air = 3
		}
		if spare >= air && m.length*(l.tile.width+1) <= m.width && l.key.columns() <= m.width {
			return l, spare
		}
	}
	return best, max(spare, 0)
}

func (m *model) viewGame() string {
	size, spare := m.pickLayout()

	var parts []string
	add := func(part string) { parts = append(parts, part) }
	blank := func() {
		if spare > 0 {
			parts = append(parts, "")
			spare--
		}
	}

	kind := logoKind{plain: m.plain}
	if !m.isNarrow() {
		kind.scale = 1
	}
	if art := logo(kind); spare > lipgloss.Height(art)+3 {
		spare -= lipgloss.Height(art)
		add(art)
		blank()
	}
	add(m.viewLengths())
	blank()
	add(m.viewBoard(size.tile))
	message := ""
	if m.message != "" {
		message = m.fg(lightRed).Bold(true).Render("■ " + m.message + " ■")
	}
	add(message)
	if spare > 2 { // the last ones go above and below everything
		blank()
	}
	if m.showsResult() { // as high as the keyboard, so that nothing jumps
		add(lipgloss.PlaceVertical(size.key.rows(), lipgloss.Center, m.viewResult()))
	} else {
		add(m.viewKeyboard(size.key))
	}
	return m.page(lipgloss.JoinVertical(lipgloss.Center, parts...),
		"◄►", "lengte", "TAB", "stats", "?", "uitleg", "ESC", "menu", "^C", "stoppen")
}

func (m *model) viewLengths() string {
	width := 5
	if m.width >= 120 {
		width = 9
	}
	var cells []string
	for n := minLength; n <= maxLength; n++ {
		mark, st := "", m.fg(lightCyan)
		// Don't give away the ending while the letters are still turning
		if n != m.length || !m.isRevealing() {
			mark, st = m.outcome(n)
		}
		label := fmt.Sprint(n) + mark
		if n == m.length {
			st = m.on(white, magenta).Bold(true)
			label = "►" + label + "◄"
		}
		cells = append(cells, st.Width(width).Align(lipgloss.Center).Render(label))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, cells...)
}

type tileSize struct {
	width, height int
	shadow        bool // one more row; there's always a column between tiles
}

func (s tileSize) rows() int {
	if s.shadow {
		return s.height + 1
	}
	return s.height
}

// letterScale is how big a letter is drawn, or 0 for a normal character.
func (s tileSize) letterScale() int { return s.height / 4 }

type keySize struct{ width, height, gap int }

func (k keySize) rows() int { return len(keyboardRows)*(k.height+k.gap) - k.gap }

// indent staggers the rows like the real thing, or the keys melt into columns.
func (k keySize) indent(row int) int { return []int{0, (k.width + 1) / 2, 2 * (k.width + 1)}[row] }

func (k keySize) columns() int { return 10*(k.width+1) - 1 + k.indent(1) }

func (m *model) viewBoard(size tileSize) string {
	guesses, solution := m.guesses(), m.solution()
	rows := make([]string, 0, maxGuesses(m.length))

	for row := range maxGuesses(m.length) {
		tiles := make([]string, m.length)
		for i := range m.length {
			switch {
			case row < len(guesses):
				letter, score := guesses[row][i], scoreGuess(solution, guesses[row])[i]
				switch {
				case row < len(guesses)-1 || i < m.revealed:
					text, st := m.scored(letter, score)
					tiles[i] = m.tile(size, text, st)
				case i == m.revealed:
					tiles[i] = m.tile(size, "▒", m.on(lightGray, blue))
				default:
					tiles[i] = m.tile(size, upper(letter), m.on(white, blue).Bold(true))
				}
			case row == len(guesses) && !m.isOver():
				// An input field, with a blinking cursor
				text, st := " ", m.on(white, blue).Bold(true)
				if i < len(m.input) {
					text = upper(m.input[i])
				} else if i == len(m.input) {
					text, st = "▄", m.on(yellow, blue).Blink(true)
				} else if m.plain {
					text = "_"
				}
				tiles[i] = m.tile(size, text, st)
			default:
				tiles[i] = m.emptyTile(size)
			}
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, tiles...))
	}
	return strings.Join(rows, "\n")
}

func upper(letter byte) string { return strings.ToUpper(string(letter)) }

// scored gives a letter the colour of its score. With few colours it also gets
// brackets, so that you can still tell them apart.
func (m *model) scored(letter byte, score Score) (string, lipgloss.Style) {
	text := upper(letter)
	good, off := m.on(white, green), lipgloss.NewStyle().Foreground(m.color(black)).Background(m.color(yellow))
	if !m.plain {
		off = off.Background(lipgloss.Color("178"))
	}
	if m.profile.HighContrast {
		good, off = m.on(white, red), m.on(white, lightBlue)
		if !m.plain {
			good, off = good.Background(lipgloss.Color("166")), off.Background(lipgloss.Color("32"))
		}
	}
	switch score {
	case Good:
		if m.plain {
			text = "[" + text + "]"
		}
		return text, good.Bold(true)
	case Off:
		if m.plain {
			text = "(" + text + ")"
		}
		return text, off.Bold(true)
	}
	if m.plain {
		return text, m.on(black, lightGray)
	}
	return text, m.on(white, darkGray).Bold(true)
}

// tile draws a letter like a button in an old DOS program: with a shadow.
func (m *model) tile(size tileSize, text string, st lipgloss.Style) string {
	text = size.enlarge(text)
	face := strings.Split(st.Width(size.width).Height(size.height).
		Align(lipgloss.Center, lipgloss.Center).Render(text), "\n")
	if !size.shadow {
		return face[0] + " "
	}
	shade := m.fg(darkGray)
	if !m.plain {
		shade = shade.Foreground(lipgloss.Color("236"))
	}
	for i := range face {
		if i == 0 {
			face[i] += shade.Render("▄")
		} else {
			face[i] += shade.Render("█")
		}
	}
	return strings.Join(face, "\n") + "\n " + shade.Render(strings.Repeat("▀", size.width))
}

// enlarge fills a tile with what's normally one character. Letters can have
// brackets around them.
func (s tileSize) enlarge(text string) string {
	scale := s.letterScale()
	switch {
	case text == "▒":
		return strings.TrimSuffix(strings.Repeat(strings.Repeat(text, s.width)+"\n", s.height), "\n")
	case scale == 0:
		return text
	case text == "▄" || text == "_":
		return strings.Repeat("\n", 3*scale-1) + strings.Repeat(text, 5*scale)
	}

	before, after, letter := "", "", text
	if len(text) == 3 {
		before, letter, after = text[:1]+" ", text[1:2], " "+text[2:]
	}
	if _, ok := tileFont[letter[0]]; !ok || len(letter) != 1 {
		return text
	}
	lines := bigLetter(letter[0], scale)
	for i := range lines {
		lines[i] = before + lines[i] + after
	}
	return strings.Join(lines, "\n")
}

func (m *model) emptyTile(size tileSize) string {
	row := m.fg(darkGray).Render(strings.Repeat("░", size.width)) + " "
	lines := strings.TrimSuffix(strings.Repeat(row+"\n", size.height), "\n")
	if size.shadow {
		lines += "\n" + strings.Repeat(" ", size.width+1)
	}
	return lines
}

func (m *model) viewKeyboard(size keySize) string {
	best := map[byte]Score{}
	guesses, solution := m.guesses(), m.solution()
	if m.isRevealing() {
		guesses = guesses[:len(guesses)-1]
	}
	for _, g := range guesses {
		for i, s := range scoreGuess(solution, g) {
			if known, ok := best[g[i]]; !ok || s > known {
				best[g[i]] = s
			}
		}
	}

	rows := make([]string, len(keyboardRows))
	for i, row := range keyboardRows {
		keys := []string{strings.Repeat(" ", size.indent(i))}
		for j := range len(row) {
			text, st := upper(row[j]), m.on(black, lightGray)
			if score, used := best[row[j]]; used && score == Bad {
				text, st = "·", m.fg(darkGray)
			} else if used {
				text, st = m.scored(row[j], score)
			}
			if j > 0 {
				keys = append(keys, " ")
			}
			keys = append(keys, st.Width(size.width).Height(size.height).
				Align(lipgloss.Center, lipgloss.Center).Render(text))
		}
		rows[i] = lipgloss.JoinHorizontal(lipgloss.Top, keys...)
	}
	return lipgloss.NewStyle().Width(size.columns()).Render(
		strings.Join(rows, strings.Repeat("\n", size.gap+1)))
}

func (m *model) viewResult() string {
	guesses, solution := m.guesses(), m.solution()
	title := m.banner("HELAAS! Het was "+strings.ToUpper(solution), red)
	if isWon(guesses, solution) {
		title = m.banner("GERADEN IN "+strings.ToUpper(plural(len(guesses), "poging", "pogingen")), green)
	}
	next := "nieuw woord over " + untilNext(m.gameID, m.now())
	if streak := m.profile.stats(m.length, m.gameID).Streak; streak > 1 {
		next = fmt.Sprintf("%d op rij · %s", streak, next)
	}
	return lipgloss.JoinVertical(lipgloss.Center,
		title,
		m.fg(lightGray).Render(next),
		m.fg(lightCyan).Render("[")+m.fg(yellow).Bold(true).Render("C")+m.fg(lightCyan).Render("]")+
			m.fg(white).Render(" kopieer je resultaat"),
	)
}

// ─── Windows ────────────────────────────────────────────────────────────────

func (m *model) viewHelp() string {
	text, faint := m.fg(white), m.fg(lightGray)

	example := func(word string, at int, score Score, explanation string) string {
		var tiles strings.Builder
		for i := range len(word) {
			s := Bad
			if i == at {
				s = score
			}
			letter, st := m.scored(word[i], s)
			tiles.WriteString(m.tile(tileSize{width: 3, height: 1}, letter, st))
		}
		return tiles.String() + text.Render(explanation)
	}
	toggle := func(key, label, explanation string, on bool) string {
		box := faint.Render("[ ] ")
		if on {
			box = m.fg(lightGreen).Bold(true).Render("[√] ")
		}
		return box + m.fg(yellow).Bold(true).Render(strings.ToUpper(key)) + text.Render(" "+label) +
			"\n      " + faint.Render(explanation)
	}

	lines := []string{
		text.Render("Raad elke dag een nieuw woord van"),
		text.Render("3 tot 10 letters. Typ en druk op enter."),
		"",
		example("wafel", 0, Good, "W staat juist"),
		example("piano", 2, Off, "A staat elders"),
		example("zomer", -1, Bad, "zit er niet in"),
		"",
		toggle("m", "Extra moeilijk", "gevonden letters hergebruiken", m.profile.HardMode),
		toggle("h", "Hoog contrast", "oranje en blauw", m.profile.HighContrast),
	}
	if m.profile.isGuest() {
		lines = append(lines, "",
			m.fg(yellow).Render("Je speelt als gast: je score wordt niet"),
			m.fg(yellow).Render("bewaard. Maak een sleutel: ssh-keygen"))
	}
	return m.page(m.window("Hoe speel je Woordje?", strings.Join(lines, "\n")),
		"ENTER", "ok", "M", "moeilijk", "H", "contrast", "^C", "stoppen")
}

func (m *model) viewStats() string {
	st := m.profile.stats(m.length, m.gameID)
	played := st.Won + st.Lost
	percent := 0
	if played > 0 {
		percent = (st.Won*100 + played/2) / played
	}

	widest := 28
	if m.width >= 100 && m.isTall() {
		widest = 55
	}
	number := func(value, label string) string {
		return lipgloss.NewStyle().Width((widest + 11) / 3).Align(lipgloss.Center).Render(
			m.fg(yellow).Bold(true).Render(value) + "\n" + m.fg(lightGray).Render(label))
	}

	highest := 1
	for _, n := range st.Distribution {
		highest = max(highest, n)
	}
	bar := func(label string, tries int, c dos) string {
		n := st.Distribution[tries]
		length := n * widest / highest
		if n > 0 {
			length = max(length, 1)
		}
		return m.fg(white).Render(fmt.Sprintf("%2s ", label)) +
			m.fg(c).Render(strings.Repeat("█", length)) +
			m.fg(lightBlue).Render(strings.Repeat("░", widest-length)) +
			m.fg(white).Render(fmt.Sprintf(" %d", n))
	}

	lines := []string{
		lipgloss.JoinHorizontal(lipgloss.Top,
			number(fmt.Sprint(played), "gespeeld"),
			number(fmt.Sprintf("%d%%", percent), "gewonnen"),
			number(fmt.Sprint(st.LongestStreak), "langste reeks")),
		"",
	}
	for tries := 1; tries <= maxGuesses(m.length); tries++ {
		lines = append(lines, bar(fmt.Sprint(tries), tries, lightGreen))
	}
	lines = append(lines, bar("×", -1, lightRed))

	return m.page(m.window(fmt.Sprintf("Jouw statistieken: %d letters", m.length), strings.Join(lines, "\n")),
		"◄►", "lengte", "ENTER", "terug", "^C", "stoppen")
}

// viewShare has no frame, so that you can select the text with the mouse.
func (m *model) viewShare() string {
	return m.page(lipgloss.JoinVertical(lipgloss.Left,
		m.banner("Resultaat gekopieerd", green),
		m.fg(lightGray).Render("Niet op je klembord? Selecteer het hier:"),
		"",
		ansi.Wrap(m.shareText(), m.width, ""),
	), "ENTER", "terug", "^C", "stoppen")
}
