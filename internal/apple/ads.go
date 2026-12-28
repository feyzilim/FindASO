package apple

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const AdsPopularityURL = "https://api.ads.apple.com/v1/insights/apps/search-term-popularity/query"

// AdsResponse preserves the difference between a missing quota header and zero
// remaining calls. Reset is the number of seconds until the quota renews.
type AdsResponse struct {
	Response
	Limit, Remaining, Reset *int64
	// Cookies are the Set-Cookie values of the answer. They are credentials:
	// only a caller that keeps the session may read them, and they are never
	// archived or logged.
	Cookies []*http.Cookie
}

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

// A bearer token is ASCII. Check its JSON escape forms even on a truncated
// response, without parsing or modifying the bytes that reach the archive.
var escapedASCII = regexp.MustCompile(`\\(?:/|u00[0-7][0-9a-fA-F])`)

func reflectsToken(data []byte, token string) bool {
	if bytes.Contains(data, []byte(token)) {
		return true
	}
	if !bytes.ContainsAny(data, "\\") {
		return false
	}
	decoded := escapedASCII.ReplaceAllFunc(data, func(s []byte) []byte {
		if len(s) == 2 {
			return s[1:]
		}
		b, _ := strconv.ParseUint(string(s[4:]), 16, 8)
		return []byte{byte(b)}
	})
	return bytes.Contains(decoded, []byte(token))
}

func ValidateAdsAuth(account int64, token string) error {
	if account <= 0 {
		return errors.New("expected a positive Apple Ads ad account ID")
	}
	if !bearerToken.MatchString(token) {
		return errors.New("expected an Apple Ads access token")
	}
	return nil
}

// AdsPopularity issues one report query. The authorization header exists only
// on this request. RoundTrip never follows redirects or retries a rejected POST.
func (c *Client) AdsPopularity(ctx context.Context, account int64, token string, body []byte) (AdsResponse, error) {
	if err := ValidateAdsAuth(account, token); err != nil {
		return AdsResponse{}, err
	}
	return c.adsPost(ctx, 20*time.Second, AdsPopularityURL, body, []string{token}, func(h http.Header) {
		h.Set("Authorization", "Bearer "+token)
		h.Set("X-AP-Context", "adAccountId="+strconv.FormatInt(account, 10))
	})
}

// adsPost makes one POST. Every value in secrets is checked against the
// headers and body that would reach the archive or a log.
func (c *Client) adsPost(ctx context.Context, timeout time.Duration, url string, body []byte, secrets []string, auth func(http.Header)) (AdsResponse, error) {
	if !json.Valid(body) || bytes.TrimSpace(body)[0] != '{' {
		return AdsResponse{}, errors.New("expected an Apple Ads query object")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return AdsResponse{}, errors.New("cannot build Apple Ads request")
	}
	auth(req.Header)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "FindASO/1.0")
	res, err := c.transport.RoundTrip(req)
	if err != nil {
		return AdsResponse{}, adsTransportError(err)
	}
	defer res.Body.Close()

	reflected := func(data []byte) bool {
		for _, secret := range secrets {
			if reflectsToken(data, secret) {
				return true
			}
		}
		return false
	}
	// Archive only allowlisted headers. Drop any reflected credential before
	// handing data to the caller, including on partial reads and HTTP errors.
	header := func(name string) string {
		values := res.Header.Values(name)
		if len(values) != 1 || reflected([]byte(values[0])) {
			return ""
		}
		return strings.TrimSpace(values[0])
	}
	out := AdsResponse{
		Response: Response{
			Status:           res.StatusCode,
			ContentType:      header("Content-Type"),
			RetryAfterHeader: header("Retry-After"),
		},
		Limit:     adsQuota(header("RateLimit-Limit")),
		Remaining: adsQuota(header("RateLimit-Remaining")),
		Reset:     adsQuota(header("RateLimit-Reset")),
	}
	out.RetryAfter = retryAfter(out.RetryAfterHeader, time.Now())
	out.Cookies = res.Cookies()
	// A value the server has just issued is as secret as the one that was sent.
	for _, c := range out.Cookies {
		if len(c.Value) >= 24 {
			secrets = append(secrets, c.Value)
		}
	}
	out.Body, err = readBody(res.Body, maxBodySize)
	if reflected(out.Body) {
		out.Body = nil
		return out, errors.New("Apple Ads response contained the access credential and was withheld")
	}
	if err != nil {
		return out, adsTransportError(err)
	}
	return out, nil
}

func adsQuota(value string) *int64 {
	n, err := strconv.ParseUint(value, 10, 63)
	if err != nil {
		return nil
	}
	v := int64(n)
	return &v
}

// Never propagate arbitrary transport error text into a command or worker log.
func adsTransportError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, io.ErrUnexpectedEOF):
		return io.ErrUnexpectedEOF
	default:
		return errors.New("Apple Ads network or response read failure")
	}
}
