package archive

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"findaso/internal/apple"
)

func TestPersistAppleRetriesSaveWithSameReceiptAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	body := []byte{0xff, 0, 0x20}
	until := time.Now().Add(25 * time.Hour)
	resp := apple.Response{
		Status: 200, Body: body, ContentType: "application/json", CacheControl: "max-age=90000",
		ContentLanguage: "de", FreshUntil: &until,
	}
	var first time.Time
	var calls int
	wait, err := PersistApple(ctx, "lookup", 1, 2, resp, context.DeadlineExceeded,
		func(ctx context.Context, rec Response, transient bool, delay time.Duration) (time.Duration, error) {
			calls++
			if ctx.Err() != nil || !transient || delay != 0 || rec.ErrorMessage != "request timed out" ||
				rec.ReceivedAt.IsZero() || rec.Status != 200 || !bytes.Equal(body, rec.Body) ||
				rec.ContentType != resp.ContentType || rec.CacheControl != resp.CacheControl ||
				rec.ContentLanguage != "de" || rec.FreshUntil == nil || !rec.FreshUntil.Equal(until) {
				t.Fatalf("lost response metadata or body on save %d", calls)
			}
			if calls == 1 {
				first = rec.ReceivedAt
				return 0, errors.New("interrupted save")
			}
			if !first.Equal(rec.ReceivedAt) {
				t.Fatal("save retry changed receipt time")
			}
			return 5 * time.Second, nil
		})
	if err != nil || wait != 5*time.Second || calls != 2 {
		t.Fatal(err, wait, calls)
	}
}

func TestPersistAppleErrorPolicy(t *testing.T) {
	for _, tc := range []struct {
		status    int
		err       error
		transient bool
		message   string
	}{
		{0, errors.New("connect failed for https://example.org/?term=private"), true, "network or response read failure"},
		{200, nil, false, ""},
		{302, nil, false, "Apple HTTP 302"},
		{404, nil, false, "Apple HTTP 404"},
		{408, nil, true, "Apple HTTP 408"},
		{429, nil, true, "Apple HTTP 429"},
		{503, nil, true, "Apple HTTP 503"},
	} {
		resp := apple.Response{Status: tc.status, RetryAfter: 70 * time.Second, RetryAfterHeader: "70"}
		_, err := PersistApple(t.Context(), "search", 1, 2, resp, tc.err,
			func(_ context.Context, rec Response, transient bool, delay time.Duration) (time.Duration, error) {
				if rec.Status != tc.status || transient != tc.transient || rec.ErrorMessage != tc.message ||
					rec.RetryAfterHeader != resp.RetryAfterHeader || delay != resp.RetryAfter {
					t.Fatalf("wrong error policy for HTTP %d", tc.status)
				}
				return 0, nil
			})
		if err != nil {
			t.Fatal(err)
		}
	}
}
