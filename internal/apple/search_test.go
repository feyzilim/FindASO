package apple

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func validQuery() Query {
	return Query{Term: "İş & bütçe + 保険?", Country: "tr"}
}

func TestQuery(t *testing.T) {
	q := validQuery()
	for _, lang := range []string{"en_gb", "tr_tr"} {
		q.Language = lang
		if err := q.Validate(); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(q.URL())
		if err != nil {
			t.Fatal(err)
		}
		v := u.Query()
		if u.Scheme != "https" || u.Host != "itunes.apple.com" || u.Path != "/search" ||
			v.Get("media") != "software" || v.Get("entity") != "software" ||
			v.Get("country") != "TR" || v.Get("limit") != "200" || v.Get("term") != map[string]string{"en_gb": "i\u0307ş & bütçe + 保険?", "tr_tr": "iş & bütçe + 保険?"}[lang] ||
			v.Get("lang") != lang || v.Has("lang") != (lang != "") {
			t.Fatalf("unexpected Apple request: %s", u)
		}
	}
}

func TestKeywordLowercase(t *testing.T) {
	for _, tt := range []struct{ country, locale, in, want string }{
		{"BR", "pt-BR", "FOTO\u0301GRAFO Online", "fotógrafo online"},
		{"TR", "tr", "IŞIK İSTANBUL", "ışık istanbul"},
		{"TR", "tr", "I\u0307ş TAKİBİ", "iş takibi"},
		{"US", "en-US", "AI Illustrator", "ai illustrator"},
		{"DE", "de-DE", "Straße PDF", "straße pdf"},
		{"GR", "el", "ΚΟΣΜΟΣ", "κοσμος"},
	} {
		q := Query{Term: tt.in, Country: tt.country, Locale: tt.locale}
		resolved, err := q.Resolve()
		if err != nil || resolved.Term != tt.want {
			t.Fatalf("%q resolved as %q, %v", tt.in, resolved.Term, err)
		}
		u, err := url.Parse(resolved.URL())
		if err != nil || u.Query().Get("term") != tt.want {
			t.Fatalf("unexpected Search URL %v (%v)", u, err)
		}
	}
}

func TestMinimumKeywordLength(t *testing.T) {
	for _, term := range []string{"1", " a ", "x!", "ç", "e\u0301", "İ", "ß", "中", "🎯", "١.", "++"} {
		q := Query{Term: term, Country: "US"}
		if !errors.Is(q.Validate(), ErrShortKeyword) || q.URL() != "" {
			t.Errorf("accepted short term %q", term)
		}
	}
	for _, term := range []string{"ai", "3D", "12", "١٢", "iş", "e\u0301a", "a b", "照片"} {
		if err := (Query{Term: term, Country: "US"}).Validate(); err != nil {
			t.Errorf("rejected %q: %v", term, err)
		}
	}
}

func TestInvalidQuery(t *testing.T) {
	for _, change := range []func(*Query){
		func(q *Query) { q.Country = "ZZZ" },
		func(q *Query) { q.Country = "??" },
		func(q *Query) { q.Country = "ZZ" },
		func(q *Query) { q.Language = "ja_jp" },
		func(q *Query) { q.Term = "   " },
		func(q *Query) { q.Term = strings.Repeat("İ", 512) },
		func(q *Query) { q.Term = "test\x00" },
		func(q *Query) { q.Term = "\xff" },
		func(q *Query) { q.Term = strings.Repeat("a", 1025) },
	} {
		q := validQuery()
		change(&q)
		if q.Validate() == nil {
			t.Errorf("accepted invalid query %+v", q)
		}
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Send the real request through the local test server without changing the
// production endpoint or relying on external network access.
func localClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	client.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host, clone.Host = base.Scheme, base.Host, base.Host
		return server.Client().Transport.RoundTrip(clone)
	})
	return client
}

func TestFetchRetainsBodyForAllStatuses(t *testing.T) {
	for _, status := range []int{200, 302, 403, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			const body = "\n unparsed \x00 payload \t"
			client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Query().Get("term") != "i\u0307ş & bütçe + 保険?" || r.URL.Query().Get("limit") != "200" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Location", "/redirect")
				w.Header().Set("Retry-After", "90")
				w.Header().Set("Cache-Control", "max-age=86400")
				w.Header().Set("Content-Language", "tr")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
			})
			res, err := client.Fetch(context.Background(), validQuery())
			if err != nil || res.Status != status || string(res.Body) != body ||
				res.ContentType != "text/plain" || res.RetryAfter != 90*time.Second ||
				res.CacheControl != "max-age=86400" || res.ContentLanguage != "tr" || res.FreshUntil == nil || time.Until(*res.FreshUntil) < 23*time.Hour {
				t.Fatalf("Fetch returned %+v, %v", res, err)
			}
		})
	}
}

func TestFetchPartialBody(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "prefix")
	})
	res, err := client.Fetch(context.Background(), validQuery())
	if !errors.Is(err, io.ErrUnexpectedEOF) || res.Status != 200 || string(res.Body) != "prefix" {
		t.Fatalf("Fetch returned %+v, %v", res, err)
	}
}

func TestMalformedEncodingArchived(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("implicit decompression enabled")
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(503)
		_, _ = io.WriteString(w, "not compressed")
	})
	resp, err := client.Fetch(t.Context(), validQuery())
	if err != nil || string(resp.Body) != "not compressed" {
		t.Fatal(resp, err)
	}
	if retryAfter("4294967295", time.Now()) != 24*time.Hour {
		t.Fatal("unbounded Retry-After")
	}
}

