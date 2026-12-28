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

const syntheticBearer = "fixture-only.token_~+/=="

func TestAdsPopularityRejectsInvalidInput(t *testing.T) {
	client := &Client{transport: testTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached transport")
		return nil, nil
	})}
	for _, tc := range []struct {
		account int64
		token   string
	}{
		{0, syntheticBearer}, {-1, syntheticBearer}, {1, ""}, {1, " "}, {1, "Bearer abc"},
		{1, "bad\r\nX-Header: abc"}, {1, "abc\t"}, {1, "abc\x00"}, {1, "a=b"}, {1, "==="},
	} {
		if err := ValidateAdsAuth(tc.account, tc.token); err == nil {
			t.Error("expected invalid credentials")
		}
		if _, err := client.AdsPopularity(t.Context(), tc.account, tc.token, []byte("{}")); err == nil {
			t.Error("invalid credential accepted")
		}
	}
	for _, body := range []string{"", " ", "null", "[]", "{", "{}{}"} {
		if _, err := client.AdsPopularity(t.Context(), 1, syntheticBearer, []byte(body)); err == nil {
			t.Error("invalid query accepted")
		}
	}
}

func TestAdsPopularitySingleRoundTrip(t *testing.T) {
	const query = ` {"pagination":{"offset":0,"pageSize":1}} `
	const body = "\n raw response \x00 before parsing "
	for _, status := range []int{200, 307, 401, 403, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != query || r.Method != http.MethodPost ||
					r.Header.Get("Authorization") != "Bearer "+syntheticBearer ||
					r.Header.Get("X-AP-Context") != "adAccountId=9007199254740993" ||
					r.Header.Get("Accept-Encoding") != "identity" ||
					r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
					t.Error("unexpected report request")
				}
				w.Header().Set("Location", "/redirect")
				w.Header().Set("Authorization", r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "17")
				w.Header().Set("RateLimit-Limit", "100")
				w.Header().Set("RateLimit-Remaining", "0")
				w.Header().Set("RateLimit-Reset", "23")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
			})
			local := client.transport
			client.transport = testTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "https://api.ads.apple.com/v1/insights/apps/search-term-popularity/query" {
					t.Fatal("unexpected endpoint")
				}
				if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 20*time.Second {
					t.Fatal("missing or excessive deadline")
				}
				return local.RoundTrip(req)
			})
			got, err := client.AdsPopularity(t.Context(), 9007199254740993, syntheticBearer, []byte(query))
			if err != nil || calls.Load() != 1 || got.Status != status || got.ContentType != "application/json" ||
				got.RetryAfterHeader != "17" || got.RetryAfter != 17*time.Second || string(got.Body) != body ||
				got.Limit == nil || *got.Limit != 100 || got.Remaining == nil || *got.Remaining != 0 ||
				got.Reset == nil || *got.Reset != 23 {
				t.Fatal("lost Ads response or quota metadata", err)
			}
		})
	}
}

func TestAdsPopularityIncompleteResponse(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("RateLimit-Limit", "9223372036854775808")
		w.Header().Set("RateLimit-Remaining", "-1")
		w.Header().Add("RateLimit-Reset", "2")
		w.Header().Add("RateLimit-Reset", "3")
		w.Header().Set("Content-Length", "500")
		_, _ = io.WriteString(w, "partial")
	})
	got, err := client.AdsPopularity(t.Context(), 1, syntheticBearer, []byte("{}"))
	if !errors.Is(err, io.ErrUnexpectedEOF) || got.Status != 200 || string(got.Body) != "partial" ||
		got.Limit != nil || got.Remaining != nil || got.Reset != nil {
		t.Fatal("expected partial body and no usable rate limits", err)
	}
}

func TestAdsPopularityCredentialsStayPrivate(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		echo := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", echo)
		w.Header().Set("Retry-After", echo)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, echo)
	})
	got, err := client.AdsPopularity(t.Context(), 1, syntheticBearer, []byte("{}"))
	if err == nil || strings.Contains(err.Error(), syntheticBearer) || got.Status != 401 ||
		len(got.Body) != 0 || got.ContentType != "" || got.RetryAfterHeader != "" ||
		got.Limit != nil || got.Remaining != nil || got.Reset != nil {
		t.Fatal("reflected credentials must be withheld")
	}
	client.transport = testTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New(req.Header.Get("Authorization"))
	})
	if _, err := client.AdsPopularity(t.Context(), 1, syntheticBearer, []byte("{}")); err == nil || strings.Contains(err.Error(), syntheticBearer) {
		t.Fatal("expected sanitized transport error")
	}
}

func TestAdsPopularityDeadline(t *testing.T) {
	client := &Client{transport: testTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := client.AdsPopularity(ctx, 1, syntheticBearer, []byte("{}")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestAdsTokenEscapedInReport(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"result":{"rows":[{"searchTerm":"\u0066ixture-only.token_~+\/=="}]}}`)
	})
	got, err := client.AdsPopularity(t.Context(), 1, syntheticBearer, []byte("{}"))
	if err == nil || len(got.Body) != 0 {
		t.Fatal("escaped credential was not withheld")
	}
}
