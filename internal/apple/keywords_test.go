package apple

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic values. The long ones stand in for session credentials.
const (
	syntheticSession = "fixture-session-value-0123456789abcdef"
	syntheticCookie  = "geo=BR; myacinfo=" + syntheticSession + "; XSRF-TOKEN-CM=fixture-xsrf-value-0123456789abcdef"
)

var keywordQuery = KeywordQuery{App: 42, Country: "bra", Terms: []string{"Galeria  Online", "aquarelas", "galeria online", "fotógrafo"}}

const keywordPage = ` {"requestID":"r1","status":"success","data":[
	{"id":3,"name":"Fotógrafo","popularity":48,"matchType":"EXACT"},
	{"id":1,"name":"galeria online","popularity":64,"newField":[1]},
	{"id":9,"name":"not requested","popularity":90},
	{"id":1,"name":"GALERIA ONLINE","popularity":99},
	{"id":2,"name":"aquarelas","popularity":null}
],"error":{"errors":[]}} `

func TestKeywordQuery(t *testing.T) {
	q, err := keywordQuery.Resolve()
	if err != nil || q.Country != "BR" || strings.Join(q.Terms, "|") != "galeria online|aquarelas|fotógrafo" {
		t.Fatal(q, err)
	}
	body, err := keywordQuery.Body()
	if err != nil || string(body) != `{"storefronts":["BR"],"terms":["galeria online","aquarelas","fotógrafo"]}` {
		t.Fatal(string(body), err)
	}
	if q.URL() != "https://app-ads.apple.com/cm/api/v2/keywords/popularities?adamId=42" {
		t.Fatal(q.URL())
	}
	tr, err := KeywordQuery{App: 1, Country: "TR", Terms: []string{"FATURA IŞIK"}}.Resolve()
	if err != nil || tr.Terms[0] != "fatura ışık" {
		t.Fatal(tr, err)
	}
	// Turkish lowercasing lengthens I. A resolved query resolves again unchanged.
	long, err := KeywordQuery{App: 1, Country: "TR", Terms: []string{strings.Repeat("I", 100)}}.Resolve()
	if err != nil || len(long.Terms[0]) != 200 {
		t.Fatal(long, err)
	}
	if again, err := long.Resolve(); err != nil || again.Terms[0] != long.Terms[0] {
		t.Fatal("resolve is not idempotent", err)
	}
	if _, err := (KeywordQuery{App: 1, Country: "TR", Terms: []string{strings.Repeat("I", 101)}}).Resolve(); err == nil {
		t.Fatal("accepted a term that is too long once stored")
	}
	many := make([]string, MaxKeywordTerms+1)
	for i := range many {
		many[i] = "term " + strings.Repeat("x", i+1)
	}
	for _, bad := range []KeywordQuery{
		{App: 0, Country: "BR", Terms: []string{"a"}}, {App: 1, Country: "ZZ", Terms: []string{"a"}},
		{App: 1, Country: "BR"}, {App: 1, Country: "BR", Terms: []string{" "}},
		{App: 1, Country: "BR", Terms: []string{"a\x00b"}}, {App: 1, Country: "BR", Terms: []string{"a\xffb"}},
		{App: 1, Country: "BR", Terms: []string{strings.Repeat("x", 201)}}, {App: 1, Country: "BR", Terms: many},
	} {
		if _, err := bad.Resolve(); err == nil {
			t.Error("accepted", bad.App, bad.Country, len(bad.Terms))
		}
		if _, err := bad.Body(); err == nil {
			t.Error("built a body for", bad.App, bad.Country, len(bad.Terms))
		}
	}
	if _, err := (KeywordQuery{App: 1, Country: "BR", Terms: many[:MaxKeywordTerms]}).Resolve(); err != nil {
		t.Fatal(err)
	}
}

