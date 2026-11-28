package term

import (
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unsafe"
)

// Supported says whether this platform can ask questions.
const Supported = true

// tcsetsf sets the attributes and discards unread input. syscall does not
// name it.
const tcsetsf = 0x5404

func ioctl(f *os.File, request uintptr, t *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(unsafe.Pointer(t)))
	if errno != 0 {
		return errno
	}
	return nil
}

// IsTerminal reports whether f is a terminal. A character device is not
// enough: /dev/null is one.
func IsTerminal(f *os.File) bool {
	var t syscall.Termios
	return ioctl(f, syscall.TCGETS, &t) == nil
}

// Ask writes the prompt to out and reads one line from in. With hidden, what
// is typed is not shown. The terminal is put back however this returns.
func Ask(in, out *os.File, prompt string, hidden bool) (string, error) {
	// Listening starts first, so that no signal can arrive while echo is off
	// and nothing is there to turn it back on. A suspend counts as leaving:
	// resuming could find echo on, halfway through a password.
	signals := make(chan os.Signal, 1)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGTSTP} {
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	defer signal.Stop(signals)

	if hidden {
		var before syscall.Termios
		if err := ioctl(in, syscall.TCGETS, &before); err != nil {
			return "", err
		}
		quiet := before
		quiet.Lflag &^= syscall.ECHO | syscall.ECHONL
		// Before the prompt, so nothing typed in answer to it can show; and
		// discarding what was typed ahead, which already has.
		if err := ioctl(in, tcsetsf, &quiet); err != nil {
			return "", err
		}
		defer func() {
			_ = ioctl(in, syscall.TCSETS, &before)
			_, _ = io.WriteString(out, "\n") // the typed return was not shown
		}()
	}
	if _, err := io.WriteString(out, prompt); err != nil {
		return "", err
	}

	type line struct {
		text string
		err  error
	}
	read := make(chan line, 1)
	go func() {
		// One byte at a time: a buffer would swallow the next answer.
		var b strings.Builder
		one := make([]byte, 1)
		for {
			n, err := in.Read(one)
			if n == 1 && one[0] == '\n' {
				read <- line{text: strings.TrimSuffix(b.String(), "\r")}
				return
			}
			b.Write(one[:n])
			if err != nil {
				read <- line{err: ErrLeft}
				return
			}
		}
	}()
	select {
	case l := <-read:
		return l.text, l.err
	case <-signals:
		if !hidden {
			_, _ = io.WriteString(out, "\n")
		}
		return "", ErrLeft
	}
}
