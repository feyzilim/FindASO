package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Model struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Input  float64 `json:"input_usd_per_million"`
	Output float64 `json:"output_usd_per_million"`
}

type catalogModel struct {
	ID           string                              `json:"id"`
	Name         string                              `json:"name"`
	Created      int64                               `json:"created"`
	Supported    []string                            `json:"supported_parameters"`
	Pricing      struct{ Prompt, Completion string } `json:"pricing"`
	Architecture struct {
		Output []string `json:"output_modalities"`
	} `json:"architecture"`
	Provider struct {
		Max int `json:"max_completion_tokens"`
	} `json:"top_provider"`
}

func (c Client) Models(ctx context.Context) ([]Model, error) {
	r := c.request(ctx, "GET", "models?supported_parameters=structured_outputs", "", nil, 8<<20, 10*time.Second)
	var list struct{ Data []catalogModel }
	if r.Error == "" && json.Unmarshal(r.Body, &list) == nil {
		if models := curate(list.Data); len(models) > 0 {
			return models, nil
		}
	}
	return nil, errors.New("model catalog unavailable")
}

var (
	specialized = regexp.MustCompile(`(^|-)(image|banana|audio|codex|coder|code|codestral|cyber|vision|safeguard|search|multi-agent|legal|customtools|voxtral|vl|ultraspeed|mopd|contributor)(-|$)`)
	unstable    = regexp.MustCompile(`-(preview|beta|exp|experimental|alpha|rc)(-|$)`)
	stamp       = regexp.MustCompile(`-(\d{4}-\d\d-\d\d|\d{4,8}|\d\d-\d\d)$`)
	version     = regexp.MustCompile(`(^|-)([a-z]*?)[0-9]+([.][0-9]+)*([a-z]*)\b`)
)

// Remove release numbers, dates and sizes, keeping distinct usage tiers
// (e.g. Flash vs Flash Lite, Sonnet vs Haiku) within a provider.
func family(slug string) string {
	slug = stamp.ReplaceAllString(slug, "")
	slug = unstable.ReplaceAllString(slug, "-")
	slug = version.ReplaceAllString(slug, "${1}${2}${4}")
	slug = strings.TrimSuffix(slug, "-latest")
	parts := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' })
	return strings.Join(parts, "-")
}

func pricePerMillion(raw string) (float64, bool) {
	n, err := strconv.ParseFloat(raw, 64)
	price := n * 1_000_000
	return price, err == nil && price >= 0 && !math.IsInf(price, 0) && !math.IsNaN(price)
}

func curate(list []catalogModel) []Model {
	type option struct {
		Model
		stable, standard bool
		created          int64
	}
	byFamily := map[string]option{}
	for _, m := range list {
		if !ValidModel(m.ID) || len(m.Name) > 200 || strings.ContainsFunc(m.Name, unicode.IsControl) || !slices.Contains(m.Supported, "structured_outputs") {
			continue
		}
		if len(m.Architecture.Output) > 0 && (len(m.Architecture.Output) != 1 || m.Architecture.Output[0] != "text") || m.Provider.Max > 0 && m.Provider.Max < maxOutputTokens {
			continue
		}
		provider, slug, _ := strings.Cut(m.ID, "/")
		slug, suffix, _ := strings.Cut(slug, ":")
		if suffix != "" && suffix != "free" || specialized.MatchString(slug) {
			continue
		}
		input, ok := pricePerMillion(m.Pricing.Prompt)
		output, ok2 := pricePerMillion(m.Pricing.Completion)
		if !ok || !ok2 {
			continue
		}
		key := provider + "/" + family(slug)
		v := option{Model{m.ID, m.Name, input, output}, !unstable.MatchString(slug), suffix == "", m.Created}
		if old, exists := byFamily[key]; exists {
			switch {
			case v.stable != old.stable:
				if !v.stable {
					continue
				}
			case v.created != old.created:
				if v.created < old.created {
					continue
				}
			case v.standard != old.standard:
				if !v.standard {
					continue
				}
			case len(v.ID) != len(old.ID):
				if len(old.ID) < len(v.ID) {
					continue
				}
			default:
				if old.ID <= v.ID {
					continue
				}
			}
		}
		byFamily[key] = v
	}
	out := make([]Model, 0, len(byFamily))
	for _, v := range byFamily {
		out = append(out, v.Model)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Input != out[j].Input {
			return out[i].Input < out[j].Input
		}
		if out[i].Output != out[j].Output {
			return out[i].Output < out[j].Output
		}
		return out[i].ID < out[j].ID
	})
	return out
}
