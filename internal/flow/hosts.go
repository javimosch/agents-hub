package flow

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
)

// A host rule is "name" or "name:port". Without a port it means the scheme's
// own port only, 80 or 443: another port on a machine is another service.

// HostAllowed reports whether a rule admits this URL's destination.
func HostAllowed(rules []string, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	standard := map[string]string{"http": "80", "https": "443"}[u.Scheme]
	if standard == "" || u.Hostname() == "" {
		return false
	}
	port := u.Port()
	if port == "" {
		port = standard
	}
	return slices.ContainsFunc(rules, func(rule string) bool {
		host, want, err := net.SplitHostPort(rule)
		if err != nil { // no port in the rule
			host, want = strings.Trim(rule, "[]"), standard
		}
		return strings.EqualFold(host, u.Hostname()) && port == want
	})
}

// destination refuses a request, or a redirect of it, that may not be sent.
func (l Limits) destination(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("cannot determine the host of the URL")
	}
	if !HostAllowed(l.Hosts, rawURL) {
		return fmt.Errorf("host %q is not allowed here; add it with `ahub config set --allow-host %s` "+
			"(a host without a port means only 80 or 443)", u.Host, u.Host)
	}
	for _, name := range l.Carrying {
		bound := l.SecretHosts[name]
		switch {
		case len(bound) == 0 && l.Unattended:
			return fmt.Errorf("a scheduled flow may send the secret %s only to a host it is bound to; "+
				"bind it with `ahub config set --secret-host '%s %s'`", name, name, u.Host)
		case len(bound) > 0 && !HostAllowed(bound, rawURL):
			return fmt.Errorf("the secret %s may be sent only to %s, not to %q",
				name, strings.Join(bound, ", "), u.Host)
		}
	}
	return nil
}

// secretsIn names the profile secrets that texts refer to.
func secretsIn(texts ...string) []string {
	var names []string
	for _, text := range texts {
		for _, m := range varRe.FindAllStringSubmatch(text, -1) {
			if name, ok := strings.CutPrefix(m[1], "secret."); ok && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}
