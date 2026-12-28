package search

import (
	"cmp"
	"slices"
	"strings"

	"findaso/internal/apple"
)

type loopSpan struct {
	key            string
	ids            []int
	field, support int
	origins        []LoopOrigin
}

// Adjacent Latin words keep their space even in a Japanese storefront.
// A change of script is itself a word boundary, e.g. AI睡眠.
func (g *LoopGenerator) space(a, b int) bool {
	return !g.vocab[a].dense && !g.vocab[b].dense
}

func (g *LoopGenerator) fits(ids []int) bool {
	n := 0
	for i, id := range ids {
		n += g.vocab[id].chars
		if i > 0 && g.space(ids[i-1], id) {
			n++
		}
	}
	return n <= loopChars
}

func (g *LoopGenerator) render(ids []int, spelling bool) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 && g.space(ids[i-1], id) {
			b.WriteByte(' ')
		}
		w := &g.vocab[id]
		if spelling {
			b.WriteString(w.text)
		} else {
			b.WriteString(w.key)
		}
	}
	return b.String()
}

// Earlier prefixes were checked when descending the tree. A natural span
// can be visited directly and must check every contiguous subsequence.
func (g *LoopGenerator) blocked(ids []int, depth int, suffixOnly bool) bool {
	if len(g.zeros) == 0 {
		return false
	}
	for end := len(ids); end > 0; end-- {
		for start := 0; start < end; start++ {
			if end-start < depth && g.zeros[g.render(ids[start:end], false)] {
				return true
			}
		}
		if suffixOnly {
			break
		}
	}
	return false
}

func (g *LoopGenerator) indexSpans(depth int) {
	if g.indexed == depth {
		return
	}
	g.indexed = depth
	g.spans = nil
	index := map[string]int{}
	for _, r := range g.runs {
		for i := 0; i+depth <= len(r.ids); i++ {
			ids := r.ids[i : i+depth]
			if !g.fits(ids) || g.blocked(ids, depth, false) {
				continue
			}
			key := g.render(ids, false)
			at, ok := index[key]
			if !ok {
				at = len(g.spans)
				index[key] = at
				g.spans = append(g.spans, loopSpan{key: key, ids: ids, field: r.field})
			}
			s := &g.spans[at]
			if r.field < s.field {
				s.field, s.ids = r.field, ids
			}
			s.origins = append(s.origins, LoopOrigin{App: r.app, Field: loopFields[r.field], Position: r.offset + i})
		}
	}
	g.natural = make(map[string]bool, len(index))
	for i := range g.spans {
		s := &g.spans[i]
		g.natural[s.key] = true
		// Runs are already ordered by distinct positive app ids.
		var prev int64
		for _, o := range s.origins {
			if o.Field == loopFields[s.field] && o.App != prev {
				s.support++
				prev = o.App
			}
		}
	}
	slices.SortFunc(g.spans, func(a, b loopSpan) int {
		return cmp.Or(cmp.Compare(a.field, b.field), cmp.Compare(b.support, a.support), strings.Compare(a.key, b.key))
	})
}

// Intersect sorted app IDs, starting with the rarest word. A result is
// only copied when emitted, so a rejected prefix rarely needs an allocation.
func (g *LoopGenerator) appsFor(ids []int) []int64 {
	least := ids[0]
	for _, id := range ids[1:] {
		if len(g.vocab[id].apps) < len(g.vocab[least].apps) {
			least = id
		}
	}
	common := g.vocab[least].apps
	copied := false
	for _, id := range ids {
		if id == least {
			continue
		}
		other := g.vocab[id].apps
		n := 0
		for _, app := range common {
			if _, ok := slices.BinarySearch(other, app); !ok {
				continue
			}
			if copied {
				common[n] = app
			} else if common[n] != app {
				common = slices.Clone(common)
				common[n] = app
				copied = true
			}
			n++
		}
		common = common[:n]
		if n == 0 {
			break
		}
	}
	return common
}

func (g *LoopGenerator) tier(key string, ids []int) int {
	score, known := g.scores[key]
	switch {
	case score > 5:
		return 0
	case score == 5:
		return 2
	case !known && g.hasLow && g.scores[g.render(ids[:len(ids)-1], false)] == 5:
		return 2
	default:
		return 1
	}
}

func (g *LoopGenerator) add(b *LoopBatch, c *loopCursor, key string, ids []int, apps []int64, s *loopSpan) {
	if !g.zeros[key] {
		c.Extend = true
	}
	support := len(apps)
	if g.alternate != nil && len(ids) > 1 {
		var skip bool
		apps, skip = g.resolveSplits(key, ids, apps, s != nil)
		if skip {
			return
		}
	}
	if g.changed != nil && !slices.ContainsFunc(apps, func(id int64) bool { return g.changed[id] }) {
		return
	}
	item := LoopCandidate{Term: key, Words: make([]string, len(ids)), Source: "combination",
		Apps: slices.Clone(apps), Support: support, Zero: g.zeros[key]}
	if g.needsSpelling {
		item.Term = g.render(ids, true)
	}
	// A short word can still extend to a valid phrase. Keep it in the
	// vocabulary and advance the cursor, but never emit it on its own.
	if !apple.HasMinKeywordLength(item.Term) {
		return
	}
	for i, id := range ids {
		item.Words[i] = g.vocab[id].text
	}
	if s != nil {
		item.Source = loopFields[s.field]
		item.Support = s.support
		item.Origins = slices.Clone(s.origins)
	}
	if score, ok := g.scores[key]; ok {
		item.Score = &score
	}
	b.Candidates = append(b.Candidates, item)
}

