package main

import (
	"testing"
	"time"
)

func TestOptions(t *testing.T) {
	q, opts, w, err := options("track", []string{"--term", "fatura takip", "--country", "TR"})
	if err != nil || opts.Every != 24*time.Hour || opts.Lookup || w != 0 || q.Term != "fatura takip" || q.Language != "" {
		t.Fatal(q, opts, w, err)
	}
	for _, tc := range [][]string{{"--limit", "0"}, {"--limit", "201"}, {"--every", "0"}, {"--every", "6h"}, {"--lang", "en_us", "--locale", "en-US"}, {"--wait", "3m"}, {"--wait", "-1s"}, {"extra"}} {
		if _, _, _, err := options("track", tc); err == nil {
			t.Fatal(tc)
		}
	}
	if _, _, err := parseIDs("results", []string{"-1"}); err == nil {
		t.Fatal("accepted negative id")
	}
	if _, _, err := parseIDs("ranks", []string{"50", "9999"}); err == nil {
		t.Fatal("accepted too many")
	}
}

func TestKeywordCommandsDoNotAcceptDisplayLimit(t *testing.T) {
	for _, command := range []string{"search", "track"} {
		if _, _, _, err := options(command, []string{"--term", "notlar", "--country", "TR", "--limit", "10"}); err == nil {
			t.Fatalf("%s accepted --limit", command)
		}
	}
	for _, args := range [][]string{{}, {"1", "--limit", "10"}, {"5", "--limit=200"}, {"1", "20"}, {"-1"}} {
		if _, _, err := parseIDs("results", args); err == nil {
			t.Fatal("invalid result arguments", args)
		}
	}
	if id, _, err := parseIDs("results", []string{"5"}); err != nil || id != 5 {
		t.Fatal(id, err)
	}
}

func TestLookupFlag(t *testing.T) {
	for _, cmd := range []string{"search", "track"} {
		for flag, want := range map[string]bool{"": false, "--lookup": true, "--lookup=true": true, "--lookup=false": false} {
			args := []string{"--term", "notes", "--country", "AT"}
			if flag != "" {
				args = append(args, flag)
			}
			_, opts, _, err := options(cmd, args)
			if err != nil || opts.Lookup != want {
				t.Fatalf("%s %s: %+v %v", cmd, flag, opts, err)
			}
		}
		if _, _, _, err := options(cmd, []string{"--lookup=unknown"}); err == nil {
			t.Fatal("invalid boolean allowed")
		}
	}
}
