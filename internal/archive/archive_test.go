package archive

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

func TestPreserveResponseBytes(t *testing.T) {
	for name, raw := range map[string][]byte{
		"empty":      {},
		"binary":     {0, 0xff, 0x80, 0x1f, 0x8b},
		"truncated":  []byte(`{"results":[`),
		"whitespace": []byte(" \r\n\t{\"name\":\"İş\", \"name\":null}\n"),
		"long":       bytes.Repeat([]byte("abc"), 100000),
	} {
		t.Run(name, func(t *testing.T) {
			sum := sha256.Sum256(raw)
			zipped, err := compress(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := decompress(zipped, sum[:])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, raw) {
				t.Fatal("response bytes changed")
			}
		})
	}
}

func TestRejectCorruptResponse(t *testing.T) {
	raw := []byte("body")
	sum := sha256.Sum256(raw)
	wrong := sha256.Sum256([]byte("other body"))
	zipped, err := compress(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		hash []byte
	}{
		{"bad header", raw, sum[:]},
		{"truncated trailer", zipped[:len(zipped)-1], sum[:]},
		{"mismatched hash", zipped, wrong[:]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if body, err := decompress(tc.data, tc.hash); err == nil || body != nil {
				t.Fatal("expected a verification error without any body")
			}
		})
	}
}

func TestMetadataSanitization(t *testing.T) {
	if got := metadata("utf-8\x00İ\xff"); got != "utf-8�İ�" {
		t.Fatalf("invalid metadata %q", got)
	}
}
