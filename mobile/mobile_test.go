package mobile

import (
	"net/http"
	"strings"
	"testing"
)

func TestStartAuth(t *testing.T) {
	u, err := Start(t.TempDir(), "test")
	if err != nil || !strings.HasPrefix(u, "http://127.0.0.1:") {
		t.Fatalf("Start: %q %v", u, err)
	}
	defer Stop()
	if u2, _ := Start(t.TempDir(), "x"); u2 != u {
		t.Fatalf("zweiter Start: %q", u2)
	}
	get := func(auth string, cookie ...string) int {
		req, _ := http.NewRequest("GET", u+"/api/state", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if len(cookie) == 1 {
			req.AddCookie(&http.Cookie{Name: CookieName(), Value: cookie[0]})
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if c := get(""); c != 401 {
		t.Fatalf("ohne Schlüssel: %d", c)
	}
	if c := get(AuthHeader()); c != 200 {
		t.Fatalf("mit Schlüssel: %d", c)
	}
	// WebView der App: Zugang per Cookie
	if c := get("", CookieValue()); c != 200 {
		t.Fatalf("mit Cookie: %d", c)
	}
	if c := get("", "falsch"); c != 401 {
		t.Fatalf("falsches Cookie: %d", c)
	}
	if !strings.HasSuffix(u, ":38030") {
		t.Logf("fester Port belegt, Zufallsport %s", u)
	}
}

// Vom System geschlossener Socket (App im Hintergrund): Revive lauscht auf demselben Port neu.
func TestRevive(t *testing.T) {
	u, err := Start(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer Stop()
	mu.Lock()
	srv.Close()
	mu.Unlock()
	if !Revive() {
		t.Fatal("Revive: nicht wieder erreichbar")
	}
	if BaseURL() != u {
		t.Fatalf("Adresse geändert: %q → %q", u, BaseURL())
	}
	req, _ := http.NewRequest("GET", u+"/api/state", nil)
	req.Header.Set("Authorization", AuthHeader())
	r, err := http.DefaultClient.Do(req)
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("nach Revive: %v %v", r, err)
	}
	r.Body.Close()
}
