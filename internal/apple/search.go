// Package apple builds and fetches App Store searches and lookups. Parsing is a separate
// operation so the caller can persist the original body before inspecting it.
package apple

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	searchEndpoint = "https://itunes.apple.com/search"
	maxBodySize    = 16 << 20
	// MaxResults is the documented iTunes Search API ceiling per request.
	MaxResults = 200
)

type Query struct {
	Term, Country, Locale, Language string
}

func (q Query) URL() string {
	q, err := q.Resolve()
	if err != nil {
		return ""
	}
	return q.url()
}

func (q Query) url() string {
	params := url.Values{
		"country": {strings.ToUpper(q.Country)},
		"media":   {"software"},
		"entity":  {"software"},
		"limit":   {strconv.Itoa(MaxResults)},
		"term":    {q.Term},
	}
	if q.Language != "" {
		params.Set("lang", q.Language)
	}
	return searchEndpoint + "?" + params.Encode()
}

type Response struct {
	Status                        int
	Body                          []byte
	RetryAfter                    time.Duration
	RetryAfterHeader              string
	ContentType                   string
	CacheControl, ContentLanguage string
	FreshUntil                    *time.Time
}

type Client struct {
	transport http.RoundTripper
}

func NewClient() *Client {
	return &Client{transport: http.DefaultTransport}
}

// Fetch returns the body for every HTTP status, including redirects and 429.
// On read failure it returns the available prefix together with an error.
func (c *Client) Fetch(ctx context.Context, q Query) (Response, error) {
	q, err := q.Resolve()
	if err != nil {
		return Response{}, err
	}
	return c.get(ctx, q.url())
}

// get only receives fixed Apple endpoints built from validated queries.
func (c *Client) get(ctx context.Context, endpoint string) (Response, error) {
	return c.request(ctx, endpoint, "")
}

func (c *Client) request(ctx context.Context, endpoint, locale string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "application/json")
	if locale != "" {
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Accept-Language", locale)
	}
	// Preserve error bytes even if a server sends malformed gzip content.
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "FindASO/1.0")
	// A single transport round trip never follows redirects to another host.
	sent := time.Now().UTC()
	res, err := c.transport.RoundTrip(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	out := Response{
		Status:           res.StatusCode,
		CacheControl:     strings.Join(res.Header.Values("Cache-Control"), ", "),
		ContentLanguage:  res.Header.Get("Content-Language"),
		FreshUntil:       FreshUntil(res.Header, sent, time.Now().UTC()),
		RetryAfter:       retryAfter(res.Header.Get("Retry-After"), time.Now()),
		RetryAfterHeader: res.Header.Get("Retry-After"),
		ContentType:      res.Header.Get("Content-Type"),
	}
	out.Body, err = readBody(res.Body, maxBodySize)
	return out, err
}

func readBody(r io.Reader, limit int) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if len(body) > limit {
		return body[:limit], fmt.Errorf("Apple response exceeded %d bytes", limit)
	}
	return body, err
}

func retryAfter(value string, now time.Time) time.Duration {
	const maxDelay = 24 * time.Hour
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return min(maxDelay, time.Duration(seconds)*time.Second)
	}
	if until, err := http.ParseTime(value); err == nil && until.After(now) {
		return min(maxDelay, until.Sub(now))
	}
	return 0
}

type Result struct {
	TrackID  int64           `json:"trackId"`
	Name     string          `json:"trackName"`
	BundleID string          `json:"bundleId"`
	Artist   string          `json:"artistName"`
	Raw      json.RawMessage `json:"-"`
}

// Parse keeps the array in its original order. Reject the whole measurement
// if any item lacks an identity, since skipping one would change later ranks.
func Parse(body []byte) ([]Result, error) {
	var page struct {
		Count   *int            `json:"resultCount"`
		Results json.RawMessage `json:"results"`
	}
	if !utf8.Valid(body) {
		return nil, errors.New("invalid UTF-8 in Apple response")
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("invalid Apple response: %w", err)
	}
	if page.Count == nil || *page.Count < 0 || *page.Count > MaxResults {
		return nil, errors.New("missing or invalid Apple resultCount")
	}
	// Bound allocations even for an array containing millions of small items.
	dec := json.NewDecoder(bytes.NewReader(page.Results))
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return nil, errors.New("missing or invalid Apple results array")
	}
	results := make([]Result, *page.Count)
	for i := range results {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("missing Apple result at position %d: %w", i+1, err)
		}
		if err := json.Unmarshal(raw, &results[i]); err != nil {
			return nil, fmt.Errorf("invalid Apple result at position %d: %w", i+1, err)
		}
		if results[i].TrackID <= 0 {
			return nil, fmt.Errorf("invalid Apple trackId at position %d", i+1)
		}
		results[i].Raw = raw
	}
	if dec.More() {
		return nil, errors.New("more Apple results than reported in resultCount")
	}
	return results, nil
}
