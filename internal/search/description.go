package search

import (
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The original Lookup stays intact. Bound only the text used for suggestions.
func usableDescription(text string) bool {
	return len(text) <= 16*1024 && utf8.ValidString(text) && strings.TrimSpace(text) != "" &&
		!strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) })
}

// Replace contact details with a boundary, not a space joining their neighbors.
var descriptionLink = regexp.MustCompile(`(?i)(?:[a-z]+://|www\.|[^\s@]+@|[\pL\pN-]+\.[\pL]{2,})\S*`)

func (d Discovery) lowercase(text string) string {
	if d.Locale == "tr" {
		return strings.ToLowerSpecial(unicode.TurkishCase, text)
	}
	return strings.ToLower(text)
}

func boilerplate(sentence string) bool {
	for _, word := range strings.FieldsFunc(sentence, wordBreak) {
		switch word {
		case "subscription", "subscriptions", "subscribe", "pricing", "renewal", "renewing", "renew",
			"eula", "itunes", "disclaimer", "terms", "privacy", "copyright", "billing", "refunds",
			"required", "encrypted", "replacement", "substitute", "emergency", "account",
			"abonelik", "aboneliği", "aboneliğiniz", "abone", "fiyatlandırma", "yenilenir", "ödeme",
			"koşulları", "koşullar", "şartları", "gizlilik", "gizliliğiniz", "tutmaz", "istemedikçe",
			"istemiyoruz", "şifreli", "yenilemeli", "hesabını", "hesabınız":
			return true
		}
	}
	return false
}

func descriptionWordOK(word string) bool {
	switch word {
	case "ai", "aı", "ar", "vr":
		return true
	case "you", "your", "our", "its", "they", "their", "this", "that", "these", "from", "into", "can",
		"are", "was", "has", "have", "will", "not", "how", "why", "who", "what", "when", "which",
		"any", "every", "all", "one", "new", "now", "today", "get", "use", "try", "start", "more",
		"easy", "simple", "best", "download", "features", "available", "unlimited", "premium", "apple",
		"yearly", "monthly", "weekly", "important", "automatically", "anytime", "time", "real", "only",
		"other", "professional", "perfect", "way", "self", "special", "private", "instantly", "come", "back",
		"bir", "ile", "her", "gibi", "veya", "olarak", "olan", "var", "yok", "içinde", "nasıl", "neden",
		"neyle", "neyi", "nerede", "hangi", "kimler", "kimin", "niçin", "kim", "kime", "nereden",
		"hemen", "şimdi", "bugün", "daha", "tüm", "sana", "senin", "size", "sizin", "yeni", "uygulama",
		"hepsi", "zaman", "özellikler", "ücretsiz", "başla", "indir", "kolay", "sınırsız", "haftalık", "aylık", "yıllık", "önemli",
		"profesyonel", "özel", "gönder", "vardır", "ister", "geri", "kendine", "göre", "ilk":
		return false
	}
	return utf8.RuneCountInString(word) <= 40 && anchor(word)
}

// Prefer complete short feature labels and repeated expressions. Other
// fragments only become candidates when the local Ads report confirms them.
func (d Discovery) addDescription(found map[string]*suggestion, text string) {
	if text == "" {
		return
	}
	text = descriptionLink.ReplaceAllString(text, "\n")
	lines := strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune("\r\n\v\f\u0085\u2028\u2029", r)
	})
scan:
	for _, line := range lines {
		switch d.lowercase(strings.Trim(strings.TrimSpace(line), ":*# ")) {
		case "disclaimer", "privacy policy", "pricing and terms", "terms of use", "important",
			"gizlilik bildirimi", "gizlilik politikası", "fiyatlandırma ve koşullar", "kullanım şartları", "önemli":
			// An explicit footer heading also covers the text below it.
			break scan
		}
		for _, sentence := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(".!?;。！？", r) }) {
			if !boilerplate(d.lowercase(sentence)) {
				d.descriptionSentence(found, sentence)
			}
		}
	}
	// A single incidental word matching a popular app or verb is too weak.
	// Retain repeated words and standalone list entries for Ads matching.
	maps.DeleteFunc(found, func(_ string, p *suggestion) bool {
		return p.priority == needsAds && p.mentions < 2 && !p.standalone && !strings.Contains(p.key, " ")
	})
}

