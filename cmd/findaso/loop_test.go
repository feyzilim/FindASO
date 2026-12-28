package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"findaso/internal/search"
)

func TestLoopCommand(t *testing.T) {
	const input = `{"country":"BR","locale":"pt-BR","apps":[{"track_id":7,"title":"Cores papel","description":"Álbum"}],"zeros":["álbum","cores papel"],"scores":{"papel":5}}`
	args := []string{"preview", "--batch", "2", "--steps", "12"}
	total := 0
	for i := 0; i < 100; i++ {
		var buf bytes.Buffer
		if err := loopCommand(t.Context(), args, strings.NewReader(input), &buf); err != nil {
			t.Fatal(err)
		}
		var batch search.LoopBatch
		if err := json.Unmarshal(buf.Bytes(), &batch); err != nil {
			t.Fatal(err)
		}
		if batch.Country != "BR" || batch.Locale != "pt-BR" || len(batch.Candidates) > 2 || batch.Inspected > 12 {
			t.Fatal(batch)
		}
		total += len(batch.Candidates)
		if batch.Done {
			if total != 22 || batch.Cursor != "" {
				t.Fatal(total, batch)
			}
			return
		}
		args = append(args[:5], "--cursor", batch.Cursor)
	}
	t.Fatal("never finished")
}

func TestLoopCommandRejectsBadData(t *testing.T) {
	const input = `{"country":"TR","apps":[{"track_id":7,"title":"Düş"}]}`
	for _, raw := range []string{"", input + "{}", input + " broken", "null", strings.Replace(input, "title", "titl", 1), strings.Repeat(" ", 1<<20) + input, strings.Replace(input, "TR", "\xff", 1)} {
		if err := loopCommand(t.Context(), []string{"preview"}, strings.NewReader(raw), io.Discard); err == nil {
			t.Fatal("accepted invalid JSON")
		}
	}
	for _, flags := range []string{"run", "preview --batch 0", "preview --batch 501", "preview --steps 0", "preview --steps 5001", "preview --cursor wrong", "preview extra"} {
		if err := loopCommand(t.Context(), strings.Fields(flags), strings.NewReader(input), io.Discard); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestLoopUnknownScore(t *testing.T) {
	const input = `{"country":"BR","apps":[{"track_id":1,"title":"cores"}],"scores":{"cores":null}}`
	var buf bytes.Buffer
	if err := loopCommand(t.Context(), []string{"preview"}, strings.NewReader(input), &buf); err != nil {
		t.Fatal(err)
	}
	var b search.LoopBatch
	if err := json.Unmarshal(buf.Bytes(), &b); err != nil || len(b.Candidates) == 0 || b.Candidates[0].Score != nil {
		t.Fatal(err, b)
	}
}