func TestParseKeywordPopularity(t *testing.T) {
	rows, err := ParseKeywordPopularity([]byte(keywordPage), keywordQuery)
	if err != nil || len(rows) != 3 || rows[0].Term != "galeria online" || *rows[0].Score != 64 ||
		rows[1].Term != "aquarelas" || rows[1].Score != nil || rows[2].Term != "fotógrafo" || *rows[2].Score != 48 {
		t.Fatal(rows, err)
	}
	for _, empty := range []string{`{"data":[]}`, `{"status":"SUCCESS","data":[{"name":"other","popularity":5}]}`, `{"data":[{"name":"other","popularity":"x"}]}`} {
		if rows, err = ParseKeywordPopularity([]byte(empty), keywordQuery); err != nil || len(rows) != 0 {
			t.Fatal(empty, rows, err)
		}
	}
	floor, err := ParseKeywordPopularity([]byte(`{"data":[{"name":"aquarelas","popularity":5},{"name":"fotógrafo","popularity":0}]}`), keywordQuery)
	if err != nil || len(floor) != 2 || *floor[0].Score != 5 || *floor[1].Score != 0 {
		t.Fatal(floor, err)
	}
	for _, bad := range []string{
		"", "null", "[]", `"text"`, "<!DOCTYPE html><html>Sign in</html>", `{"data":[]}{}`, `{"data":[]} x`,
		`{}`, `{"data":null}`, `{"data":{}}`, `{"status":"error","data":[]}`, `{"status":"success"}`,
		`{"status":"error","error":{"errors":[{"messageCode":"NOT_FOUND"}]}}`,
		`{"data":[{"popularity":5}]}`, `{"data":[{"name":"","popularity":5}]}`, `{"data":[{"name":7,"popularity":5}]}`,
		`{"data":[{"name":"aquarelas","popularity":101}]}`, `{"data":[{"name":"aquarelas","popularity":-1}]}`,
		`{"data":[{"name":"aquarelas","popularity":1.5}]}`, `{"data":[{"name":"aquarelas","popularity":"12"}]}`,
		`{"data":[{"name":"aquarelas","popularity":1e1}]}`,
	} {
		if rows, err := ParseKeywordPopularity([]byte(bad), keywordQuery); err == nil {
			t.Error("accepted", bad, rows)
		}
	}
}

func TestAdsCookie(t *testing.T) {
	for _, bad := range []string{"", " ", "Cookie:", "no-pairs", "a=b\r\nX-Injected: 1", "a=b\x00", "a=ş", "=value", strings.Repeat("a=b; ", 7000)} {
		if ValidateAdsCookie(bad) == nil {
			t.Error("accepted cookie", len(bad))
		}
	}
	for _, good := range []string{syntheticCookie, "Cookie: " + syntheticCookie, "cookie:a=b"} {
		if err := ValidateAdsCookie(good); err != nil {
			t.Error(err)
		}
	}
}

func TestAdsKeywordPopularitySingleRoundTrip(t *testing.T) {
	const raw = "\n raw response \x00 before parsing "
	for _, status := range []int{200, 302, 400, 401, 403, 404, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != `{"storefronts":["BR"],"terms":["galeria online","aquarelas","fotógrafo"]}` ||
					r.Method != http.MethodPost || r.URL.RawQuery != "adamId=42" ||
					r.Header.Get("Cookie") != syntheticCookie || r.Header.Get("Authorization") != "" ||
					r.Header.Get("X-XSRF-TOKEN-CM") != "fixture-xsrf-value-0123456789abcdef" ||
					r.Header.Get("Origin") != "https://app-ads.apple.com" || r.Header.Get("Referer") != "https://app-ads.apple.com/" ||
					r.Header.Get("X-Requested-With") != "XMLHttpRequest" || r.Header.Get("Accept-Encoding") != "identity" ||
					r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
					t.Error("unexpected keyword request")
				}
				w.Header().Set("Location", "https://idmsa.apple.com/signin")
				w.Header().Set("Set-Cookie", "myacinfo=rotated-session-value-0123456789")
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "17")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, raw)
			})
			local := client.transport
			client.transport = testTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "https://app-ads.apple.com/cm/api/v2/keywords/popularities?adamId=42" {
					t.Fatal("unexpected endpoint")
				}
				if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 30*time.Second {
					t.Fatal("missing or excessive deadline")
				}
				return local.RoundTrip(req)
			})
			got, err := client.AdsKeywordPopularity(t.Context(), "Cookie: "+syntheticCookie, keywordQuery)
			if err != nil || calls.Load() != 1 || got.Status != status || got.ContentType != "application/json" ||
				got.RetryAfterHeader != "17" || got.RetryAfter != 17*time.Second || string(got.Body) != raw {
				t.Fatal("lost keyword response", err, calls.Load(), got.Status)
			}
		})
	}
}

func TestAdsKeywordPopularityRejectsInvalidInput(t *testing.T) {
	client := &Client{transport: testTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached transport")
		return nil, nil
	})}
	if _, err := client.AdsKeywordPopularity(t.Context(), "a=b\r\nHost: evil", keywordQuery); err == nil {
		t.Fatal("accepted header injection")
	}
	if _, err := client.AdsKeywordPopularity(t.Context(), syntheticCookie, KeywordQuery{App: 1, Country: "BR"}); err == nil {
		t.Fatal("accepted empty query")
	}
}

