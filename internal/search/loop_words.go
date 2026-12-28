package search

import (
	"compress/gzip"
	_ "embed"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"findaso/internal/apple"
)

// The dictionaries are only expanded on first use of the relevant script.
// Keep a sorted offset index over a single text buffer, not a map per word.
//
//go:embed worddata/cjdict.txt.gz
var cjData string

//go:embed worddata/thaidict.txt.gz
var thaiData string

var (
	cjWords   = sync.OnceValue(func() *loopDictionary { return readLoopDictionary(cjData) })
	thaiWords = sync.OnceValue(func() *loopDictionary { return readLoopDictionary(thaiData) })
)

type loopDictionary struct {
	text    string
	starts  []uint32
	longest int
}

func readLoopDictionary(data string) *loopDictionary {
	z, err := gzip.NewReader(strings.NewReader(data))
	if err != nil {
		panic(err)
	}
	defer z.Close()
	var buf strings.Builder
	if _, err = io.Copy(&buf, z); err != nil {
		panic(err)
	}
	d := &loopDictionary{text: strings.TrimPrefix(buf.String(), "\ufeff")}
	d.starts = make([]uint32, 0, strings.Count(d.text, "\n")+1)
	offset := 0
	for raw := range strings.Lines(d.text) {
		at := offset
		offset += len(raw)
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		d.starts = append(d.starts, uint32(at))
		word, _, _ := strings.Cut(line, "\t")
		d.longest = max(d.longest, utf8.RuneCountInString(word))
	}
	// Thai collation can differ from UTF-8 byte order.
	if !slices.IsSortedFunc(d.starts, d.compare) {
		slices.SortFunc(d.starts, d.compare)
	}
	return d
}

func (d *loopDictionary) entry(n uint32) (string, string) {
	line, _, _ := strings.Cut(d.text[n:], "\n")
	w, c, _ := strings.Cut(strings.TrimSpace(line), "\t")
	return w, c
}

func (d *loopDictionary) compare(a, b uint32) int {
	x, _ := d.entry(a)
	y, _ := d.entry(b)
	return strings.Compare(x, y)
}

func (d *loopDictionary) cost(s string) int {
	i := sort.Search(len(d.starts), func(i int) bool { w, _ := d.entry(d.starts[i]); return w >= s })
	if i == len(d.starts) {
		return 0
	}
	w, c := d.entry(d.starts[i])
	if w != s {
		return 0
	}
	if c == "" {
		return 1 // Thai: minimize the number of known words.
	}
	n, _ := strconv.Atoi(c)
	return max(1, n)
}

// Minimum-cost path over dictionary words. Coalesce consecutive unknown
// characters so an unseen brand does not turn into dozens of single letters.
func (d *loopDictionary) split(s string) []string {
	var pos []int
	for i := range s {
		pos = append(pos, i)
	}
	n := len(pos)
	pos = append(pos, len(s))
	type path struct {
		cost, next int
		unknown    bool
	}
	best := make([]path, n+1)
	for i := n - 1; i >= 0; i-- {
		best[i] = path{best[i+1].cost + 300, i + 1, true}
		for j := min(n, i+d.longest); j > i; j-- {
			if j < n {
				r, _ := utf8.DecodeRuneInString(s[pos[j]:])
				if unicode.IsMark(r) {
					continue
				}
			}
			c := d.cost(s[pos[i]:pos[j]])
			if c > 0 && best[j].cost+c < best[i].cost {
				best[i] = path{best[j].cost + c, j, false}
			}
		}
	}
	var words []string
	for i := 0; i < n; {
		j := best[i].next
		if best[i].unknown {
			for j < n && best[j].unknown {
				j = best[j].next
			}
		}
		words = append(words, s[pos[i]:pos[j]])
		i = j
	}
	return words
}

func loopScript(r rune, locale string) int {
	if r < 128 {
		return 0
	}
	switch locale {
	case "ja", "zh-Hans", "zh-Hant":
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r == 'ー' || r == '々' {
			return 1
		}
	case "th":
		if unicode.In(r, unicode.Thai) && !unicode.IsDigit(r) {
			return 2
		}
	}
	return 0
}

// Return separate runs for punctuation and line boundaries. Fields are
// tokenized independently. No stop words, punctuation variants or AI calls.
func loopRuns(text, locale string) [][]string {
	text = apple.LowerKeyword(text, locale)
	var runs [][]string
	var words []string
	start, script := -1, 0
	flush := func(end int) {
		if start < 0 {
			return
		}
		s := text[start:end]
		switch script {
		case 1:
			words = append(words, cjWords().split(s)...)
		case 2:
			words = append(words, thaiWords().split(s)...)
		default:
			words = append(words, s)
		}
		start = -1
	}
	boundary := func() {
		if len(words) > 0 {
			runs = append(runs, words)
			words = nil
		}
	}
	for i, r := range text {
		if wordBreak(r) {
			flush(i)
			if !unicode.IsSpace(r) || strings.ContainsRune("\r\n\u2028\u2029", r) {
				boundary()
			}
			continue
		}
		if unicode.IsMark(r) {
			continue
		}
		sc := loopScript(r, locale)
		if start >= 0 && sc != script {
			flush(i)
		}
		if start < 0 {
			start, script = i, sc
		}
	}
	flush(len(text))
	boundary()
	return runs
}
