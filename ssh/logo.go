package main

import (
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
)

// The logo is drawn in pixels: two on top of each other fit in one character
// with half blocks. Rows are separated by slashes.
var bigFont = map[rune]string{
	'W': "##....##/##....##/##....##/##....##/##.##.##/##.##.##/##.##.##/########/.######./.##..##.",
	'O': ".######./########/##....##/##....##/##....##/##....##/##....##/##....##/########/.######.",
	'R': "#######./########/##....##/##....##/#######./######../##..##../##...##./##....##/##....##",
	'D': "######../#######./##...###/##....##/##....##/##....##/##....##/##...###/#######./######..",
	'J': "..####/..####/....##/....##/....##/....##/##..##/##..##/######/.####.",
	'E': "########/########/##....../##....../######../######../##....../##....../########/########",
}

var smallFont = map[rune]string{
	'W': "#...#/#...#/#.#.#/#.#.#/##.##/#...#",
	'O': ".##./#..#/#..#/#..#/#..#/.##.",
	'R': "###./#..#/#..#/###./#.#./#..#",
	'D': "###./#..#/#..#/#..#/#..#/###.",
	'J': "...#/...#/...#/...#/#..#/.##.",
	'E': "####/#.../###./#.../#.../####",
}

// Letters for the biggest tiles
var tileFont = map[byte]string{
	'A': ".###./#...#/#...#/#####/#...#/#...#",
	'B': "####./#...#/####./#...#/#...#/####.",
	'C': ".####/#..../#..../#..../#..../.####",
	'D': "####./#...#/#...#/#...#/#...#/####.",
	'E': "#####/#..../####./#..../#..../#####",
	'F': "#####/#..../####./#..../#..../#....",
	'G': ".####/#..../#..##/#...#/#...#/.####",
	'H': "#...#/#...#/#####/#...#/#...#/#...#",
	'I': ".###./..#../..#../..#../..#../.###.",
	'J': "..###/...#./...#./...#./#..#./.##..",
	'K': "#...#/#..#./###../#..#./#...#/#...#",
	'L': "#..../#..../#..../#..../#..../#####",
	'M': "#...#/##.##/#.#.#/#...#/#...#/#...#",
	'N': "#...#/##..#/#.#.#/#..##/#...#/#...#",
	'O': ".###./#...#/#...#/#...#/#...#/.###.",
	'P': "####./#...#/#...#/####./#..../#....",
	'Q': ".###./#...#/#...#/#.#.#/#..#./.##.#",
	'R': "####./#...#/#...#/####./#..#./#...#",
	'S': ".####/#..../.###./....#/....#/####.",
	'T': "#####/..#../..#../..#../..#../..#..",
	'U': "#...#/#...#/#...#/#...#/#...#/.###.",
	'V': "#...#/#...#/#...#/#...#/.#.#./..#..",
	'W': "#...#/#...#/#...#/#.#.#/##.##/#...#",
	'X': "#...#/.#.#./..#../..#../.#.#./#...#",
	'Y': "#...#/#...#/.#.#./..#../..#../..#..",
	'Z': "#####/...#./..#../.#.../#..../#####",
}

// halfBlocks: the pixel on top, then the one below it.
var halfBlocks = map[string]string{"..": " ", "#.": "▀", ".#": "▄", "##": "█"}

// bigLetter draws a letter of 5 by 3 characters, times scale.
func bigLetter(letter byte, scale int) []string {
	ink := enlarge(strings.Split(tileFont[letter], "/"), scale)
	lines := make([]string, len(ink)/2)
	for i := range lines {
		var line strings.Builder
		for x := range len(ink[0]) {
			line.WriteString(halfBlocks[ink[2*i][x:x+1]+ink[2*i+1][x:x+1]])
		}
		lines[i] = line.String()
	}
	return lines
}

func enlarge(ink []string, scale int) []string {
	var out []string
	for _, row := range ink {
		var wide strings.Builder
		for _, pixel := range row {
			wide.WriteString(strings.Repeat(string(pixel), scale))
		}
		for range scale {
			out = append(out, wide.String())
		}
	}
	return out
}

// logoKind: scale 0 is the small font, 1 the big one, and 2 and up are
// enlargements of that.
type logoKind struct {
	scale int
	plain bool
}

const (
	logoWidth = 63 // at scale 1
	maxLogo   = 3
)

var logos sync.Map // logoKind → string; the same for everyone, so drawn once

func logo(kind logoKind) string {
	if s, ok := logos.Load(kind); ok {
		return s.(string)
	}
	s := drawLogo(kind)
	logos.Store(kind, s)
	return s
}

func drawLogo(kind logoKind) string {
	// White hot at the top, down to the website's purple and deep blue
	font, gradient, shadow := bigFont, strings.Fields("231 231 225 219 213 207 171 135 99 63"), "238"
	if kind.scale == 0 {
		font, gradient, shadow = smallFont, strings.Fields("231 225 213 207 135 63"), ""
	}
	if kind.plain {
		gradient, shadow = strings.Fields("15 15 15 13 13 13 5 5 12 4"), ""
	}

	ink := make([]string, strings.Count(font['W'], "/")+1)
	for i, letter := range "WOORDJE" {
		for y, row := range strings.Split(font[letter], "/") {
			if i > 0 {
				ink[y] += "."
			}
			ink[y] += row
		}
	}

	scale := max(kind.scale, 1)
	ink = enlarge(ink, scale)
	height := len(ink)

	filled := func(x, y int) bool {
		return y >= 0 && y < height && x >= 0 && x < len(ink[0]) && ink[y][x] == '#'
	}
	pixel := func(x, y int) string {
		switch {
		case filled(x, y):
			return gradient[y/scale]
		case shadow != "" && filled(x-scale, y-scale):
			return shadow
		}
		return ""
	}

	var lines []string
	for y := 0; y < height+scale; y += 2 {
		var line strings.Builder
		for x := range len(ink[0]) + scale {
			top, bottom := pixel(x, y), pixel(x, y+1)
			st := lipgloss.NewStyle()
			switch {
			case top == "" && bottom == "":
				line.WriteByte(' ')
			case top == "":
				line.WriteString(st.Foreground(lipgloss.Color(bottom)).Render("▄"))
			case bottom == "":
				line.WriteString(st.Foreground(lipgloss.Color(top)).Render("▀"))
			default:
				line.WriteString(st.Foreground(lipgloss.Color(top)).Background(lipgloss.Color(bottom)).Render("▀"))
			}
		}
		if y < height || shadow != "" {
			lines = append(lines, line.String())
		}
	}
	return strings.Join(lines, "\n")
}
