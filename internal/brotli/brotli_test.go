package brotli

import (
	"encoding/hex"
	"errors"
	"testing"
)

// The decoder is compared with another one in conformance.
func TestDecode(t *testing.T) {
	for in, want := range map[string]string{
		"06": "", "3b": "", // nothing, with two sizes of the window
		"0b058068656c6c6f20776f726c6403": "hello world",
	} {
		b, _ := hex.DecodeString(in)
		got, err := Decode(b, 100)
		if err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", in, got, err)
		}
	}
	b, _ := hex.DecodeString("0b058068656c6c6f20776f726c6403")
	if _, err := Decode(b, 10); !errors.Is(err, errLarge) {
		t.Error(err)
	}
	for n := range b {
		if _, err := Decode(b[:n], 100); err == nil {
			t.Errorf("no error for %d bytes", n)
		}
	}
}

func FuzzDecode(f *testing.F) {
	b, _ := hex.DecodeString("0b058068656c6c6f20776f726c6403")
	f.Add(b)
	f.Fuzz(func(t *testing.T, data []byte) {
		const limit = 1 << 16
		if out, err := Decode(data, limit); err == nil && len(out) > limit {
			t.Fatal(len(out))
		}
	})
}
