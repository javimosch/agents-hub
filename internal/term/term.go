// Package term is the little a command needs to ask a person something. It is
// used only when they asked to be asked: nothing in ahub prompts by itself.
package term

import (
	"errors"
	"strings"
	"unicode"
)

// ErrLeft is the person leaving: end of input, or an interrupt.
var ErrLeft = errors.New("left without answering")

// Clean removes control and invisible formatting characters. Text shown to a
// person can come from a web response, and must not be able to move the
// cursor, rewrite what is on screen or reorder it.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, s)
}
