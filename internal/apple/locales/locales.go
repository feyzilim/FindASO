// Package locales describes App Store Connect metadata localizations by
// storefront. These are independent of the Search API's language parameter
// and the language ultimately shown on a particular device.
package locales

import (
	"slices"

	"golang.org/x/text/language"
)

const SourceURL = "https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/"

type Storefront struct {
	Country    string   `json:"country"`
	ISO3       string   `json:"iso3"`
	Name       string   `json:"name"`
	Default    string   `json:"default_locale"`
	Additional []string `json:"additional_locales"`
}

// market is only used to build the checked-in table. Apple uses the
// nonstandard code XKS for Kosovo. Preserve it alongside the local XK code.
func market(iso3, name, primary string, additional ...string) Storefront {
	country := "XK"
	if iso3 != "XKS" {
		country = language.MustParseRegion(iso3).String()
	}
	if additional == nil {
		additional = []string{}
	}
	return Storefront{country, iso3, name, primary, additional}
}

// All returns an independent copy in Apple's listing order.
func All() []Storefront {
	all := slices.Clone(storefronts)
	for i := range all {
		all[i].Additional = slices.Clone(all[i].Additional)
	}
	return all
}

// Lookup takes an uppercase two-letter storefront code. Unlisted regions
// have no inferred default, even when they have a valid ISO code.
func Lookup(country string) (Storefront, bool) {
	for _, s := range storefronts {
		if s.Country == country {
			s.Additional = slices.Clone(s.Additional)
			return s, true
		}
	}
	return Storefront{}, false
}

// Supports expects a canonical App Store Connect locale shortcode.
func (s Storefront) Supports(locale string) bool {
	return locale != "" && (locale == s.Default || slices.Contains(s.Additional, locale))
}
