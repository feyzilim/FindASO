package main

import (
	"strings"
	"testing"
)

func TestJobsOptions(t *testing.T) {
	o, err := listOptions(nil)
	if err != nil || o.Kind != "all" || o.State != "pending" || o.Limit != 50 || o.Offset != 0 {
		t.Fatal(o, err)
	}
	o, err = listOptions(strings.Fields("--state failed --kind lookup --limit 10 --offset 5"))
	if err != nil || o.Kind != "lookup" || o.State != "failed" || o.Limit != 10 || o.Offset != 5 {
		t.Fatal(o, err)
	}
	for _, args := range []string{"--limit 0", "--limit 201", "--offset -1", "bad", "--extra"} {
		if _, err := listOptions(strings.Fields(args)); err == nil {
			t.Error(args)
		}
	}
}

func TestJobControlRequiresKindAndRunID(t *testing.T) {
	for _, cmd := range []string{"cancel", "retry"} {
		for _, kind := range []string{"search", "lookup"} {
			k, id, err := jobTarget(cmd, []string{kind, "8"})
			if err != nil || k != kind || id != 8 {
				t.Fatal(k, id, err)
			}
		}
		for _, args := range []string{"", "1", "search", "search 9 10", "both 15", "lookup -1", "lookup 0", "search xx"} {
			if _, _, err := jobTarget(cmd, strings.Fields(args)); err == nil {
				t.Error(cmd, args)
			}
		}
	}
}