func TestReadBodyBounds(t *testing.T) {
	body, err := readBody(strings.NewReader("12345"), 5)
	if err != nil || string(body) != "12345" {
		t.Fatalf("exact size: %q, %v", body, err)
	}
	body, err = readBody(strings.NewReader("123456"), 5)
	if err == nil || string(body) != "12345" {
		t.Fatalf("overflow: %q, %v", body, err)
	}
}

func TestFetchTimeout(t *testing.T) {
	client := localClient(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := client.Fetch(ctx, validQuery())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout, got %v", err)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Unix(1735689600, 0).UTC()
	for value, expected := range map[string]time.Duration{
		"30": 30 * time.Second,
		now.Add(time.Minute).Format(http.TimeFormat): time.Minute,
		now.Add(-time.Hour).Format(http.TimeFormat):  0,
		"-5":    0,
		"bogus": 0,
	} {
		if got := retryAfter(value, now); got != expected {
			t.Errorf("Retry-After %q gave %v, expected %v", value, got, expected)
		}
	}
}

func TestParseKeepsOrderAndRawMetadata(t *testing.T) {
	const first = `{"trackId":9007199254740993, "trackName":"Test", "bundleId":"a.b", "artistName":"Studio", "newField":[1,2]}`
	body := []byte(`{"resultCount":2,"results":[` + first + `,{"trackId":2}]}`)
	rows, err := Parse(body)
	if err != nil || len(rows) != 2 {
		t.Fatalf("Parse returned %d results, %v", len(rows), err)
	}
	if string(rows[0].Raw) != first || rows[0].TrackID != 9007199254740993 ||
		rows[0].Name != "Test" || rows[0].Artist != "Studio" || rows[0].BundleID != "a.b" ||
		rows[1].TrackID != 2 {
		t.Fatalf("unexpected result %+v", rows)
	}
	empty, err := Parse([]byte(`{"resultCount":0,"results":[]}`))
	if err != nil || len(empty) != 0 {
		t.Fatalf("valid empty search rejected: %v", err)
	}
}

func TestParseInvalid(t *testing.T) {
	for _, input := range []string{
		"", "null", "{", "{}", `{"resultCount":0}`, `{"results":[]}`,
		`{"resultCount":0,"results":null}`,
		`{"resultCount":0,"results":[{"trackId":1}]}`,
		`{"resultCount":-1,"results":[]}`,
		`{"resultCount":201,"results":[]}`,
		`{"resultCount":3,"results":[{"trackId":1}]}`,
		`{"resultCount":2,"results":[{"trackId":1},{"trackId":-1}]}`,
		`{"resultCount":1,"results":[{}]}`,
		`{"resultCount":1,"results":[{"trackId":"xyz"}]}`,
		`{"resultCount":0,"results":[]}{}`,
		"{\"resultCount\":0,\"results\":[],\"unknown\":\"\xff\"}",
	} {
		if rows, err := Parse([]byte(input)); err == nil || rows != nil {
			t.Errorf("accepted invalid response %q, err=%v", input, err)
		}
	}
}

func TestStorefrontRequests(t *testing.T) {
	for _, tc := range []struct{ input, choice, country, locale, wire string }{
		{"AUT", "", "AT", "de-DE", "de_de"}, {"at", "en-GB", "AT", "en-GB", "en_gb"},
		{"DE", "", "DE", "de-DE", "de_de"}, {"TR", "", "TR", "en-GB", "en_gb"},
		{"TR", "tr", "TR", "tr", "tr_tr"}, {"UK", "", "GB", "en-GB", "en_gb"},
		{"USA", "en_us", "US", "en-US", "en_us"}, {"CA", "fr-CA", "CA", "fr-CA", "fr_ca"},
		{"JP", "ja_jp", "JP", "ja", "ja_jp"}, {"XKS", "", "XK", "en-GB", "en_gb"},
		{"CH", "it", "CH", "it", "it_it"}, {"CN", "", "CN", "zh-Hans", "zh_cn"},
	} {
		q := validQuery()
		q.Country = tc.input
		q.Locale = tc.choice
		resolved, err := q.Resolve()
		if err != nil || resolved.Country != tc.country || resolved.Locale != tc.locale || resolved.Language != tc.wire {
			t.Fatalf("%+v resolved %+v err %v", tc, resolved, err)
		}
		u, err := url.Parse(q.URL())
		if err != nil || u.Query().Get("country") != tc.country || u.Query().Get("lang") != tc.wire {
			t.Fatal(q.URL())
		}
	}
	q := validQuery()
	q.Country = "AT"
	q.Locale = "de-AT"
	if q.Validate() == nil || q.URL() != "" {
		t.Error("inferred nonexistent ASC locale")
	}
	q.Country = "AQ"
	q.Locale = ""
	if q.Validate() == nil {
		t.Error("accepted unlisted country")
	}
}

// This provider is a loopback-only fixture with its own synthetic quota.
// It makes no assumptions about Apple's actual error status or message.
func TestLocalQuotaResponse(t *testing.T) {
	const body = `{"error":"local fixture quota exceeded"}`
	var calls atomic.Int32
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) > 20 {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, body)
			return
		}
		_, _ = io.WriteString(w, `{"resultCount":0,"results":[]}`)
	})
	for i := 1; i <= 21; i++ {
		res, err := client.Fetch(t.Context(), validQuery())
		if err != nil {
			t.Fatal(err)
		}
		if i <= 20 {
			if res.Status != http.StatusOK {
				t.Fatalf("request %d: %d", i, res.Status)
			}
			continue
		}
		if res.Status != 429 || res.RetryAfter != time.Minute || res.RetryAfterHeader != "60" || string(res.Body) != body {
			t.Fatal(res)
		}
		t.Logf("local HTTP fixture: 20 x 200, request 21: HTTP %d Retry-After=%s body=%s", res.Status, res.RetryAfterHeader, res.Body)
	}
}
