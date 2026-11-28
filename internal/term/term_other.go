//go:build !linux

package term

import (
	"errors"
	"os"
)

// Supported says whether this platform can ask questions. Where it cannot be
// sure of hiding a password, it does not ask at all.
const Supported = false

// IsTerminal is false where it cannot be told.
func IsTerminal(*os.File) bool { return false }

// Ask is not available here.
func Ask(*os.File, *os.File, string, bool) (string, error) {
	return "", errors.New("asking is supported on Linux only")
}
