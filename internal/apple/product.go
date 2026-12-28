package apple

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

// ProductPage uses the public storefront link from that exact Search
// observation. Neither the caller nor a redirect may choose another host.
type ProductPage struct {
	ID                           int64
	Country, Locale, Title, Link string
}

func (p ProductPage) URL() string {
	sf, err := Storefront(p.Country)
	if err != nil || sf.Country != p.Country || p.ID <= 0 || strings.TrimSpace(p.Title) == "" || len(p.Link) > 2048 {
		return ""
	}
	_, locale, _, err := resolveLocale(p.Country, p.Locale, "")
	if err != nil || locale != p.Locale {
		return ""
	}
	u, err := url.Parse(p.Link)
	if err != nil || u.Scheme != "https" || u.Host != "apps.apple.com" || u.User != nil {
		return ""
	}
	parts := strings.Split(u.Path, "/")
	if len(parts) != 5 || parts[1] != strings.ToLower(p.Country) || parts[2] != "app" || parts[4] != "id"+strconv.FormatInt(p.ID, 10) {
		return ""
	}
	slug := parts[3]
	if slug == "" || slug == "." || slug == ".." || strings.ContainsAny(slug, "\\%?#") || strings.IndexFunc(slug, unicode.IsControl) >= 0 {
		return ""
	}
	u = &url.URL{Scheme: "https", Host: "apps.apple.com", Path: u.Path}
	if locale != sf.Default {
		u.RawQuery = url.Values{"l": {locale}}.Encode()
	}
	return u.String()
}

func (c *Client) Product(ctx context.Context, p ProductPage) (Response, error) {
	endpoint := p.URL()
	if endpoint == "" {
		return Response{}, errors.New("invalid product link")
	}
	return c.request(ctx, endpoint, p.Locale)
}

func attr(t html.Token, key string) string {
	for _, a := range t.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func productText(s string) string { return norm.NFC.String(strings.Join(strings.Fields(s), " ")) }

// Only the first h1 and its immediate sibling are product metadata. Related
// app cards and modal windows also contain classes named "subtitle".
func (p ProductPage) Subtitle(body []byte) (value, lang string, ok bool) {
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 || p.URL() == "" {
		return "", "", false
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	canonical, heading, after, inSub := false, false, false, false
	var text strings.Builder
	for {
		k := z.Next()
		if k == html.ErrorToken {
			break
		}
		t := z.Token()
		if k == html.CommentToken {
			continue
		}
		if inSub {
			if k == html.TextToken {
				text.WriteString(t.Data)
				continue
			}
			if k != html.EndTagToken || t.Data != "p" {
				break
			}
			value = productText(text.String())
			// An absent element is unknown. An explicit empty element is observed.
			if utf8.RuneCountInString(value) > 120 {
				break
			}
			return value, lang, true
		}
		if after {
			if k == html.TextToken && strings.TrimSpace(t.Data) == "" {
				continue
			}
			if k != html.StartTagToken || t.Data != "p" || !strings.Contains(" "+strings.Join(strings.Fields(attr(t, "class")), " ")+" ", " subtitle ") {
				break
			}
			inSub = true
			text.Reset()
			continue
		}
		if heading {
			if k == html.TextToken {
				text.WriteString(t.Data)
			}
			if k == html.EndTagToken && t.Data == "h1" {
				if productText(text.String()) != productText(p.Title) {
					break
				}
				heading = false
				after = true
			}
			continue
		}
		if k != html.StartTagToken && k != html.SelfClosingTagToken {
			continue
		}
		switch t.Data {
		case "html":
			lang = attr(t, "lang")
		case "link":
			if attr(t, "rel") == "canonical" {
				target := p
				target.Link = attr(t, "href")
				canonical = target.URL() != ""
			}
		case "h1":
			if !canonical || !(strings.EqualFold(lang, p.Locale) || (!strings.Contains(p.Locale, "-") && strings.HasPrefix(strings.ToLower(lang), strings.ToLower(p.Locale)+"-"))) {
				return "", "", false
			}
			heading = true
		}
	}
	return "", "", false
}