func (d Discovery) descriptionSentence(found map[string]*suggestion, sentence string) {
	// Colons introduce feature labels and parentheses often contain lists.
	// A comma inside a long sentence is not evidence of a feature by itself.
	for _, group := range strings.FieldsFunc(sentence, func(r rune) bool { return strings.ContainsRune(":：", r) }) {
		// Do not mistake the prose introducing a parenthesized list for
		// another label. Short entries inside the list remain eligible.
		short := !strings.ContainsAny(group, "()（）") && len(strings.Fields(group)) <= 7
		start, inList := 0, false
		for i, r := range group {
			if strings.ContainsRune("()（）", r) {
				d.descriptionGroup(found, group[start:i], inList)
				start, inList = i+utf8.RuneLen(r), r == '(' || r == '（'
			}
		}
		d.descriptionGroup(found, group[start:], short || inList)
	}
}

func (d Discovery) descriptionGroup(found map[string]*suggestion, group string, short bool) {
	for _, part := range strings.FieldsFunc(group, func(r rune) bool {
		return wordBreak(r) && !unicode.IsSpace(r)
	}) {
		d.descriptionPart(found, strings.Fields(part), short)
	}
}

// Recognize short feature lists inside a sentence ("scan receipts and
// organize expenses"). Never join words across a separator.
func featureBoundary(word string) bool {
	switch strings.ToLower(word) {
	case "and", "or", "with", "ve", "veya", "ile":
		return true
	}
	return false
}

func (d Discovery) descriptionPart(found map[string]*suggestion, words []string, short bool) {
	for i, word := range words {
		first := d.lowercase(word)
		if !descriptionWordOK(first) {
			continue
		}
		for j := i; j < min(i+3, len(words)); j++ {
			last := d.lowercase(words[j])
			if !descriptionWordOK(last) {
				if j == i+1 && (last == "to" || last == "for" || last == "of" || last == "için") {
					continue
				}
				break
			}
			if (i == j && !anchor(first)) || (i != j && first == last) {
				continue
			}
			term := strings.Join(words[i:j+1], " ")
			key := d.candidateKey(term)
			p := found[key]
			if p == nil {
				p = &suggestion{candidate: candidate{Term: term, Reason: "description"}, key: key, priority: needsAds}
				found[key] = p
			}
			if p.Reason != "description" {
				continue // A title match takes precedence.
			}
			p.mentions++
			if i == j {
				p.standalone = p.standalone || len(words) == 1
				if p.mentions >= 3 || len(words) == 1 && len(word) <= 5 && strings.ToUpper(word) == word {
					p.priority = descriptionWord
				}
				continue
			}
			whole := short && (i == 0 || featureBoundary(words[i-1])) && (j+1 == len(words) || featureBoundary(words[j+1]))
			if whole || p.mentions >= 2 || featureObject(words, i, j) {
				p.priority = descriptionPhrase
			}
		}
	}
}

// Also keep the object of an explicit feature action, such as
// "create a photo album" or "sesli mesaj gönder".
func featureObject(words []string, i, j int) bool {
	if j+1 == len(words) && i >= 2 {
		switch strings.ToLower(words[i-2] + " " + words[i-1]) {
		case "send a", "record a", "create a", "make a", "save a", "scan a", "build a", "track your", "edit your":
			return true
		}
	}
	if j+2 == len(words) && (i == 0 || strings.EqualFold(words[i-1], "da") || featureBoundary(words[i-1])) {
		switch strings.ToLower(words[j+1]) {
		case "gönder", "kaydet", "oluştur", "düzenle", "tara", "ekle", "paylaş":
			return true
		}
	}
	return false
}