// The first smaller intersection on each skipped branch contributes to the
// next support level. Never scan every integer between support levels.
func (g *LoopGenerator) visit(b *LoopBatch, c *loopCursor) {
	ids := c.Path
	if len(g.singleAppWords) > 0 && len(ids) > 1 {
		last := len(ids) - 1
		for _, id := range ids[:last] {
			if len(g.vocab[id].apps) != 1 {
				continue
			}
			options := g.singleAppWords[g.vocab[id].apps[0]]
			idx, _ := slices.BinarySearch(options, ids[last])
			if idx == len(options) {
				b.Disjoint += len(g.vocab) - ids[last]
				ids[last] = len(g.vocab) - 1
				c.advance(len(g.vocab))
				return
			}
			b.Disjoint += options[idx] - ids[last]
			ids[last] = options[idx]
			break
		}
	}
	if !g.fits(ids) {
		b.TooLong++
	} else if apps := g.appsFor(ids); len(apps) == 0 {
		b.Disjoint++
	} else if g.changed != nil && g.alternate == nil && !slices.ContainsFunc(apps, func(id int64) bool { return g.changed[id] }) {
		// No descendant can gain a newly changed supporting app.
	} else if len(apps) < c.Support {
		c.Lower = max(c.Lower, len(apps))
	} else if g.blocked(ids, c.Depth, true) {
		b.PrunedZero++
	} else if len(ids) < c.Depth {
		if c.Pass != 0 || g.boosted[g.render(ids, false)] {
			c.Path = append(c.Path, 0)
			return
		}
	} else if len(apps) == c.Support {
		key := g.render(ids, false)
		if !g.natural[key] && g.tier(key, ids) == c.Pass {
			g.add(b, c, key, ids, apps, nil)
		}
	}
	c.advance(len(g.vocab))
}

// Multiple token paths can spell the same query, e.g. 睡眠 and 睡 + 眠.
// Prefer a shorter viable split, then a natural span, then the sequence
// with the most supporting apps. Merge same-length sources for the query.
// Only inspect variants of this one rendered term. A global "seen" set would
// grow with the Cartesian product and would not survive a short checkpoint.
func (g *LoopGenerator) resolveSplits(key string, ids []int, apps []int64, natural bool) ([]int64, bool) {
	// Enumerate valid word boundaries for this key once. Minimum remaining
	// depth bounds the search even when many words share a prefix.
	type edge struct{ id, end int }
	edges := make([][]edge, len(key))
	need := make([]int, len(key)+1)
	for start := len(key) - 1; start >= 0; start-- {
		need[start] = loopChars + 1
		for end := start + 1; end <= len(key) && key[end-1] != ' '; end++ {
			id, ok := g.alternate[key[start:end]]
			if !ok {
				continue
			}
			next := end
			if next < len(key) && key[next] == ' ' {
				next++
			}
			if need[next] >= len(ids) {
				continue
			}
			edges[start] = append(edges[start], edge{id, next})
			need[start] = min(need[start], 1+need[next])
		}
	}
	var extra []int64
	var path [loopChars]int
	var earlier func(int, int) bool
	earlier = func(pos, depth int) bool {
		if depth+need[pos] > len(ids) {
			return false
		}
		if pos == len(key) {
			p := path[:depth]
			if depth < len(ids) {
				return true
			}
			if slices.Equal(p, ids) {
				return false
			}
			other := g.appsFor(p)
			if !natural && (len(other) > len(apps) || len(other) == len(apps) && slices.Compare(p, ids) < 0) {
				return true
			}
			extra = append(extra, other...)
			return false
		}
		for _, e := range edges[pos] {
			if depth > 0 {
				if g.space(path[depth-1], e.id) != (key[pos-1] == ' ') {
					continue
				}
			}
			path[depth] = e.id
			p := path[:depth+1]
			if e.end != len(key) && g.blocked(p, len(ids), true) {
				continue
			}
			if e.end == len(key) && g.blocked(p, len(p), true) {
				continue
			}
			if len(g.appsFor(p)) != 0 && g.fits(p) && earlier(e.end, depth+1) {
				return true
			}
		}
		return false
	}
	if earlier(0, 0) {
		return nil, true
	}
	if len(extra) == 0 {
		return apps, false
	}
	extra = append(extra, apps...)
	slices.Sort(extra)
	return slices.Compact(extra), false
}
