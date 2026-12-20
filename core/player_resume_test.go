package core

import (
	"fmt"
	"strings"
	"testing"
)

// Ablegen und Zurücklesen der Warteschlange in den Metadaten der Playlist (Wiederaufnahme durch eine andere App).
func TestPlSavedRoundTrip(t *testing.T) {
	p := &Player{repeat: true}
	for i := 0; i < 500; i++ {
		p.queue = append(p.queue, MusicItem{ID: fmt.Sprintf("%032x", i)})
	}
	win := []int{}
	for i := 450; i < 500; i++ { // Ende der Warteschlange …
		win = append(win, i)
	}
	win = append(win, 0, 1) // … mit Wiederholen von vorn weiter (außerhalb des Ausschnitts)
	desc := p.plSaveLocked("jellyfin", win)
	if len(desc) > 16000 {
		t.Fatalf("Metadaten zu groß: %d Bytes", len(desc))
	}
	// so kommt es aus GetMediaInfo zurück: als Teil des DIDL im CurrentURIMetaData
	meta := didlHead + `<item id="sa30-playlist"><dc:title>x</dc:title>` + desc + `<res>http://x/pl.xml</res></item></DIDL-Lite>`
	s := parsePlSaved(meta)
	if s == nil {
		t.Fatal("nicht zurückgelesen")
	}
	if s.Kind != "jellyfin" || !s.Repeat || len(s.IDs) != plSavedMax || len(s.Win) != len(win) {
		t.Fatalf("falsch: kind=%s repeat=%v ids=%d win=%d", s.Kind, s.Repeat, len(s.IDs), len(s.Win))
	}
	if got := s.IDs[s.Win[0]]; got != p.queue[450].ID || s.IDs[s.Idx] != p.queue[450].ID {
		t.Fatalf("erster Titel %s", got)
	}
	if s.Win[len(s.Win)-1] != -1 {
		t.Fatal("Titel außerhalb des Ausschnitts sollte -1 sein")
	}
	// fremde oder kaputte Metadaten: keine Übernahme
	for _, bad := range []string{"", meta[:len(meta)/2], strings.Replace(meta, queueNS, "urn:x", 1), `<desc nameSpace="` + queueNS + `">!!!</desc>`} {
		if parsePlSaved(bad) != nil {
			t.Fatalf("angenommen: %.60q", bad)
		}
	}
}
