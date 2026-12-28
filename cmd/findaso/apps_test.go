package main

import (
	"slices"
	"testing"
)

func TestParseApps(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []int64
	}{
		{[]string{"list"}, nil},
		{[]string{"add", "123"}, []int64{123}},
		{[]string{"add", "123, 456,789"}, []int64{123, 456, 789}},
		{[]string{"remove", "123"}, []int64{123}},
		{[]string{"rankings", "9223372036854775807"}, []int64{9223372036854775807}},
	} {
		ids, err := parseApps(tc.args)
		if err != nil || !slices.Equal(ids, tc.want) {
			t.Errorf("parseApps(%q) = %v, %v, want %v", tc.args, ids, err, tc.want)
		}
	}
}

func TestParseAppsRejectsInvalidInput(t *testing.T) {
	for _, args := range [][]string{
		{}, {"add"}, {"add", ""}, {"list", "1"}, {"remove"}, {"rankings"}, {"unknown", "42"},
		{"add", "1", "2"}, {"add", "1,,2"}, {"add", "1,"}, {"add", "1,0,2"}, {"add", "1,abc"},
		{"add", "9223372036854775808"}, {"remove", "-1"}, {"rankings", "+1"},
		{"remove", "1,2"}, {"rankings", "1,2"}, {"rankings", "1", "2"},
	} {
		if ids, err := parseApps(args); err == nil || len(ids) != 0 {
			t.Errorf("invalid args %q returned %v, %v", args, ids, err)
		}
	}
}
