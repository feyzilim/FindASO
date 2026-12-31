package apple

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// AdsKeywordsURL is the endpoint the Apple Ads web console uses for the
// popularity column of its keyword table. Apple does not document it. It
// answers for any term in one storefront, unlike the monthly report.
const AdsKeywordsURL = "https://app-ads.apple.com/cm/api/v2/keywords/popularities"

// MaxKeywordTerms bounds one request. The console itself asks in small batches.
const MaxKeywordTerms = 100

// KeywordQuery asks for the current score of chosen terms in one storefront.
// App is an App Store ID that belongs to the signed-in Apple Ads account. It
// only gives the request a context and does not change the scores.
type KeywordQuery struct {
	App     int64    `json:"app"`
	Country string   `json:"country"`
	Terms   []string `json:"terms"`
}

// Resolve stores terms in the spelling used everywhere else and drops
// repeats that compare equal, keeping the first.
func (q KeywordQuery) Resolve() (KeywordQuery, error) {
	if q.App <= 0 {
		return q, errors.New("expected a positive App Store ID for --app")
	}
	sf, err := Storefront(q.Country)
	if err != nil {
		return q, errors.New("expected an Apple storefront country")
	}
	q.Country = sf.Country
	seen := make(map[string]bool, len(q.Terms))
	terms := make([]string, 0, len(q.Terms))
	for _, term := range q.Terms {
		// Lowercasing can lengthen a term. Measure the stored spelling so
		// that resolving an already resolved query gives the same answer.
		if !popularityTerm(term) {
			return q, errors.New("expected nonblank UTF-8 search terms without control characters, up to 200 bytes")
		}
		term = AdsKeyword(strings.Join(strings.Fields(term), " "), q.Country)
		if len(term) > 200 {
			return q, errors.New("expected nonblank UTF-8 search terms without control characters, up to 200 bytes")
		}
		if key := KeywordKey(term); !seen[key] {
			seen[key] = true
			terms = append(terms, term)
		}
	}
	if len(terms) < 1 || len(terms) > MaxKeywordTerms {
		return q, errors.New("expected between 1 and " + strconv.Itoa(MaxKeywordTerms) + " search terms")
	}
	q.Terms = terms
	return q, nil
}

func (q KeywordQuery) URL() string {
	return AdsKeywordsURL + "?adamId=" + strconv.FormatInt(q.App, 10)
}

func (q KeywordQuery) Body() ([]byte, error) {
	q, err := q.Resolve()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err = enc.Encode(struct {
		Storefronts []string `json:"storefronts"`
		Terms       []string `json:"terms"`
	}{[]string{q.Country}, q.Terms})
	return bytes.TrimSpace(buf.Bytes()), err
}

