package main

import (
	"strings"
	"testing"
	"time"
)

func TestCatalogOptions(t *testing.T) {
	o, err := parseAppOptions("lookup", []string{"91", "--country", "AT"})
	if err != nil || o.q.IDs[0] != 91 || o.wait != 45*time.Second || o.q.Locale != "" {
		t.Fatal(o, err)
	}
	o, err = parseAppOptions("changes", []string{"91", "--country", "AUT", "--locale", "en-GB", "--field", "/x/price", "--watch", "42"})
	if err != nil || o.watchID != 42 || o.field != "/x/price" || o.wait != 0 {
		t.Fatal(o, err)
	}
	for _, args := range []string{
		"lookup 1", "lookup 0 --country US", "lookup 1 --country AT --locale tr", "lookup 1 --country US --wait -1s",
		"lookup 1 --country US --wait 3m", "lookup-track 1 --country GB extra", "changes 1 --country GB --watch -1",
		"app 1 --country GB --wait 2s", "lookup-pause 1 --country XX",
	} {
		a := strings.Fields(args)
		if _, err = parseAppOptions(a[0], a[1:]); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}
