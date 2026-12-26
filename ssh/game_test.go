package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var loadTestWords = sync.OnceValues(func() (*Words, error) { return loadWords("../data/woorden.json") })

func testWords(t *testing.T) *Words {
	t.Helper()
	words, err := loadTestWords()
	if err != nil {
		t.Fatal(err)
	}
	return words
}

// smallWords makes "kabel" the word of the day, every day.
func smallWords() *Words {
	w := &Words{lists: map[int][]string{}, valid: map[int]map[string]struct{}{5: {}}}
	for n := minLength; n <= maxLength; n++ {
		w.lists[n] = []string{strings.Repeat("x", n)}
	}
	w.lists[5] = []string{"kabel"}
	for _, word := range []string{"kabel", "allee", "bomen", "leken", "fiets"} {
		w.valid[5][word] = struct{}{}
	}
	return w
}

func TestGuessing(t *testing.T) {
	w := smallWords()
	var p Player

	if err := p.guess(w, 1, 5, "qqqqq"); !errors.Is(err, errNotAWord) {
		t.Fatalf("unknown word: %v", err)
	}
	if len(p.Guesses[5]) != 0 {
		t.Fatal("an unknown word used up a guess")
	}

	p.HardMode = true
	if err := p.guess(w, 1, 5, "bomen"); err != nil {
		t.Fatal(err)
	}
	if err := p.guess(w, 1, 5, "fiets"); !errors.Is(err, errHardMode) {
		t.Fatalf("hard mode should want the b back: %v", err)
	}
	if err := p.guess(w, 1, 5, "kabel"); err != nil {
		t.Fatal(err)
	}
	if got := p.Results[5][1]; got != 2 {
		t.Fatalf("result = %d, want 2", got)
	}
	if err := p.guess(w, 1, 5, "kabel"); !errors.Is(err, errGameOver) {
		t.Fatalf("guessing after winning: %v", err)
	}

	p.HardMode = false
	for range maxGuesses(5) { // the next day, all wrong
		if err := p.guess(w, 2, 5, "fiets"); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.Results[5][2]; got != -1 {
		t.Fatalf("result = %d, want -1", got)
	}
}

func TestStoreMergesTwoTerminals(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := smallWords()
	one, two := &Profile{store: store, id: "a"}, &Profile{store: store, id: "a"}
	for _, step := range []struct {
		profile *Profile
		word    string
	}{{one, "bomen"}, {two, "leken"}, {one, "kabel"}} {
		if err := step.profile.update(func(p *Player) error { return p.guess(w, 1, 5, step.word) }); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := store.load("a")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(saved.Guesses[5], " "); got != "bomen leken kabel" {
		t.Fatalf("saved guesses: %q", got)
	}
}

func TestShareText(t *testing.T) {
	p := Player{GameID: 1811, Guesses: map[int][]string{5: {"bomen", "kabel"}}}
	want := "woordje.be #1811 x 5 ▪️ 💡 2/6 ▪️ 🎳 3 ▪️ 🕑 42s\n\n🟨⬛️⬛️🟩⬛️\n🟩🟩🟩🟩🟩"
	if got := shareText(&p, "kabel", 3, 42*time.Second); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Every screen has to fit, whatever the length of the word or the window.
func TestViewFits(t *testing.T) {
	words := testWords(t)
	for _, size := range [][2]int{{minWidth, minHeight}, {80, 24}, {100, 40}, {215, 58}, {maxWidth, maxHeight}, {10, 5}, {1, 1}} {
		for n := minLength; n <= maxLength; n++ {
			t.Run(fmt.Sprintf("%v/%d", size, n), func(t *testing.T) {
				t.Parallel()
				for _, plain := range []bool{false, true} {
					m := newModel(words, &Profile{}, time.Now)
					m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					m.plain = plain
					m.printed = -1
					m.online = func() int { return maxSessions }
					m.visitor = 12_345_678
					m.now = func() time.Time { return nextGameAt(gameIDAt(time.Now())).Add(-23*time.Hour - 59*time.Minute) }
					m.profile.HardMode = true // the longest result to share
					m.setLength(n)
					for _, s := range []screen{screenMenu, screenGame, screenHelp, screenStats, screenShare} {
						m.screen = s
						checkFits(t, m, size)
					}
					m.screen = screenGame
					for !m.isOver() {
						m.revealed = n // guesses are ignored while letters turn over
						m.profile.HardMode = false
						m.input = words.lists[n][len(m.guesses())]
						m.submit()
						m.revealed = 1
						checkFits(t, m, size)
					}
					m.revealed = n
					checkFits(t, m, size)
					m.profile.HardMode = true
					m.screen = screenShare
					checkFits(t, m, size)
				}
			})
		}
	}
}

// The bars go all the way to the edges.
func TestFillsTheWindow(t *testing.T) {
	for _, size := range [][2]int{{minWidth, minHeight}, {80, 24}, {150, 45}, {237, 67}} {
		m := newModel(smallWords(), &Profile{}, time.Now)
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.printed = -1
		for _, s := range []screen{screenMenu, screenGame, screenHelp, screenStats, screenShare} {
			m.screen = s
			lines := strings.Split(ansi.Strip(m.View().Content), "\n")
			if len(lines) != size[1] {
				t.Errorf("screen %d in %v: %d lines", s, size, len(lines))
			}
			top, bottom := lines[0], lines[len(lines)-1]
			if lipgloss.Width(top) != size[0] || !strings.Contains(top, "WOORDJE") || !strings.HasSuffix(top, "1 online ") {
				t.Errorf("screen %d in %v: top bar %q", s, size, top)
			}
			if lipgloss.Width(bottom) != size[0] || !m.isNarrow() && !strings.Contains(bottom, "^C stoppen") {
				t.Errorf("screen %d in %v: bottom bar %q", s, size, bottom)
			}
		}
	}
}

func TestLettersForBigTiles(t *testing.T) {
	for letter := byte('A'); letter <= 'Z'; letter++ {
		for scale := 1; scale <= 2; scale++ {
			lines := bigLetter(letter, scale)
			if len(lines) != 3*scale {
				t.Fatalf("%c: %d lines", letter, len(lines))
			}
			for _, line := range lines {
				if lipgloss.Width(line) != 5*scale {
					t.Fatalf("%c: line %q", letter, line)
				}
			}
		}
	}
}

func checkFits(t *testing.T, m *model, size [2]int) {
	t.Helper()
	if size[0] < minWidth || size[1] < minHeight {
		m.View() // only shouldn't crash
		return
	}
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > size[1] {
		t.Fatalf("screen %d, %d letters: %d lines in a window of %v", m.screen, m.length, len(lines), size)
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > size[0] {
			t.Fatalf("screen %d, %d letters: line of %d in a window of %v:\n%s", m.screen, m.length, w, size, line)
		}
	}
}

func TestMenuShowsWhatYouPlayed(t *testing.T) {
	m := newModel(smallWords(), &Profile{}, time.Now)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.printed = -1
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "nog niets gespeeld") {
		t.Fatalf("new player's menu:\n%s", got)
	}
	m.setLength(5)
	m.input = "kabel"
	m.submit()
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "vandaag: 5√") {
		t.Fatalf("menu after winning:\n%s", got)
	}
}
