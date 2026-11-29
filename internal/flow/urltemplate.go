package flow

import (
	"fmt"
	"net/url"
	"strings"
)

// A value in a URL is data: it fills the place the template put it and cannot
// add a parameter, climb out of a path or change which host is asked. The one
// exception is a value the template STARTS with, which is a base URL (or a
// whole one); where it leads is still held to the host rules.

type urlPart int

const (
	partScheme urlPart = iota
	partHost
	partPath
	partQuery
)

// RenderURL substitutes into a URL, encoding each value for where it lands.
func (r Renderer) RenderURL(tmpl string) (string, error) {
	var out strings.Builder
	part := partScheme
	// Path segments that hold a value, as offsets of their start in out.
	filled := map[int]bool{}
	segment := 0
	literal := func(text string) {
		for i := 0; i < len(text); i++ {
			if part == partScheme && strings.HasPrefix(text[i:], "://") {
				out.WriteString("://")
				part, i = partHost, i+2
				continue
			}
			c := text[i]
			out.WriteByte(c)
			switch {
			case c == '?' || c == '#':
				part = partQuery
			case c == '/' && part != partQuery:
				part, segment = partPath, out.Len()
			}
		}
	}
	last := 0
	for _, m := range varRe.FindAllStringSubmatchIndex(tmpl, -1) {
		literal(tmpl[last:m[0]])
		last = m[1]
		value, err := r.Render(tmpl[m[0]:m[1]])
		if err != nil {
			return "", err
		}
		switch {
		case m[0] == 0:
			// A base URL. What follows it in the template says where we are.
			out.WriteString(value)
			part = partPath
			segment = out.Len()
		case part == partScheme || part == partHost:
			if strings.ContainsAny(value, "/\\?#@ \t\r\n") {
				return "", fmt.Errorf("%s is put in the host of a URL and holds more than a host",
					tmpl[m[0]:m[1]])
			}
			out.WriteString(value)
		case part == partPath:
			filled[segment] = true
			out.WriteString(url.PathEscape(value))
		default:
			out.WriteString(url.QueryEscape(value))
		}
	}
	literal(tmpl[last:])
	done := out.String()
	for start := range filled {
		seg := done[start:]
		if end := strings.IndexAny(seg, "/?#"); end >= 0 {
			seg = seg[:end]
		}
		// Encoding leaves dots alone, and a server may resolve these.
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("a value makes the path segment %q, which would move the request", seg)
		}
	}
	return done, nil
}
