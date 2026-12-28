package openrouter

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestCatalogAndCredentialHandling(t *testing.T) {
	key := "sk-or-test-synthetic-abcdef"
	body := `{"data":[{"id":"test/basic","name":"Basic","supported_parameters":["tools"]},{"id":"test/good","pricing":{"prompt":"0.0000002","completion":"0.000001"},"name":"Good","supported_parameters":["structured_outputs"]}]}`
	status := 200
	c := Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "openrouter.ai" || r.URL.Scheme != "https" {
			t.Error("host")
		}
		if r.Method == "GET" && r.Header.Get("Authorization") != "" {
			t.Error("secret in catalog")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	m, err := c.Models(t.Context())
	if err != nil || len(m) != 1 || m[0].ID != "test/good" {
		t.Fatal(m, err)
	}
	body = key
	if r := c.Generate(t.Context(), key, []byte("{}")); r.Error != "credential_echo" || r.Body != nil {
		t.Fatal("credential echo")
	}
	body = "invalid"
	for code, want := range map[int]string{302: "provider", 401: "unauthorized", 402: "credits", 429: "rate_limit"} {
		status = code
		if r := c.Generate(t.Context(), key, nil); r.Error != want {
			t.Fatal(r.Error)
		}
	}
	for _, v := range []string{"", body, `{"choices":[{"finish_reason":"length","message":{"content":"{}"}}]}`, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[\"valid\"],\"score\":90}"}}]}`} {
		if _, err := Parse([]byte(v)); err == nil {
			t.Fatal("accepted invalid output")
		}
	}
}

func TestCatalogPicksCurrentTextModelAndShowsPrice(t *testing.T) {
	model := func(id string, created int64) catalogModel {
		var m catalogModel
		m.ID = id
		m.Created = created
		m.Pricing.Prompt = "0.00000025"
		m.Pricing.Completion = "0.000002"
		m.Supported = []string{"structured_outputs"}
		return m
	}
	var items []catalogModel
	for i, id := range []string{"x/gpt-4.1-mini", "x/gpt-5-mini", "x/gpt-5.1-mini", "x/gpt-5.1-mini:batch", "x/gpt-5.1-mini:tee", "x/gpt-6-mini-preview", "x/gpt-6.2-image", "x/gpt-5.2-nano", "x/gpt-5.2-nano:free", "x/claude-3.5-sonnet", "x/claude-sonnet-4.6", "x/gemini-3-flash", "x/gemini-3-flash-lite", "x/gemini-3.5-flash", "x/gemini-3.5-flash-2026-01-01"} {
		items = append(items, model(id, int64(i)))
	}
	items[8].Created = items[7].Created
	bad := model("x/bad", 500)
	bad.Pricing.Prompt = "-1"
	out := curate(append(items, bad))
	if len(out) != 5 {
		t.Fatal(out)
	}
	for i, id := range []string{"x/claude-sonnet-4.6", "x/gemini-3-flash-lite", "x/gemini-3.5-flash-2026-01-01", "x/gpt-5.1-mini", "x/gpt-5.2-nano"} {
		if out[i].ID != id || out[i].Input != 0.25 || out[i].Output != 2 {
			t.Fatal(out)
		}
	}
}
