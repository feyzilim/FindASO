package apple

import (
	"net/http"
	"testing"
	"time"
)

func TestFreshUntil(t *testing.T) {
	received := time.Date(2026, 12, 22, 10, 20, 8, 0, time.UTC)
	sent := received.Add(-time.Second)
	date := func(seconds int) string {
		return received.Add(time.Duration(seconds) * time.Second).Format(http.TimeFormat)
	}
	control := func(values ...string) http.Header {
		return http.Header{"Cache-Control": values}
	}
	for _, tc := range []struct {
		name    string
		header  http.Header
		seconds int // Negative means no explicit lifetime.
	}{
		{"missing", nil, -1},
		{"shared cache only", control("public, s-maxage=300"), -1},
		{"Apple Search", control("max-age=86400"), 86399},
		{"case and quotes", control("private, MAX-AGE = \"120\""), 119},
		{"quoted extension", control("x=\"a,max-age=1,b\", max-age=120"), 119},
		{"cache directive precedence", http.Header{"Cache-Control": {"max-age=30"}, "Expires": {date(900)}}, 29},
		{"expires alone", http.Header{"Expires": {date(90)}}, 89},
		{"expires with clock skew", http.Header{"Date": {date(10)}, "Expires": {date(90)}}, 79},
		{"age plus delay", http.Header{"Age": {"30"}, "Cache-Control": {"max-age=60"}}, 29},
		{"old date dominates", http.Header{"Date": {date(-40)}, "Age": {"30"}, "Cache-Control": {"max-age=60"}}, 20},
		{"already stale", http.Header{"Age": {"59"}, "Cache-Control": {"max-age=60"}}, 0},
		{"expired", http.Header{"Expires": {date(-5)}}, 0},
		{"revalidate", control("max-age=300", "no-cache"), 0},
		{"never cache", control("NO-STORE, max-age=300"), 0},
		{"zero", control("max-age=0"), 0},
		{"negative", control("max-age=-1"), 0},
		{"duplicate", control("max-age=20", "max-age=10"), 0},
		{"unterminated quote", control("max-age=90, other=\"bad"), 0},
		{"invalid age", http.Header{"Age": {"x"}, "Cache-Control": {"max-age=60"}}, 0},
		{"invalid date", http.Header{"Date": {"x"}, "Cache-Control": {"max-age=60"}}, 0},
		{"invalid expires", http.Header{"Expires": {"0"}}, 0},
		{"overflow", control("max-age=99999999999999999999999"), 0},
		{"bounded", control("max-age=4294967295"), 30*86400 - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := FreshUntil(tc.header, sent, received)
			if tc.seconds < 0 {
				if got != nil {
					t.Fatalf("got %v, want nil", got)
				}
				return
			}
			want := received.Add(time.Duration(tc.seconds) * time.Second)
			if got == nil || !got.Equal(want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}
