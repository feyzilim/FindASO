package search

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"findaso/internal/apple"
	"golang.org/x/text/unicode/norm"
)

func plainText(s string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s)))
}

func ptNoise(term string) bool {
	for _, w := range strings.Fields(term) {
		switch w {
		case "e", "a", "o", "as", "à", "ao", "no", "na", "nos", "nas", "você", "voce", "sua", "seu", "suas", "seus", "uma", "um", "que", "para", "como", "não", "nao", "mais", "por", "pelo", "pode", "sobre", "com", "dos", "das", "da", "do", "de", "os", "em", "ou", "tem", "sem", "também", "muito", "privacidade", "assinatura", "termos", "agora", "sempre", "gente", "grátis", "cada", "importante", "quando", "isso", "seja", "aplicativo":
			return true
		}
	}
	return false
}

func wordsText(s string) string {
	return " " + strings.Join(strings.FieldsFunc(s, wordBreak), " ") + " "
}
func hasPhrase(text, term string) bool { return strings.Contains(text, " "+term+" ") }

type support struct {
	devs, seeds map[string]bool
	sources     []string
	title       bool
}

// New phrases must occur in titles from two independent publishers. Only
// compare accents when finding a shared word. Keep each observed spelling
// as a separate query, and never use generated or paid terms as anchors.
func (d Discovery) peerTerms(own []candidate, peers []peer) []string {
	anchors := map[string]bool{}
	for _, c := range own {
		if !strings.HasPrefix(c.Reason, "title") && !strings.HasPrefix(c.Reason, "description") {
			continue
		}
		for _, w := range strings.Fields(c.Term) {
			if relatedAnchor(w) && descriptionWordOK(w) && !d.noise(w) {
				anchors[plainText(w)] = true
			}
		}
	}
	first := map[string]string{}
	var terms []string
	for _, p := range peers {
		if p.Developer == "" || p.Developer == "0" || !discoveryText(p.Name) {
			continue
		}
		// Reuse title boundaries and the one-to-three word window.
		title := descriptionLink.ReplaceAllString(p.Name, ":")
		phrases, _ := d.titleSuggestions(apple.LowerKeyword(title, d.Locale))
		for _, phrase := range phrases {
			term := phrase.Term
			if len(term) > 100 || d.noise(term) || boilerplate(term) || !slices.ContainsFunc(strings.Fields(term), func(w string) bool {
				return anchors[plainText(w)]
			}) {
				continue
			}
			dev, seen := first[term]
			switch {
			case !seen:
				first[term] = p.Developer
			case dev != "" && dev != p.Developer:
				terms = append(terms, term)
				first[term] = "" // already emitted
			}
		}
	}
	slices.Sort(terms)
	return terms
}

func (d Discovery) noise(term string) bool {
	return strings.HasPrefix(d.Locale, "pt") && ptNoise(term)
}

func (d Discovery) expand(title, description string, ads []popularityTerm, peers []peer) []candidate {
	return d.expandWithAI(title, description, ads, peers, nil)
}
func (d Discovery) expandWithAI(title, description string, ads []popularityTerm, peers []peer, ai *AIResult) []candidate {
	own := wordsText(apple.LowerKeyword(title+" "+descriptionLink.ReplaceAllString(description, " "), d.Locale))
	index := map[string]int{}
	var out []candidate
	add := func(c candidate, source string) {
		if !apple.HasMinKeywordLength(c.Term) {
			return
		}
		c.Key = apple.KeywordKey(c.Term)
		if i, ok := index[c.Key]; ok {
			out[i].Sources = append(out[i].Sources, source)
			return
		}
		c.Sources = []string{source}
		index[c.Key] = len(out)
		out = append(out, c)
	}
	for _, c := range d.candidates(title, description, ads) {
		if strings.HasPrefix(c.Reason, "description") && d.noise(c.Term) {
			continue
		}
		add(c, c.Reason)
	}
	if len(peers) > 0 {
		for _, term := range d.peerTerms(out, peers) {
			if _, exists := index[apple.KeywordKey(term)]; !exists {
				add(candidate{Term: term, Reason: "peer"}, "peer")
			}
		}
	}
	// Keep the caller's archive intact when normalizing evidence for scoring.
	peers = slices.Clone(peers)
	for i, p := range peers {
		peers[i].Name = wordsText(apple.LowerKeyword(p.Name, d.Locale))
		peers[i].Description = wordsText(apple.LowerKeyword(descriptionLink.ReplaceAllString(p.Description, " "), d.Locale))
	}
	evidence := map[string]support{}
	for _, c := range out {
		term := c.Term
		s := support{devs: map[string]bool{}, seeds: map[string]bool{}}
		for _, p := range peers {
			inTitle := hasPhrase(p.Name, term)
			if !inTitle && !hasPhrase(p.Description, term) {
				continue
			}
			if p.Developer != "" && p.Developer != "0" {
				s.devs[p.Developer] = true
			}
			s.seeds[p.Seed] = true
			field := "peer_description"
			if inTitle {
				s.title = true
				field = "peer_title"
			}
			s.sources = append(s.sources, fmt.Sprintf("%s:%d", field, p.ID), "seed:"+p.Seed)
		}
		evidence[term] = s
	}
	if ai != nil && ai.State == "done" {
		for _, term := range ai.Terms {
			add(candidate{Term: term, Reason: "ai"}, fmt.Sprintf("ai:%s #%d", ai.Model, ai.RunID))
		}
	}
	for _, a := range ads {
		if i, ok := index[d.candidateKey(a.Term)]; ok && out[i].AdsRunID == 0 {
			c := &out[i]
			c.Score, c.AdsMonth, c.AdsRunID, c.Genre = a.Score, a.Month, a.RunID, a.Genre
		}
	}
	for i := range out {
		c := &out[i]
		s := evidence[c.Term]
		c.Sources = append(c.Sources, s.sources...)
		if c.AdsRunID != 0 {
			c.Sources = append(c.Sources, fmt.Sprintf("ads:%d", c.AdsRunID))
		}

		relevance := 12
		if hasPhrase(own, c.Term) {
			relevance = 24
		}
		if strings.HasPrefix(c.Reason, "title") {
			relevance = 30
		}
		if c.Reason == "ai" {
			relevance = 20
		}
		intent := 0
		if strings.Contains(c.Term, " ") {
			intent = 10
		}
		relation := min(20, 7*len(s.seeds))
		for _, p := range peers {
			if hasPhrase(" "+plainText(c.Term)+" ", plainText(p.Seed)) {
				relation = 20
				c.Sources = append(c.Sources, "seed:"+p.Seed)
			}
		}
		slices.Sort(c.Sources)
		c.Sources = slices.Compact(c.Sources)
		peerPoints := min(20, len(s.devs)*4)
		if s.title {
			peerPoints += 5
		}
		points := relevance + intent + peerPoints + relation
		if c.Score != nil {
			c.DiscoveryScore = points + (*c.Score*15+50)/100
		} else {
			c.DiscoveryScore = (points*100 + 42) / 85
		}
	}
	if len(peers) > 0 {
		slices.SortStableFunc(out, func(a, b candidate) int { return cmp.Compare(b.DiscoveryScore, a.DiscoveryScore) })
	}
	return out
}
