package search

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"findaso/internal/apple"
)

const loopChars = 30

// LoopInput is one frozen storefront and locale. Zeros contains only exact,
// confirmed empty searches still in force. This offline step never infers
// search outcomes from popularity or missing data.
type LoopInput struct {
	Country string         `json:"country"`
	Locale  string         `json:"locale"`
	Apps    []LoopApp      `json:"apps"`
	Zeros   []string       `json:"zeros,omitempty"`
	Scores  map[string]int `json:"scores,omitempty"`
}

type loopTokens [3][][]string

type LoopApp struct {
	stored      *loopTokens
	ID          int64  `json:"track_id"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	Description string `json:"description"`
}

type LoopOrigin struct {
	App      int64  `json:"track_id"`
	Field    string `json:"field"`
	Position int    `json:"position"`
}

type LoopCandidate struct {
	Term    string       `json:"term"`
	Words   []string     `json:"words"`
	Source  string       `json:"source"`
	Support int          `json:"support"`
	Apps    []int64      `json:"apps"`
	Origins []LoopOrigin `json:"origins,omitempty"`
	Score   *int         `json:"score,omitempty"`
	Zero    bool         `json:"zero,omitempty"`
}

type LoopBatch struct {
	Country    string          `json:"country"`
	Locale     string          `json:"locale"`
	Vocabulary int             `json:"vocabulary"`
	Candidates []LoopCandidate `json:"candidates"`
	Inspected  int             `json:"inspected"`
	PrunedZero int             `json:"pruned_zero"`
	TooLong    int             `json:"too_long"`
	Disjoint   int             `json:"disjoint"`
	Cursor     string          `json:"cursor,omitempty"`
	Done       bool            `json:"done"`
}

type loopWord struct {
	text, key string
	chars     int
	dense     bool
	apps      []int64
}

type loopRun struct {
	app           int64
	field, offset int
	ids           []int
}

// LoopGenerator indexes source text and one length of contiguous spans.
// The Cartesian product never lives in memory. One generator per worker.
type LoopGenerator struct {
	country, locale      string
	fingerprint          [32]byte
	vocab                []loopWord
	runs                 []loopRun
	zeros                map[string]bool
	scores               map[string]int
	boosted              map[string]bool
	hasLow               bool
	maxSupport, maxWords int
	indexed              int
	spans                []loopSpan
	natural              map[string]bool
	alternate            map[string]int // present only for ambiguous dense-script vocabularies
	needsSpelling        bool
	singleAppWords       map[int64][]int
	changed              map[int64]bool
}

var loopFields = [...]string{"title", "subtitle", "description"}

func NewLoopGenerator(in LoopInput) (*LoopGenerator, error) {
	q, err := (apple.Query{Country: in.Country, Locale: in.Locale, Term: "preview"}).Resolve()
	if err != nil {
		return nil, err
	}
	if len(in.Apps) == 0 {
		return nil, errors.New("loop preview requires at least one app")
	}
	in.Country, in.Locale = q.Country, q.Locale
	in.Apps = slices.Clone(in.Apps)
	slices.SortFunc(in.Apps, func(a, b LoopApp) int { return cmp.Compare(a.ID, b.ID) })
	g := &LoopGenerator{country: q.Country, locale: q.Locale, zeros: map[string]bool{}, scores: map[string]int{}, boosted: map[string]bool{}}
	key := func(s string) string { return apple.KeywordKey(apple.LowerKeyword(s, q.Locale)) }
	for _, s := range in.Zeros {
		k := key(s)
		if k == "" || !utf8.ValidString(s) {
			return nil, errors.New("invalid empty search")
		}
		g.zeros[k] = true
	}
	for term, score := range in.Scores {
		k := key(term)
		if k == "" || !utf8.ValidString(term) || score < 0 || score > 100 {
			return nil, errors.New("invalid popularity")
		}
		if old, ok := g.scores[k]; ok && old != score {
			return nil, errors.New("conflicting popularity for same keyword")
		}
		g.scores[k] = score
		if score == 5 {
			g.hasLow = true
		}
		// Apply the same normalization to the tier and the prefix index.
		// Bound the index by the longest possible folded key, even on noisy input.
		if score > 5 && len(k) <= 4*3*loopChars {
			for i := range k {
				if i != 0 {
					g.boosted[k[:i]] = true
				}
			}
			g.boosted[k] = true
		}
	}
	ids := map[string]int{}
	for n, app := range in.Apps {
		if app.ID <= 0 || (n > 0 && in.Apps[n-1].ID == app.ID) {
			return nil, errors.New("expected distinct positive track_id values")
		}
		for field, text := range []string{app.Title, app.Subtitle, app.Description} {
			if !utf8.ValidString(text) {
				return nil, errors.New("invalid UTF-8 app metadata")
			}
			pos := 0
			var runs [][]string
			if app.stored != nil {
				runs = app.stored[field]
			} else {
				runs = loopRuns(text, q.Locale)
			}
			for _, run := range runs {
				src := loopRun{app: app.ID, field: field, offset: pos}
				for _, s := range run {
					pos++
					chars := utf8.RuneCountInString(s)
					if chars > loopChars {
						// An unusable word is still a boundary, not a bridge.
						if len(src.ids) > 0 {
							g.runs = append(g.runs, src)
						}
						src.ids = nil
						src.offset = pos
						continue
					}
					k := apple.KeywordKey(s)
					id, ok := ids[k]
					if !ok {
						id = len(g.vocab)
						ids[k] = id
						r, _ := utf8.DecodeRuneInString(s)
						dense := loopScript(r, q.Locale) != 0
						g.vocab = append(g.vocab, loopWord{text: s, key: k, chars: chars, dense: dense})
					}
					w := &g.vocab[id]
					if len(w.apps) == 0 || w.apps[len(w.apps)-1] != app.ID {
						w.apps = append(w.apps, app.ID)
					}
					g.maxSupport = max(g.maxSupport, len(w.apps))
					src.ids = append(src.ids, id)
				}
				if len(src.ids) > 0 {
					g.runs = append(g.runs, src)
				}
			}
		}
	}
	// Re-number words in a stable order, independent of source ordering.
	slices.SortFunc(g.vocab, func(a, b loopWord) int { return strings.Compare(a.key, b.key) })
	order := make([]int, len(ids))
	spaced, dense := loopChars+1, loopChars+1
	for i, w := range g.vocab {
		order[ids[w.key]] = i
		if w.dense {
			dense = min(dense, w.chars)
		} else {
			spaced = min(spaced, w.chars)
		}
		g.needsSpelling = g.needsSpelling || w.key != w.text
		if i > 0 && w.dense && g.vocab[i-1].dense && strings.HasPrefix(w.key, g.vocab[i-1].key) {
			g.alternate = ids
		}
	}
	// Track the shortest possible rendering ending in each script. Only
	// adjacent spaced words pay a separator, including in mixed text.
	for a, b := spaced, dense; min(a, b) <= loopChars; {
		g.maxWords++
		a, b = min(a+1, b)+spaced, min(a, b)+dense
	}
	// A word unique to one app constrains the entire suffix. Keep the
	// sorted word IDs for these apps only, so sparse inputs can skip gaps.
	if len(in.Apps) > 1 {
		g.singleAppWords = map[int64][]int{}
		for _, w := range g.vocab {
			if len(w.apps) == 1 {
				g.singleAppWords[w.apps[0]] = nil
			}
		}
		for id, w := range g.vocab {
			for _, app := range w.apps {
				if _, ok := g.singleAppWords[app]; ok {
					g.singleAppWords[app] = append(g.singleAppWords[app], id)
				}
			}
		}
	}
	for _, r := range g.runs {
		for i, id := range r.ids {
			r.ids[i] = order[id]
		}
	}
	if g.alternate != nil {
		for i, w := range g.vocab {
			g.alternate[w.key] = i
		}
	}
	h := sha256.New()
	h.Write([]byte("loop-v1\n"))
	if err := json.NewEncoder(h).Encode(in); err != nil {
		return nil, err
	}
	for _, app := range in.Apps {
		if app.stored != nil {
			if err := json.NewEncoder(h).Encode(app.stored); err != nil {
				return nil, err
			}
		}
	}
	h.Sum(g.fingerprint[:0])
	return g, nil
}

// A bounded stack stores the next child to visit at each depth. An earlier
// child cannot gain supporting apps when more words are appended.
type loopCursor struct {
	Depth   int   `json:"n"`
	Offset  int   `json:"i"`
	Support int   `json:"s"`
	Lower   int   `json:"l"`
	Pass    int   `json:"p"`
	Path    []int `json:"d"`
	Extend  bool  `json:"e"`
}

func (g *LoopGenerator) checkpoint(c loopCursor) string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(append(g.fingerprint[:], b...))
	return base64.RawURLEncoding.EncodeToString(append(b, sum[:]...))
}

func (g *LoopGenerator) resume(token string) (loopCursor, error) {
	c := loopCursor{Depth: 1}
	if token == "" {
		return c, nil
	}
	bad := errors.New("invalid loop cursor or changed input")
	if len(token) > 1024 {
		return c, bad
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(data) <= 32 {
		return c, bad
	}
	if json.Unmarshal(data[:len(data)-32], &c) != nil || c.Depth < 1 || c.Depth > g.maxWords ||
		c.Offset < 0 || c.Support < 0 || c.Support > g.maxSupport || c.Lower < 0 || c.Lower > c.Support ||
		c.Pass < 0 || c.Pass > 2 || len(c.Path) > c.Depth || g.checkpoint(c) != token {
		return c, bad
	}
	for _, id := range c.Path {
		if id < 0 || id >= len(g.vocab) {
			return c, bad
		}
	}
	return c, nil
}

// Next spends at most 'steps' span or prefix visits. The elapsed time is a
// cooperative deadline, checked between visits. Snapshot indexing is separate.
func (g *LoopGenerator) Next(ctx context.Context, token string, limit, steps int, budget time.Duration) (LoopBatch, error) {
	return g.next(ctx, token, limit, steps, budget, false)
}

// A persisted round needs a barrier between word counts. The offline
// preview can cross that boundary because its outcomes are already fixed.
func (g *LoopGenerator) next(ctx context.Context, token string, limit, steps int, budget time.Duration, oneDepth bool) (LoopBatch, error) {
	b := LoopBatch{Country: g.country, Locale: g.locale, Vocabulary: len(g.vocab)}
	if limit < 1 || limit > 500 || steps < 1 || budget <= 0 {
		return b, errors.New("expected batch 1..500 and positive step/time budgets")
	}
	c, err := g.resume(token)
	if err != nil {
		return b, err
	}
	b.Candidates = make([]LoopCandidate, 0, min(limit, steps))
	until := time.Now().Add(budget)
	for c.Depth <= g.maxWords {
		if err := ctx.Err(); err != nil {
			return LoopBatch{}, err
		}
		if b.Inspected >= steps || len(b.Candidates) >= limit || b.Inspected > 0 && time.Now().After(until) {
			b.Cursor = g.checkpoint(c)
			return b, nil
		}
		g.indexSpans(c.Depth)
		if c.Offset < len(g.spans) {
			s := &g.spans[c.Offset]
			c.Offset++
			b.Inspected++
			g.add(&b, &c, s.key, s.ids, g.appsFor(s.ids), s)
			continue
		}
		if c.Depth > 1 {
			if c.Support == 0 {
				c.startPass(g.maxSupport, g)
			}
			if len(c.Path) > 0 {
				b.Inspected++
				g.visit(&b, &c)
				continue
			}
			if c.Pass == 0 || (c.Pass == 1 && g.hasLow) {
				c.Pass++
				c.Path = []int{0}
				continue
			}
			if c.Lower > 0 {
				c.startPass(c.Lower, g)
				continue
			}
		}
		if !c.Extend {
			break
		}
		c = loopCursor{Depth: c.Depth + 1}
		if oneDepth && c.Depth <= g.maxWords {
			b.Cursor = g.checkpoint(c)
			return b, nil
		}
	}
	b.Done = true
	return b, nil
}

func (c *loopCursor) startPass(support int, g *LoopGenerator) {
	c.Support, c.Lower, c.Pass = support, 0, 1
	if len(g.boosted) > 0 {
		c.Pass = 0
	}
	c.Path = []int{0}
}

func (c *loopCursor) advance(n int) {
	for len(c.Path) > 0 {
		i := len(c.Path) - 1
		c.Path[i]++
		if c.Path[i] < n {
			return
		}
		c.Path = c.Path[:i]
	}
}
