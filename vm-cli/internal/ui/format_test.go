package ui

import (
	"errors"
	"testing"
)

func TestDuration(t *testing.T) {
	cases := map[int64]string{0: "-", 5: "5s", 65: "1m 5s", 3720: "1h 2m", 90061: "1d 1h 1m"}
	for in, want := range cases {
		if got := Duration(in); got != want {
			t.Errorf("Duration(%d) = %q want %q", in, got, want)
		}
	}
}

func TestBytes(t *testing.T) {
	cases := map[int64]string{0: "-", 512: "512 B", 2048: "2.0 KiB", 4 << 30: "4.0 GiB", 512 << 20: "512 MiB"}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%d) = %q want %q", in, got, want)
		}
	}
}

func TestSpinPassesError(t *testing.T) {
	want := errors.New("boom")
	if err := Spin("x", func() error { return want }); err != want {
		t.Errorf("got %v", err)
	}
}
