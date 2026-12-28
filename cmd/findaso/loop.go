package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"
	"unicode/utf8"

	"findaso/internal/search"
)

// The preview is intentionally usable without a service, database or cookie.
func loopCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] != "preview" {
		return errors.New("usage: loop preview [--cursor TOKEN] < snapshot.json")
	}
	fs := flag.NewFlagSet("loop preview", flag.ContinueOnError)
	cursor := fs.String("cursor", "", "continue with the same snapshot")
	size := fs.Int("batch", 100, "maximum candidates (1..500)")
	steps := fs.Int("steps", 5000, "maximum examined prefixes or natural spans")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *size < 1 || *size > 500 || *steps < 1 || *steps > 5000 {
		return errors.New("expected --batch 1..500 and --steps 1..5000")
	}
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBytes || !utf8.Valid(data) {
		return errors.New("expected UTF-8 snapshot up to 1 MiB")
	}
	var src struct {
		search.LoopInput
		Scores map[string]*int `json:"scores"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&src) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("expected a single loop snapshot JSON object")
	}
	src.LoopInput.Scores = make(map[string]int, len(src.Scores))
	for key, score := range src.Scores {
		if score != nil {
			src.LoopInput.Scores[key] = *score
		}
	}
	g, err := search.NewLoopGenerator(src.LoopInput)
	if err != nil {
		return err
	}
	b, err := g.Next(ctx, *cursor, *size, *steps, 100*time.Millisecond)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(b)
}
