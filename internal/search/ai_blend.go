package search

import "findaso/internal/apple"

// A successful AI run lists only new model suggestions, in relevance order.
// The local engine still supplies evidence and handles provider failures.
func newAIOnly(eligible []candidate, ai *AIResult, known map[string]string) []candidate {
	byKey := make(map[string]candidate, len(eligible))
	for _, c := range eligible {
		if _, exists := known[c.Key]; !exists && c.Reason == "ai" {
			byKey[c.Key] = c
		}
	}
	out := []candidate{}
	for _, term := range ai.Terms {
		if c, ok := byKey[apple.KeywordKey(term)]; ok {
			out = append(out, c)
		}
	}
	return out
}
