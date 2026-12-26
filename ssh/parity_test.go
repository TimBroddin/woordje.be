package main

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os/exec"
	"slices"
	"testing"
	"time"
)

// The terminal must show the same word, colours and statistics as the website.
// This runs the website's own code next to ours.
const parityScript = `
import { readFileSync } from "node:fs";
const load = async (file) => import("data:text/javascript," + encodeURIComponent(
  readFileSync(file, "utf8").replace(/^import .*$/gm, "")));
const { scoreGuess } = await load("../lib/score.js");
const { getTodaysGameId } = await load("../lib/gameId.js");
const { calculateStreak, calculateStatistics } = await load("../lib/helpers.js");

const input = JSON.parse(readFileSync(0, "utf8"));
const RealDate = Date;
const gameIds = input.times.map((ms) => {
  globalThis.Date = class extends RealDate {
    constructor(...args) { super(...(args.length ? args : [ms])); }
  };
  return getTodaysGameId();
});
globalThis.Date = RealDate;
const rank = { bad: 0, off: 1, good: 2 };
console.log(JSON.stringify({
  gameIds,
  scores: input.pairs.map(([word, guess]) => scoreGuess(word, guess).map((l) => rank[l.score])),
  stats: input.results.map((r) => ({
    streak: calculateStreak({ 5: r }, 5, input.gameId),
    ...calculateStatistics({ 5: r }, 5, input.gameId),
  })),
}));`

func TestSameAsWebsite(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	words := testWords(t)

	const gameID = 1500
	var input struct {
		GameID  int           `json:"gameId"`
		Times   []int64       `json:"times"`
		Pairs   [][2]string   `json:"pairs"`
		Results []map[int]int `json:"results"`
	}
	input.GameID = gameID
	for _, s := range []string{
		"2026-01-15T22:59:59Z", "2026-01-15T23:00:00Z", // midnight in winter
		"2026-07-15T21:59:59Z", "2026-07-15T22:00:00Z", "2026-07-15T23:00:00Z", // and in summer
		"2028-02-29T12:00:00Z",
	} {
		at, _ := time.Parse(time.RFC3339, s)
		input.Times = append(input.Times, at.UnixMilli())
	}
	for range 5000 {
		n := minLength + rand.IntN(maxLength-minLength+1)
		list := words.lists[n]
		input.Pairs = append(input.Pairs, [2]string{list[rand.IntN(len(list))], list[rand.IntN(len(list))]})
	}
	input.Pairs = append(input.Pairs, [2]string{"kabel", "allee"}, [2]string{"allee", "kabel"})
	for range 50 {
		results := map[int]int{}
		for id := 10; id <= gameID; id++ {
			if rand.IntN(3) > 0 { // some days are skipped
				results[id] = []int{1, 2, 3, 4, 5, 6, 3, 4, 5, -1}[rand.IntN(10)]
			}
		}
		input.Results = append(input.Results, results)
	}

	raw, _ := json.Marshal(input)
	cmd := exec.Command(node, "--input-type=module", "-e", parityScript)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("%v: %s", err, exit.Stderr)
		}
		t.Fatal(err)
	}
	var want struct {
		GameIDs []int
		Scores  [][]int
		Stats   []struct{ Streak, Wins, Lost, BiggestStreak int }
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}

	for i, ms := range input.Times {
		if got := gameIDAt(time.UnixMilli(ms)); got != want.GameIDs[i] {
			t.Errorf("game at %v = %d, website says %d", time.UnixMilli(ms).UTC(), got, want.GameIDs[i])
		}
	}
	for i, pair := range input.Pairs {
		var got []int
		for _, s := range scoreGuess(pair[0], pair[1]) {
			got = append(got, int(s))
		}
		if !slices.Equal(got, want.Scores[i]) {
			t.Fatalf("score(%s, %s) = %v, website says %v", pair[0], pair[1], got, want.Scores[i])
		}
	}
	for i, results := range input.Results {
		p := Player{Results: map[int]map[int]int{5: results}}
		got, w := p.stats(5, gameID), want.Stats[i]
		if got.Streak != w.Streak || got.Won != w.Wins || got.Lost != w.Lost || got.LongestStreak != w.BiggestStreak {
			t.Fatalf("stats = %+v, website says %+v", got, w)
		}
	}
}
