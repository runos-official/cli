package ghactions

import (
	"bytes"
	"testing"
)

func TestAnnotateKeepsTheMessageOnOneLine(t *testing.T) {
	var out bytes.Buffer
	Annotate(&out, "error", "100% of x\r\n::add-mask::y\n::stop-commands::z")
	want := "::error::100%25 of x%0D%0A::add-mask::y%0A::stop-commands::z\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestActive(t *testing.T) {
	for value, want := range map[string]bool{"true": true, "": false, "false": false} {
		t.Setenv("GITHUB_ACTIONS", value)
		if Active() != want {
			t.Errorf("GITHUB_ACTIONS=%q: Active() = %v, want %v", value, !want, want)
		}
	}
}