func TestAdsKeywordPopularityCredentialsStayPrivate(t *testing.T) {
	for _, echo := range []string{syntheticSession, `fixture-session-v\u0061lue-0123456789abcdef`, `fixture-xsrf-v\u0061lue-0123456789abcdef`} {
		client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", syntheticSession)
			w.Header().Set("Retry-After", syntheticSession)
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"debug":"`+echo+`"}`)
		})
		got, err := client.AdsKeywordPopularity(t.Context(), syntheticCookie, keywordQuery)
		if err == nil || strings.Contains(err.Error(), syntheticSession) || got.Status != 403 ||
			len(got.Body) != 0 || got.ContentType != "" || got.RetryAfterHeader != "" {
			t.Fatal("reflected session must be withheld")
		}
	}
	// A short, non-secret cookie value may legitimately appear in an answer.
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"name":"BR","popularity":5}]}`)
	})
	if got, err := client.AdsKeywordPopularity(t.Context(), syntheticCookie, keywordQuery); err != nil || len(got.Body) == 0 {
		t.Fatal("withheld an answer without credentials", err)
	}
	client.transport = testTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New(req.Header.Get("Cookie"))
	})
	if _, err := client.AdsKeywordPopularity(t.Context(), syntheticCookie, keywordQuery); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("expected sanitized transport error")
	}
}

func TestAdsKeywordPopularityIncompleteAndLate(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "500")
		_, _ = io.WriteString(w, `{"data":[`)
	})
	got, err := client.AdsKeywordPopularity(t.Context(), syntheticCookie, keywordQuery)
	if !errors.Is(err, io.ErrUnexpectedEOF) || got.Status != 200 || string(got.Body) != `{"data":[` {
		t.Fatal("expected the partial body with an error", err)
	}
	client = &Client{transport: testTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := client.AdsKeywordPopularity(ctx, syntheticCookie, keywordQuery); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// Synthetic examples of Apple Ads denial responses.
const (
	SignedOutBody             = `{"errorMsg":"User is not logged in. Please Refresh","errorCode":"403","internalErrorCode":"REFRESH"}`
	NoOwnedAppBody            = `{"requestID":"fixture","status":"error","error":{"errors":[{"messageCode":"NO_USER_OWNED_APPS_FOUND_CODE","message":"No user owned apps found","field":""}]}}`
	UnsupportedStorefrontBody = `{"requestID":"fixture","status":"error","error":{"errors":[{"messageCode":"INVALID_STOREFRONT","message":"Storefront is not supported","field":"storefronts"}]}}`
	StorefrontFieldOnlyBody   = `{"requestID":"fixture","status":"error","error":{"errors":[{"messageCode":"INVALID_DATA","message":"Invalid value","field":"storefronts[0]"}]}}`
)

func TestAdsKeywordRefusal(t *testing.T) {
	for body, want := range map[string]string{
		SignedOutBody: "signed_out", NoOwnedAppBody: "no_owned_app",
		UnsupportedStorefrontBody: "unsupported_storefront", StorefrontFieldOnlyBody: "unsupported_storefront",
		``: "", `<html>`: "", `{"error":{"errors":[{"messageCode":"OTHER","field":"terms"}]}}`: "", `{"error":"x"}`: "", `[]`: "",
	} {
		if got := AdsKeywordRefusal([]byte(body)); got != want {
			t.Fatal(body, got)
		}
	}
}

func TestMergeAdsCookie(t *testing.T) {
	old := "Cookie: a=1; session=old-value; gone=x"
	got := MergeAdsCookie(old, []*http.Cookie{
		{Name: "session", Value: "new-value"}, {Name: "gone", MaxAge: -1}, {Name: "added", Value: "2"},
		{Name: "past", Value: "x", Expires: time.Now().Add(-time.Hour)}, {Name: "empty"}, nil,
	})
	if got != "a=1; session=new-value; added=2" {
		t.Fatal(got)
	}
	if got := MergeAdsCookie(old, nil); got != "a=1; session=old-value; gone=x" {
		t.Fatal(got)
	}
	// A result that is no longer a usable header keeps the old value.
	if got := MergeAdsCookie("a=1", []*http.Cookie{{Name: "a", MaxAge: -1}}); got != "a=1" {
		t.Fatal(got)
	}
	if got := MergeAdsCookie("a=1", []*http.Cookie{{Name: "b", Value: "line\nbreak"}}); got != "a=1" {
		t.Fatal(got)
	}
}
