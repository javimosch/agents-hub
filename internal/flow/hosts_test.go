package flow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAnAllowedHostMeansItsDefaultPortUnlessOneIsNamed(t *testing.T) {
	cases := []struct {
		rule, url string
		ok        bool
	}{
		{"api.test", "https://api.test/x", true},
		{"api.test", "http://api.test/x", true},
		{"api.test", "https://API.test:443/x", true},
		{"api.test", "https://api.test:8443/x", false},
		{"api.test", "http://api.test:443/x", false},
		{"api.test:8443", "https://api.test:8443/x", true},
		{"api.test:8443", "https://api.test/x", false},
		{"api.test:443", "https://api.test/x", true},
		{"api.test:443", "http://api.test/x", false},
		{"api.test", "https://evil.test/x", false},
		{"api.test", "https://api.test.evil.test/x", false},
		{"api.test", "https://api.test@evil.test/x", false},
		{"api.test", "ftp://api.test/x", false},
		{"::1", "http://[::1]/x", true},
		{"[::1]:8080", "http://[::1]:8080/x", true},
		{"[::1]:8080", "http://[::1]:9/x", false},
	}
	for _, c := range cases {
		if got := HostAllowed([]string{c.rule}, c.url); got != c.ok {
			t.Errorf("rule %q, url %q: %v, want %v", c.rule, c.url, got, c.ok)
		}
	}
}

// listener counts what reaches it.
func listener(t *testing.T, h http.HandlerFunc) (addr, base string, hits *atomic.Int32) {
	t.Helper()
	hits = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if h != nil {
			h(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), srv.URL, hits
}

func TestASecretGoesOnlyWhereItIsBound(t *testing.T) {
	mine, mineURL, mineHits := listener(t, nil)
	other, otherURL, otherHits := listener(t, nil)
	both := []string{mine, other}
	bound := map[string][]string{"API": {mine}}
	cases := []struct {
		name       string
		unattended bool
		bindings   map[string][]string
		step       Step
		ok         bool
	}{
		{"a header to its service", true, bound, Step{URL: mineURL, Headers: map[string]string{"K": "{{secret.API}}"}}, true},
		{"a header elsewhere", true, bound, Step{URL: otherURL, Headers: map[string]string{"K": "{{secret.API}}"}}, false},
		{"a query elsewhere", true, bound, Step{URL: otherURL + "/?k={{secret.API}}"}, false},
		{"a body elsewhere, attended", false, bound, Step{URL: otherURL, Body: `{"k":"{{secret.API}}"}`}, false},
		{"unbound, scheduled", true, nil, Step{URL: mineURL, Headers: map[string]string{"K": "{{secret.API}}"}}, false},
		{"unbound, attended", false, nil, Step{URL: mineURL, Headers: map[string]string{"K": "{{secret.API}}"}}, true},
		{"no secret, elsewhere", true, bound, Step{URL: otherURL}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mineHits.Store(0)
			otherHits.Store(0)
			c.step.Type = TypeHTTP
			e := Engine{Flow: &Flow{Name: "f", Start: "a", Steps: map[string]Step{"a": c.step}},
				Secrets: map[string]string{"API": "tok-123456"},
				Limits:  Limits{Hosts: both, Unattended: c.unattended, SecretHosts: c.bindings}}
			run := NewRun(e.Flow, nil)

			e.Start(context.Background(), run)

			sent := mineHits.Load() + otherHits.Load()
			if ok := run.Status == StatusCompleted; ok != c.ok || (!c.ok && sent != 0) {
				t.Errorf("status=%s sent=%d error=%q, want ok=%v", run.Status, sent, run.Error, c.ok)
			}
		})
	}
}

// Go forwards custom headers, and on 307 the body, to wherever a redirect says.
func TestARedirectCannotCarryASecretPastItsBinding(t *testing.T) {
	other, otherURL, otherHits := listener(t, nil)
	mine, mineURL, _ := listener(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, otherURL+"/taken", http.StatusTemporaryRedirect)
	})
	lim := Limits{Hosts: []string{mine, other}, SecretHosts: map[string][]string{"API": {mine}}, Carrying: []string{"API"}}

	_, err := RunHTTP(context.Background(), lim, "POST", mineURL, map[string]string{"K": "tok"}, "tok")

	if err == nil || otherHits.Load() != 0 {
		t.Errorf("err=%v, the other service got %d requests", err, otherHits.Load())
	}
}

func TestARedirectToAnotherPortNeedsItsOwnRule(t *testing.T) {
	_, otherURL, otherHits := listener(t, nil)
	mine, mineURL, _ := listener(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, otherURL, http.StatusFound)
	})

	_, err := RunHTTP(context.Background(), Limits{Hosts: []string{mine}}, "GET", mineURL, nil, "")

	if err == nil || otherHits.Load() != 0 {
		t.Errorf("err=%v, the other port got %d requests", err, otherHits.Load())
	}
}
