package search

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Runs without PostgreSQL and network. Inputs are synthetic app texts.
func loopFixture(name string) LoopInput {
	in := loopHundred()
	switch name {
	case "zero":
		in.Zeros = strings.Split(in.Apps[0].Title, ". ")[:99]
	case "disjoint", "sparse":
		in.Apps = nil
		for i, w := range strings.Split(loopHundred().Apps[0].Title, ". ") {
			in.Apps = append(in.Apps, LoopApp{ID: int64(i + 1), Title: w})
			if name == "sparse" {
				in.Apps = append(in.Apps, LoopApp{ID: int64(i + 101), Title: w})
			}
		}
	case "short":
		in.Apps[0].Title = strings.ReplaceAll(in.Apps[0].Title, "word0", "w")
	case "large":
		in.Apps = nil
		for i := range 1000 {
			in.Apps = append(in.Apps, LoopApp{ID: int64(i + 1), Title: fmt.Sprintf("calma mente app%04d", i),
				Subtitle:    fmt.Sprintf("saúde mental grupo%03d", i%10),
				Description: strings.Repeat("respiração profunda. sono tranquilo e meditação. ", 12)})
		}
	case "shared":
		in.Apps = nil
		for i := range 100 {
			// Common words plus app-specific words with different support.
			in.Apps = append(in.Apps, LoopApp{ID: int64(i + 1), Title: fmt.Sprintf("calma mente app%04d", i),
				Subtitle: fmt.Sprintf("saúde mental grupo%03d", i%10), Description: "respiração profunda. sono tranquilo e meditação"})
		}
	case "ja":
		in.Country, in.Locale = "JP", "ja"
		in.Apps[0].Title = strings.Repeat("睡眠記録。健康管理。", 50)
	case "th":
		in.Country, in.Locale = "TH", "th"
		in.Apps[0].Title = strings.Repeat("บันทึกสุขภาพ. ", 50)
	}
	return in
}

func BenchmarkLoop(b *testing.B) {
	for _, name := range []string{"short", "million", "disjoint", "zero", "shared", "ja", "th"} {
		in := loopFixture(name)
		b.Run(name+"/build_first_100", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				g := loopBuild(b, in)
				loopStep(b, g, "", 100, 5000)
			}
		})
		if name == "ja" || name == "th" {
			continue
		}
		b.Run(name+"/after_100", func(b *testing.B) {
			g := loopBuild(b, in)
			token := loopStep(b, g, "", 100, 5000).Cursor
			batch := loopStep(b, g, token, 100, 5000)
			b.ReportAllocs()
			for b.Loop() {
				loopStep(b, g, token, 100, 5000)
			}
			b.ReportMetric(float64(batch.Inspected), "visits/op")
			b.ReportMetric(float64(len(batch.Candidates)), "results/op")
		})
	}
}

// Run each case in its own process to isolate peak RSS and cold dictionary
// initialization. Setting FINDASO_LOOP_PROFILE only enables this local test.
func TestLoopProfile(t *testing.T) {
	name := os.Getenv("FINDASO_LOOP_PROFILE")
	if name == "" {
		t.Skip("set FINDASO_LOOP_PROFILE for a standalone measurement")
	}
	if !slices.Contains([]string{"million", "short", "zero", "disjoint", "sparse", "shared", "large", "ja", "th"}, name) {
		t.Fatal("unknown profile")
	}
	in := loopFixture(name)
	runtime.GC()
	var start, end runtime.MemStats
	runtime.ReadMemStats(&start)
	at := time.Now()
	g := loopBuild(t, in)
	first := loopStep(t, g, "", 100, 5000)
	latency := time.Since(at)
	total, inspected, batches := len(first.Candidates), first.Inspected, 1
	token := first.Cursor
	maxToken := len(token)
	peak := uint64(0)
	var times []time.Duration
	for token != "" && (name == "million" || name == "disjoint" || name == "sparse" || name == "zero" || batches < 100) {
		tick := time.Now()
		b := loopStep(t, g, token, 100, 5000)
		times = append(times, time.Since(tick))
		total += len(b.Candidates)
		inspected += b.Inspected
		batches++
		token = b.Cursor
		maxToken = max(maxToken, len(token))
		if batches%100 == 0 {
			runtime.ReadMemStats(&end)
			peak = max(peak, end.HeapAlloc)
		}
	}
	elapsed := time.Since(at)
	runtime.ReadMemStats(&end)
	peak = max(peak, end.HeapAlloc)
	runtime.KeepAlive(g)
	if name == "million" && (total != 1010100 || token != "") ||
		(name == "disjoint" || name == "sparse") && (total != 300 || token != "") ||
		name == "zero" && (total != 102 || token != "") ||
		name == "short" && (total != 10000 || token == "") {
		t.Fatal(name, total)
	}
	var rss string
	if data, err := os.ReadFile("/proc/self/status"); err == nil {
		for s := range strings.Lines(string(data)) {
			if strings.HasPrefix(s, "VmHWM:") {
				rss = strings.TrimSpace(s[6:])
			}
		}
	}
	slices.Sort(times)
	var p95 time.Duration
	if len(times) > 0 {
		p95 = times[(len(times)-1)*95/100]
	}
	t.Logf("case=%s vocab=%d first=%d cold=%v batches=%d results=%d visits=%d elapsed=%v p95=%v peakHeapSample=%d startHeap=%d rss=%s alloc=%d cursor=%d done=%v", name, first.Vocabulary, len(first.Candidates), latency, batches, total, inspected, elapsed, p95, peak, start.HeapAlloc, rss, end.TotalAlloc-start.TotalAlloc, maxToken, token == "")
}
