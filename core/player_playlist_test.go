package core

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func plTestPlayer(n int, repeat bool) *Player {
	p := &Player{repeat: repeat}
	for i := 0; i < n; i++ {
		p.queue = append(p.queue, MusicItem{ID: string(rune('a' + i%26)), Title: "T"})
	}
	return p
}

func TestPlaylistWindow(t *testing.T) {
	p := plTestPlayer(5, false)
	if w := p.plWindowLocked(2); len(w) != 3 || w[0] != 2 || w[2] != 4 {
		t.Fatalf("ohne Wiederholen: %v", w)
	}
	p.repeat = true
	w := p.plWindowLocked(3)
	if len(w) != plWindow || w[0] != 3 || w[2] != 0 || w[7] != 0 {
		t.Fatalf("mit Wiederholen: %v…", w[:8])
	}
	p = plTestPlayer(250, false)
	if w := p.plWindowLocked(10); len(w) != plWindow || w[plWindow-1] != 10+plWindow-1 {
		t.Fatalf("lange Warteschlange: %d Titel", len(w))
	}
}

func TestPlaylistFind(t *testing.T) {
	pl := &plState{win: []int{3, 4, 0, 1, 2, 3}, ids: []string{"d", "e", "a", "b", "c", "d"}, track: 2}
	if k := pl.find(3, "d"); k != 5 { // ab dem laufenden Track (2) vorwärts: die zweite „3“
		t.Fatalf("find(3) = %d", k)
	}
	if k := pl.find(0, "a"); k != 2 {
		t.Fatalf("find(0) = %d", k)
	}
	if k := pl.find(0, "x"); k != -1 { // Titel-ID passt nicht mehr (Warteschlange geändert)
		t.Fatalf("find mit falscher ID = %d", k)
	}
}

func TestPlaylistTrackFollowsID(t *testing.T) {
	p := plTestPlayer(5, false)
	p.pl = &plState{win: []int{2, 3, 4}, ids: []string{"c", "d", "e"}, strs: make([]Stream, 3)}
	p.queue = append([]MusicItem{{ID: "neu"}}, p.queue...) // vorn eingefügt: Indizes verschoben
	p.plTrackLocked(2)
	if p.idx != 4 || p.queue[p.idx].ID != "d" {
		t.Fatalf("idx = %d (%s), erwartet Titel d", p.idx, p.queue[p.idx].ID)
	}
}

func TestPlaylistServer(t *testing.T) {
	a := &Amp{state: newState(map[string]any{})}
	a.host = "127.0.0.1"
	p := &Player{amp: a}
	u, err := p.plServe([]byte(didlHead + "</DIDL-Lite>"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Head(u)
	if err != nil {
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/xml" || resp.Header.Get("contentFeatures.dlna.org") != "DLNA.ORG_PN=DIDL_S" {
		t.Fatalf("Kopfzeilen: %q %q", ct, resp.Header.Get("contentFeatures.dlna.org"))
	}
	resp, _ = http.Get(u)
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "DIDL-Lite") {
		t.Fatal("Inhalt fehlt")
	}
	// ohne gültiges Token nichts
	bad := u[:strings.LastIndex(u, "/")] + "/0000.xml"
	if resp, _ = http.Get(bad); resp.StatusCode != 404 {
		t.Fatalf("fremdes Token: %d", resp.StatusCode)
	}
	// nur aktuelle und vorige Playlist abrufbar
	p.plServe([]byte("2"))
	p.plServe([]byte("3"))
	if resp, _ = http.Get(u); resp.StatusCode != 404 {
		t.Fatalf("alte Playlist noch abrufbar: %d", resp.StatusCode)
	}
}
