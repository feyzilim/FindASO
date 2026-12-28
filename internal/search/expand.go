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
		case "e", "a", "o", "as", "à", "ao", "no", "na", "nos", "nas", "você", "voce", "sua", "seu", "suas", "seus", "uma", "um", "que", "para", "como", "funciona", "não", "nao", "substitui", "mais", "por", "pelo", "pode", "sobre", "com", "dos", "das", "da", "do", "de", "os", "em", "ou", "tem", "sem", "também", "muito", "privacidade", "assinatura", "termos", "agora", "sempre", "gente", "grátis", "cada", "importante", "quando", "isso", "seja", "aplicativo":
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

func (d Discovery) expand(title, description string, ads []popularityTerm, peers []peer) []candidate {
	return d.expandWithAI(title, description, ads, peers, nil)
}
func (d Discovery) expandWithAI(title, description string, ads []popularityTerm, peers []peer, ai *AIResult) []candidate {
	pt := strings.HasPrefix(d.Locale, "pt")
	own := wordsText(d.lowercase(title + " " + description))
	mental := pt && (hasPhrase(own, "psicólogo") || hasPhrase(own, "psicóloga") || hasPhrase(own, "psicologia") || hasPhrase(own, "terapeuta") && hasPhrase(own, "terapia"))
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
		if pt && strings.HasPrefix(c.Reason, "description") && ptNoise(c.Term) {
			continue
		}
		add(c, c.Reason)
	}
	// Limit the vocabulary before scanning descriptions. Only phrases
	// overlapping the selected app can enter through generic peer titles.
	allowed := map[string]bool{}
	if mental {
		for _, t := range strings.Split("terapia|psicologia|psicoterapia|psicoterapeuta|terapeuta|psicólogo|psicóloga|ansiedade|estresse|autoestima|relacionamentos|desabafar|desabafo|saúde mental|saúde emocional|apoio emocional|bem estar emocional|inteligência emocional|autoconhecimento|autocuidado|controle emocional|diário emocional|humor|emoções|terapia cognitivo comportamental|terapia cognitiva|terapia comportamental|assistente emocional|acolhimento|angústia|medos|solidão|insônia|psicológico|equilíbrio emocional|bem estar mental|ajuda psicológica|apoio psicológico|conversar|terapeuta de ia", "|") {
			allowed[t] = true
			if hasPhrase(own, t) {
				add(candidate{Term: t, Reason: "description"}, "description")
			}
		}
	}
	for _, c := range out {
		allowed[c.Term] = true
	}
	for i, p := range peers {
		peers[i].Name = wordsText(d.lowercase(p.Name))
		peers[i].Description = wordsText(d.lowercase(descriptionLink.ReplaceAllString(p.Description, " ")))
		words := strings.Fields(peers[i].Name)
		for j, w := range words {
			if !relatedAnchor(w) || !descriptionWordOK(w) || !hasPhrase(own, w) || pt && ptNoise(w) {
				continue
			}
			for n := 1; n <= 3 && j+n <= len(words); n++ {
				term := strings.Join(words[j:j+n], " ")
				if len(term) <= 100 && (!pt || !ptNoise(term)) && (!mental || allowed[w]) {
					allowed[term] = true
				}
			}
		}
	}
	// Generate one layer only, using intents supported by the local metadata.
	if mental {
		for _, head := range strings.Fields("psicólogo psicóloga psicologia terapia terapeuta psicoterapia") {
			var origin []string
			if !hasPhrase(own, head) && !(head == "psicóloga" && hasPhrase(own, "psicólogo")) {
				devs := map[string]bool{}
				for _, p := range peers {
					if p.Developer != "" && p.Developer != "0" && hasPhrase(p.Name, head) {
						devs[p.Developer] = true
						origin = append(origin, fmt.Sprintf("peer_title:%d", p.ID), "seed:"+p.Seed)
					}
				}
				if len(devs) < 2 {
					continue
				}
			}
			if head == "psicóloga" && !hasPhrase(own, head) && len(origin) == 0 {
				origin = []string{"variant:psicólogo"}
			}

			variants := []string{"", " online", " virtual", " ia", " com ia", " por chat", " por mensagem", " por texto", " para ansiedade", " para estresse", " para autoestima", " para relacionamentos"}
			if head == "psicologia" || head == "psicoterapia" {
				variants = variants[:4]
			}
			for _, suffix := range variants {
				if strings.HasPrefix(suffix, " para ") && !hasPhrase(own, strings.TrimPrefix(suffix, " para ")) {
					continue
				}
				if strings.Contains(suffix, "ia") && !hasPhrase(own, "ia") {
					continue
				}
				if strings.HasPrefix(suffix, " por ") && !hasPhrase(own, "texto") && !hasPhrase(own, "chat") {
					continue
				}
				term := head + suffix
				allowed[term] = true
				if suffix != "" || !hasPhrase(own, head) {
					add(candidate{Term: term, Reason: "variant"}, "variant:"+head)
					i := index[term]
					out[i].Sources = append(out[i].Sources, origin...)
				}
				if plain := plainText(term); plain != term {
					add(candidate{Term: plain, Reason: "variant"}, "variant:"+term)
					i := index[plain]
					out[i].Sources = append(out[i].Sources, origin...)
				}
			}
		}
	}
	evidence := map[string]support{}
	var extra []string
	for term := range allowed {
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
		if len(s.devs) >= 2 && (s.title || mental && len(s.seeds) >= 2) {
			if _, ok := index[term]; !ok {
				extra = append(extra, term)
			}
		}
		evidence[term] = s
	}
	slices.Sort(extra)
	for _, term := range extra {
		add(candidate{Term: term, Reason: "peer"}, "peer")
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
		if c.Reason == "variant" {
			relevance = 18
			// Prefer a broader set of intents before repeating accent pairs.
			if len(strings.Fields(c.Term)) > 2 && plainText(c.Term) == c.Term {
				for _, src := range c.Sources {
					if parent, ok := strings.CutPrefix(src, "variant:"); ok && parent != c.Term && plainText(parent) == c.Term {
						relevance = 8
						break
					}
				}
			}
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
	if pt || len(peers) > 0 {
		slices.SortStableFunc(out, func(a, b candidate) int { return cmp.Compare(b.DiscoveryScore, a.DiscoveryScore) })
	}
	return out
}