// AdsKeywordRefusal distinguishes missing authentication, app ownership
// errors, and unsupported storefronts. Unknown 400/403 responses remain
// unclassified.
func AdsKeywordRefusal(body []byte) string {
	var page struct {
		InternalErrorCode string `json:"internalErrorCode"`
		Error             struct {
			Errors []struct {
				MessageCode string `json:"messageCode"`
				Field       string `json:"field"`
			} `json:"errors"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &page) != nil {
		return ""
	}
	if page.InternalErrorCode == "REFRESH" {
		return "signed_out"
	}
	for _, e := range page.Error.Errors {
		if e.MessageCode == "NO_USER_OWNED_APPS_FOUND_CODE" {
			return "no_owned_app"
		}
		if strings.Contains(strings.ToLower(e.Field), "storefront") ||
			strings.Contains(strings.ToUpper(e.MessageCode), "STOREFRONT") {
			return "unsupported_storefront"
		}
	}
	return ""
}

// SignInPage is the parse error for an HTML page where data was expected.
// Apple Ads serves its sign-in page with status 200 once a session ends.
const SignInPage = "Apple Ads returned a page instead of data, the web session has probably ended"

// MergeAdsCookie applies the Set-Cookie values of an answer to a Cookie
// header, as a browser would. It returns the old header when the result
// would not be a usable one.
func MergeAdsCookie(cookie string, updates []*http.Cookie) string {
	cookie, _, err := adsCookie(cookie)
	if err != nil || len(updates) == 0 {
		return cookie
	}
	type pair struct{ name, value string }
	var pairs []pair
	for _, p := range strings.Split(cookie, ";") {
		if name, value, ok := strings.Cut(strings.TrimSpace(p), "="); ok && name != "" {
			pairs = append(pairs, pair{name, value})
		}
	}
	for _, u := range updates {
		if u == nil || u.Name == "" {
			continue
		}
		gone := u.MaxAge < 0 || u.Value == "" || (!u.Expires.IsZero() && u.Expires.Before(time.Now()))
		kept := pairs[:0]
		for _, p := range pairs {
			if p.name != u.Name {
				kept = append(kept, p)
			}
		}
		pairs = kept
		if !gone {
			pairs = append(pairs, pair{u.Name, u.Value})
		}
	}
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.name + "=" + p.value
	}
	merged := strings.Join(parts, "; ")
	if ValidateAdsCookie(merged) != nil {
		return cookie
	}
	return merged
}

// KeywordRow is Apple's answer for one requested term. Apple reports 5 for
// every term below its measurable range, so 5 is a floor, not a count.
type KeywordRow struct {
	Term  string `json:"term"`
	Score *int   `json:"score"`
}

// ParseKeywordPopularity validates the whole answer before returning any row.
// Rows are returned in request order. Terms Apple did not answer are absent,
// and names that were not requested are ignored.
func ParseKeywordPopularity(data []byte, q KeywordQuery) ([]KeywordRow, error) {
	q, err := q.Resolve()
	if err != nil {
		return nil, err
	}
	var page struct {
		Status *string `json:"status"`
		Data   *[]struct {
			Name       *string         `json:"name"`
			Popularity json.RawMessage `json:"popularity"`
		} `json:"data"`
	}
	if bytes.HasPrefix(bytes.TrimLeft(data, "\ufeff \t\r\n"), []byte("<")) {
		return nil, errors.New(SignInPage)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err = dec.Decode(&page); err != nil {
		return nil, errors.New("Apple Ads keyword response is not a JSON object")
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("Apple Ads keyword response has trailing data")
	}
	if page.Status != nil && !strings.EqualFold(*page.Status, "success") {
		return nil, errors.New("Apple Ads keyword response reports a failure")
	}
	if page.Data == nil {
		return nil, errors.New("Apple Ads keyword response has no data list")
	}
	wanted := make(map[string]int, len(q.Terms))
	for i, term := range q.Terms {
		wanted[KeywordKey(term)] = i
	}
	found := make([]*KeywordRow, len(q.Terms))
	for _, item := range *page.Data {
		if item.Name == nil || !popularityTerm(*item.Name) {
			return nil, errors.New("Apple Ads keyword row has no usable name")
		}
		i, ok := wanted[KeywordKey(AdsKeyword(*item.Name, q.Country))]
		if !ok || found[i] != nil {
			continue
		}
		var score *int
		if len(item.Popularity) > 0 && string(item.Popularity) != "null" {
			n, err := strconv.Atoi(string(item.Popularity))
			if err != nil || n < 0 || n > 100 {
				return nil, errors.New("Apple Ads keyword popularity is not an integer from 0 to 100")
			}
			score = &n
		}
		found[i] = &KeywordRow{Term: q.Terms[i], Score: score}
	}
	rows := make([]KeywordRow, 0, len(found))
	for _, row := range found {
		if row != nil {
			rows = append(rows, *row)
		}
	}
	return rows, nil
}

// adsCookie accepts the Cookie header of a signed-in app-ads.apple.com
// session, with or without the header name. It returns the header value and
// the values long enough to be credentials.
func adsCookie(cookie string) (string, []string, error) {
	cookie = strings.TrimSpace(cookie)
	if len(cookie) >= 7 && strings.EqualFold(cookie[:7], "cookie:") {
		cookie = strings.TrimSpace(cookie[7:])
	}
	if cookie == "" || len(cookie) > 32768 {
		return "", nil, errors.New("expected an Apple Ads web session cookie")
	}
	for i := 0; i < len(cookie); i++ {
		if cookie[i] < 0x20 || cookie[i] > 0x7e {
			return "", nil, errors.New("expected an Apple Ads web session cookie")
		}
	}
	var secrets []string
	pairs := 0
	for _, pair := range strings.Split(cookie, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || name == "" {
			continue
		}
		pairs++
		if value = strings.Trim(value, `"`); len(value) >= 24 {
			secrets = append(secrets, value)
		}
	}
	if pairs == 0 {
		return "", nil, errors.New("expected an Apple Ads web session cookie")
	}
	return cookie, secrets, nil
}

func ValidateAdsCookie(cookie string) error {
	_, _, err := adsCookie(cookie)
	return err
}

func cookieValue(cookie, name string) string {
	for _, pair := range strings.Split(cookie, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(pair), "="); ok && k == name {
			return v
		}
	}
	return ""
}

// AdsKeywordPopularity issues one request with the caller's own web session.
// The cookie exists only on this request. A redirect to sign-in, 401 or 403
// means the session expired, and is returned as that status without retry.
func (c *Client) AdsKeywordPopularity(ctx context.Context, cookie string, q KeywordQuery) (AdsResponse, error) {
	cookie, secrets, err := adsCookie(cookie)
	if err != nil {
		return AdsResponse{}, err
	}
	body, err := q.Body()
	if err != nil {
		return AdsResponse{}, err
	}
	return c.adsPost(ctx, 30*time.Second, q.URL(), body, secrets, func(h http.Header) {
		h.Set("Cookie", cookie)
		if token := cookieValue(cookie, "XSRF-TOKEN-CM"); token != "" {
			h.Set("X-XSRF-TOKEN-CM", token)
		}
		h.Set("Origin", "https://app-ads.apple.com")
		h.Set("Referer", "https://app-ads.apple.com/")
		h.Set("X-Requested-With", "XMLHttpRequest")
	})
}
