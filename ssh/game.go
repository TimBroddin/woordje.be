package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// The rules in this file mirror the website so that both show the same word
// and the same colours: lib/gameId.js, lib/score.js, lib/data/solution.js and
// lib/helpers.js. parity_test.go checks them against the JavaScript.

const (
	minLength = 3
	maxLength = 10
)

type Score uint8

const (
	Bad Score = iota
	Off
	Good
)

const day = 24 * time.Hour

var firstGame = time.Date(2022, time.January, 9, 0, 0, 0, 0, time.FixedZone("CET", 3600))

func gameIDAt(t time.Time) int { return int(t.Sub(firstGame) / day) }

func nextGameAt(gameID int) time.Time { return firstGame.Add(time.Duration(gameID+1) * day) }

// maxGuesses is also the height of the board.
func maxGuesses(length int) int { return length + 1 }

type Words struct {
	lists map[int][]string
	valid map[int]map[string]struct{}
}

func loadWords(path string) (*Words, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	w := &Words{valid: map[int]map[string]struct{}{}}
	if err := json.Unmarshal(raw, &w.lists); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for n := minLength; n <= maxLength; n++ {
		if len(w.lists[n]) == 0 {
			return nil, fmt.Errorf("%s: no words of %d letters", path, n)
		}
		w.valid[n] = make(map[string]struct{}, len(w.lists[n]))
		for _, word := range w.lists[n] {
			w.valid[n][word] = struct{}{}
		}
	}
	return w, nil
}

func (w *Words) solution(gameID, length int) string {
	list := w.lists[length]
	return list[gameID%len(list)]
}

func (w *Words) isValid(word string) bool {
	_, ok := w.valid[len(word)][word]
	return ok
}

// scoreGuess expects two lowercase a-z words of the same length.
func scoreGuess(word, guess string) []Score {
	scores := make([]Score, len(guess))
	var left [256]int

	for i := range len(guess) {
		if guess[i] == word[i] {
			scores[i] = Good
		} else {
			left[word[i]]++
		}
	}
	for i := range len(guess) {
		if scores[i] != Good && left[guess[i]] > 0 {
			scores[i] = Off
			left[guess[i]]--
		}
	}
	return scores
}

var (
	errNotAWord = errors.New("Ongeldig woord")
	errHardMode = errors.New("Je moet alle letters die je al hebt geraden gebruiken")
	errGameOver = errors.New("Je hebt dit woord al gespeeld")
)

// Player is everything we remember about someone. Guesses are only kept for
// the current game; Results hold the number of guesses per finished game, or
// -1 when the word wasn't found.
type Player struct {
	GameID       int                 `json:"gameId"`
	Guesses      map[int][]string    `json:"guesses,omitempty"` // word length → words
	Results      map[int]map[int]int `json:"results,omitempty"` // word length → game → tries
	WordLength   int                 `json:"wordLength,omitempty"`
	HardMode     bool                `json:"hardMode,omitempty"`
	HighContrast bool                `json:"highContrast,omitempty"`
	SeenHelp     bool                `json:"seenHelp,omitempty"`
}

// startDay drops yesterday's guesses.
func (p *Player) startDay(gameID int) {
	if p.GameID != gameID {
		p.GameID = gameID
		p.Guesses = nil
	}
}

func (p *Player) guess(w *Words, gameID, length int, word string) error {
	p.startDay(gameID)
	solution := w.solution(gameID, length)
	guesses := p.Guesses[length]

	if isOver(guesses, solution) {
		return errGameOver
	}
	if len(word) != length || !w.isValid(word) {
		return errNotAWord
	}
	if p.HardMode {
		for _, g := range guesses {
			for i, s := range scoreGuess(solution, g) {
				if s != Bad && !strings.Contains(word, g[i:i+1]) {
					return errHardMode
				}
			}
		}
	}

	guesses = append(guesses, word)
	if p.Guesses == nil {
		p.Guesses = map[int][]string{}
	}
	p.Guesses[length] = guesses

	if isOver(guesses, solution) {
		if p.Results == nil {
			p.Results = map[int]map[int]int{}
		}
		if p.Results[length] == nil {
			p.Results[length] = map[int]int{}
		}
		tries := len(guesses)
		if word != solution {
			tries = -1
		}
		p.Results[length][gameID] = tries
	}
	return nil
}

func isWon(guesses []string, solution string) bool {
	return len(guesses) > 0 && guesses[len(guesses)-1] == solution
}

func isOver(guesses []string, solution string) bool {
	return isWon(guesses, solution) || len(guesses) >= maxGuesses(len(solution))
}

type Stats struct {
	Won, Lost     int
	Distribution  map[int]int // tries → games, -1 for lost games
	Streak        int         // current
	LongestStreak int
}

// stats works like the website: days you skipped don't break a streak.
func (p *Player) stats(length, gameID int) Stats {
	st := Stats{Distribution: map[int]int{}}
	results := p.Results[length]
	for id := range gameID + 1 {
		tries, played := results[id]
		if !played {
			continue
		}
		st.Distribution[tries]++
		if tries > 0 {
			st.Won++
			st.Streak++
			st.LongestStreak = max(st.LongestStreak, st.Streak)
		} else {
			st.Lost++
			st.Streak = 0
		}
	}
	return st
}

// shareText is the same text the website copies to the clipboard.
func shareText(p *Player, solution string, streak int, elapsed time.Duration) string {
	length := len(solution)
	guesses := p.Guesses[length]
	won := isWon(guesses, solution)

	parts := []string{fmt.Sprintf("woordje.be #%d x %d", p.GameID, length)}
	if p.HardMode {
		parts = append(parts, "💀 Extra moeilijk")
	}
	tries := "X"
	if won {
		tries = fmt.Sprint(len(guesses))
	}
	parts = append(parts, fmt.Sprintf("💡 %s/%d", tries, maxGuesses(length)))
	if streak > 1 {
		parts = append(parts, fmt.Sprintf("🎳 %d", streak))
	}
	if won && elapsed > 0 {
		parts = append(parts, fmt.Sprintf("🕑 %ds", int(elapsed.Round(time.Second).Seconds())))
	}

	var b strings.Builder
	b.WriteString(strings.Join(parts, " ▪️ "))
	b.WriteString("\n")
	for _, g := range guesses {
		b.WriteString("\n")
		for _, s := range scoreGuess(solution, g) {
			b.WriteString([]string{"⬛️", "🟨", "🟩"}[s])
		}
	}
	return b.String()
}
