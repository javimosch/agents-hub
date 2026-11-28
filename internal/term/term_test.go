package term

import (
	"os"
	"testing"
)

// A prompt can carry text a web response wrote. It must not drive the terminal.
func TestCleanRemovesWhatCouldDriveATerminal(t *testing.T) {
	cases := map[string]string{
		"Email address?":                "Email address?",
		"Mot de passe é ✓":              "Mot de passe é ✓",
		"two\nlines\ttab":               "two\nlines\ttab",
		"\x1b[2J\x1b]0;title\x07hidden": "[2J]0;titlehidden",
		"over\rwrite\x08\x7f":           "overwrite",
		"\u009b31mred":                  "31mred",
		"abc‮dcb":                       "abcdcb",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAFileOrAPipeIsNotATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	null, err := os.Open(os.DevNull) // a character device, but no terminal
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { null.Close() })
	for name, f := range map[string]*os.File{"pipe": r, "null": null} {
		if IsTerminal(f) {
			t.Errorf("%s was taken for a terminal", name)
		}
	}
}
