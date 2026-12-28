package main

import (
	"io"
	"strings"
	"testing"

	"findaso/internal/search"
)

func TestDiscoveryOptionsForOneApp(t *testing.T) {
	for _, action := range []string{"once", "enable", "history", "preview", "disable"} {
		d, err := discoveryOptions(action, []string{"--country", "AT", "--app=091", "--locale", "de-DE"})
		if err != nil || d.TrackID != 91 || d.Country != "AT" || d.Locale != "de-DE" || d.Limit != 10 {
			t.Fatal(action, d, err)
		}
	}
	d, err := discoveryOptions("list", []string{"--app", "9223372036854775807"})
	if err != nil || d.TrackID != 9223372036854775807 {
		t.Fatal(d, err)
	}
	d, err = discoveryOptions("once", []string{"--app", "12345678901", "--country", "TR", "--limit", "5"})
	if err != nil || d.TrackID != 12345678901 || d.Limit != 5 {
		t.Fatal(d, err)
	}
}

func TestDiscoveryRequiresExactlyOneApp(t *testing.T) {
	for _, action := range []string{"list", "preview", "once", "enable", "disable", "history"} {
		for _, bad := range []string{
			"", "--app", "--app=", "--app 0", "--app -1", "--app +1", "--app xyz", "--app 0x11",
			"--app 9223372036854775808", "--app 7,8", "--app 7 8", "--app=7 --app 7", "--app 7 --app=8",
		} {
			args := []string{action}
			if action != "list" {
				args = append(args, "--country", "US")
			}
			args = append(args, strings.Fields(bad)...)
			if err := discoveryCommand(t.Context(), nil, args, io.Discard); err == nil || !strings.Contains(err.Error(), "--app") {
				t.Fatal(args, err)
			}
		}
	}
}

func TestLargeDiscoveryOptions(t *testing.T) {
	for _, action := range []string{"preview", "once", "enable"} {
		d, err := discoveryOptions(action, []string{"--app", "91", "--country", "BR", "--limit", "850"})
		if err != nil || d.Limit != 850 {
			t.Fatal(d, err)
		}
		d, err = discoveryOptions(action, []string{"--app", "91", "--country", "BR", "--unlimited"})
		if err != nil || d.Limit != 0 {
			t.Fatal(d, err)
		}
	}
	p, err := discoveryOptions("history", []string{"--app", "91", "--country", "BR", "--limit", "100", "--offset", "50"})
	if err != nil || p.Offset != 50 || p.Limit != 100 {
		t.Fatal(p, err)
	}
}

func TestBadDiscoveryCommandsStayOffline(t *testing.T) {
	for _, args := range [][]string{
		nil, {"start", "--app", "1", "--country", "US"}, {"once", "--app", "1"}, {"list", "--app", "1", "extra"},
		{"list", "--app", "1", "--country", "US"}, {"list", "--app", "1", "--locale", "tr"}, {"list", "--app", "1", "--limit", "1"},
		{"enable", "--app", "1", "--country", "AT", "--locale", "tr"},
		{"disable", "--app", "1", "--country", "US", "--limit", "3"}, {"once", "--app", "1", "--country", "US", "--limit", "-1"},
		{"once", "--app", "1", "--country", "TR", "--limit", "0"}, {"enable", "--app", "1", "--country", "US", "--limit", "10", "--unlimited"},
		{"once", "--app", "1", "--country", "US", "--limit", "2147483648"},
		{"history", "--app", "1", "--country", "US", "--unlimited"}, {"history", "--app", "1", "--country", "US", "--offset", "-1"},
		{"history", "--app", "1", "--country", "US", "--limit", "0"}, {"preview", "--app", "1", "--country", "ZZ"},
		{"enable", "--app", "1", "--country", "US", "--unexpected"},
	} {
		if discoveryCommand(t.Context(), &search.Service{}, args, io.Discard) == nil {
			t.Fatal(args)
		}
	}
}
