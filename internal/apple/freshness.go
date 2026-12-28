package apple

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Bound the effect of a bogus upstream lifetime on future collections.
const maxFreshness = 30 * 24 * time.Hour

// FreshUntil calculates explicit private-cache freshness (RFC 9111 §4.2).
// Nil means no explicit lifetime. A deadline at receipt means no reuse.
func FreshUntil(headers http.Header, sent, received time.Time) *time.Time {
	lifetime := maxAge(headers.Values("Cache-Control"))
	if lifetime < 0 && len(headers.Values("Expires")) == 0 {
		return nil
	}
	date := received
	if values := headers.Values("Date"); len(values) > 0 {
		var err error
		date, err = http.ParseTime(values[0])
		if err != nil || len(values) != 1 {
			return &received
		}
	}
	if lifetime < 0 {
		expires, err := http.ParseTime(headers.Get("Expires"))
		if err != nil || len(headers.Values("Expires")) != 1 {
			return &received
		}
		lifetime = expires.Sub(date)
	}
	lifetime = min(lifetime, maxFreshness)
	delay := max(0, received.Sub(sent))
	if delay >= lifetime {
		return &received
	}
	age := delay
	if values := headers.Values("Age"); len(values) > 0 {
		seconds, err := strconv.ParseUint(strings.TrimSpace(values[0]), 10, 32)
		if err != nil || len(values) != 1 {
			return &received
		}
		age += time.Duration(seconds) * time.Second
	}
	age = max(age, received.Sub(date))
	until := received.Add(max(0, lifetime-age))
	return &until
}

// Negative means absent. Treat conflicting or invalid directives as stale.
func maxAge(lines []string) time.Duration {
	lifetime := time.Duration(-1)
	for _, line := range lines {
		for line != "" {
			directive, rest, ok := cutDirective(line)
			if !ok {
				return 0
			}
			line = rest
			name, value, _ := strings.Cut(directive, "=")
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "no-cache", "no-store":
				return 0
			case "max-age":
				value = strings.TrimSpace(value)
				if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
					value = value[1 : len(value)-1]
				}
				seconds, err := strconv.ParseUint(value, 10, 32)
				if err != nil || lifetime >= 0 {
					return 0
				}
				lifetime = time.Duration(seconds) * time.Second
			}
		}
	}
	return lifetime
}

// Quoted extension values can contain commas and escaped quotes.
func cutDirective(line string) (string, string, bool) {
	quoted := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if quoted {
				i++
			}
		case '"':
			quoted = !quoted
		case ',':
			if !quoted {
				return line[:i], line[i+1:], true
			}
		}
	}
	return line, "", !quoted
}
