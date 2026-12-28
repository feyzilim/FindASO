package apple

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProduct(t *testing.T) {
	const url = "https://apps.apple.com/br/app/example/id123"
	p := ProductPage{123, "BR", "pt-BR", "Example & More", url + "?uo=4"}
	if p.URL() != url {
		t.Fatal(p.URL())
	}
	for _, link := range []string{url + "4", url + "/api", strings.Replace(url, "br", "us", 1), strings.Replace(url, "example", "%2e%2e", 1), strings.Replace(url, "apps.apple.com", "invalid.example", 1)} {
		bad := p
		bad.Link = link
		if bad.URL() != "" {
			t.Error(link)
		}
	}
	const valid = `<html lang="pt-BR"><link rel="canonical" href="` + url + `"><h1><span>Example &amp; More</span></h1> <p class="subtitle svelte-1">Galeria &amp; IA</p><p class="subtitle">Wrong</p>`
	if sub, lang, ok := p.Subtitle([]byte(valid)); !ok || sub != "Galeria & IA" || lang != "pt-BR" {
		t.Fatal(sub, lang, ok)
	}
	if sub, _, ok := p.Subtitle([]byte(strings.Replace(valid, "Galeria &amp; IA", "", 1))); !ok || sub != "" {
		t.Fatal(sub, ok)
	}
	for _, v := range []string{"", valid[:40], strings.Replace(valid, "pt-BR", "en-US", 1), strings.Replace(valid, "Example", "Other", 1), strings.Replace(valid, "id123", "id12", 1), strings.Replace(valid, "subtitle", "other", 1)} {
		if _, _, ok := p.Subtitle([]byte(v)); ok {
			t.Fatal(v)
		}
	}
	calls := 0
	c := Client{transport: testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Accept-Language") != "pt-BR" || r.URL.String() != url {
			t.Fatal(r)
		}
		return &http.Response{StatusCode: 301, Header: http.Header{"Location": {"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader("redirect"))}, nil
	})}
	resp, err := c.Product(t.Context(), p)
	if err != nil || calls != 1 || resp.Status != 301 || string(resp.Body) != "redirect" {
		t.Fatal(resp, err, calls)
	}
}
