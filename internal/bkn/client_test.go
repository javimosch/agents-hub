package bkn

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Runs share one client. When its access token expires they all learn it at
// once, and a refresh token is good for one use: only one of them may use it.
func TestParallelCallsRenewAnExpiredTokenOnce(t *testing.T) {
	var mu sync.Mutex
	valid, refresh, renewals := "access-1", "refresh-0", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			time.Sleep(20 * time.Millisecond) // long enough for the others to arrive
			mu.Lock()
			defer mu.Unlock()
			if body["refresh_token"] != refresh {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			renewals++
			valid, refresh = fmt.Sprintf("access-%d", renewals+1), fmt.Sprintf("refresh-%d", renewals)
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": map[string]any{
				"access_token": valid, "refresh_token": refresh}})
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != valid {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "expired", time.Second*5)
	c.RefreshToken = "refresh-0"
	var saved []string
	c.OnTokens = func(t Tokens) { saved = append(saved, t.Refresh) } // unguarded on purpose

	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- c.Health() }()
	}
	wg.Wait()
	close(errs)

	failed := 0
	for err := range errs {
		if err != nil {
			failed++
		}
	}
	if failed != 0 || renewals != 1 || len(saved) != 1 {
		t.Errorf("failed=%d renewals=%d saved=%v, want 0, 1 and one save", failed, renewals, saved)
	}
}
