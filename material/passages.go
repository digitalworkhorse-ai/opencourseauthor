package material

import (
	"slices"
	"strings"
	"unicode"
)

// Passage is a piece of a document that is handed to an assistant.
type Passage struct {
	File string // name without the folder
	Page int    // 0 if it is not known
	Text string
}

const passage = 2400 // letters, about one page

// Split cuts a page into passages, at the end of a line where possible.
func Split(file string, page Page) []Passage {
	var list []Passage
	text := page.Text
	for len(text) > passage {
		cut := strings.LastIndexByte(text[:passage], '\n')
		if cut < passage/2 {
			cut = strings.LastIndexByte(text[:passage], ' ')
		}
		if cut < passage/2 {
			cut = passage
			for cut > 0 && text[cut]&0xC0 == 0x80 { // inside a letter
				cut--
			}
		}
		list = append(list, Passage{file, page.Number, strings.TrimSpace(text[:cut])})
		text = strings.TrimSpace(text[cut:])
	}
	if text != "" {
		list = append(list, Passage{file, page.Number, text})
	}
	return list
}

// words returns the beginnings of all words with four letters or more, so that
// "Feuerlöscher" and "Feuerlöschers" are the same.
func words(text string) []string {
	list := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	short := list[:0]
	for _, word := range list {
		letters := []rune(word)
		if len(letters) < 4 {
			continue
		}
		if len(letters) > 7 {
			letters = letters[:7]
		}
		short = append(short, string(letters))
	}
	return short
}

// Choose returns passages of at most size letters in their old order. If not
// all fit, those that share the most rare words with the task come first, and
// then those that share them with the exercise.
func Choose(all []Passage, task, exercise string, size int) []Passage {
	total := 0
	for _, p := range all {
		total += len(p.Text)
	}
	if total <= size {
		return all
	}
	in := make([]map[string]bool, len(all))
	count := map[string]int{}
	for i, p := range all {
		in[i] = map[string]bool{}
		for _, word := range words(p.File + " " + p.Text) {
			if !in[i][word] {
				in[i][word] = true
				count[word]++
			}
		}
	}
	wanted := map[string]float64{}
	for _, word := range words(exercise) {
		wanted[word] = 0.2
	}
	for _, word := range words(task) {
		wanted[word] = 1
	}
	points := make([]float64, len(all))
	order := make([]int, len(all))
	for i := range all {
		order[i] = i
		for word, weight := range wanted {
			if in[i][word] {
				points[i] += weight * (1 - float64(count[word]-1)/float64(len(all)))
			}
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case points[a] > points[b]:
			return -1
		case points[a] < points[b]:
			return 1
		}
		return 0
	})
	var chosen []int
	for _, i := range order {
		if size -= len(all[i].Text); size < 0 {
			break
		}
		chosen = append(chosen, i)
	}
	slices.Sort(chosen)
	list := make([]Passage, len(chosen))
	for i, n := range chosen {
		list[i] = all[n]
	}
	return list
}
