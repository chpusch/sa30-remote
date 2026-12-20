package core

// Wiederaufnahme einer laufenden Playlist (App, Playlist-Modus).
//
// Der SA30 spielt die Playlist selbst weiter, auch wenn die App beendet wurde, der Mac aus war oder ein anderes Gerät
// (iPhone statt Mac) die Fernbedienung übernimmt. Damit jede App die Warteschlange danach wieder kennt, legt der Kern
// sie in den Metadaten der Playlist im SA30 ab (<desc nameSpace="urn:sa30remote:queue:1"> im CurrentURIMetaData,
// gzip + base64, nur Titel-IDs, keine Zugangsdaten). Am echten SA30 erprobt (Playlist-Test 2.12.4): GetMediaInfo
// liefert solche Metadaten mit 1000 IDs (32 kB) unverändert zurück.
//
// Ist der Player nicht aktiv, schaut resumeWatch alle paar Sekunden nach (nur solange eine Oberfläche offen ist und
// der SA30 an und auf NET/USB steht). Findet er eine eigene Playlist, holt er die Titel per ID vom eigenen Musikserver
// (andere Server kennen die IDs nicht → keine Übernahme) und steuert ab dem laufenden Titel weiter.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const queueNS = "urn:sa30remote:queue:1"

// plSavedMax: höchstens so viele Titel-IDs im SA30 ablegen (Jellyfin: 32 Zeichen je ID, gezippt etwa 6 kB).
const plSavedMax = 300

// plSaved: was der Kern über die Playlist im SA30 ablegt.
type plSaved struct {
	V      int      `json:"v"`
	Kind   string   `json:"k"`           // Art der Musikquelle (jellyfin, subsonic, dlna)
	IDs    []string `json:"ids"`         // Ausschnitt der Warteschlange (Titel-IDs)
	Idx    int      `json:"i"`           // Index des Titels in IDs, mit dem die Warteschlange gerade steht
	Win    []int    `json:"w"`           // je Track der Playlist: Index in IDs (-1 = außerhalb des Ausschnitts)
	Repeat bool     `json:"r,omitempty"` // Wiederholen an
}

// plSaveLocked: Ausschnitt der Warteschlange um den Playlist-Anfang, als <desc>-Element für die Metadaten.
func (p *Player) plSaveLocked(kind string, win []int) string {
	lo, hi := 0, len(p.queue)
	if hi > plSavedMax {
		lo = max(0, min(win[0]-50, len(p.queue)-plSavedMax)) // etwas Vorlauf (Zurück), den Rest nach vorn
		hi = lo + plSavedMax
	}
	s := plSaved{V: 1, Kind: kind, Idx: win[0] - lo, Repeat: p.repeat}
	for _, t := range p.queue[lo:hi] {
		s.IDs = append(s.IDs, t.ID)
	}
	for _, q := range win {
		if q >= lo && q < hi {
			s.Win = append(s.Win, q-lo)
		} else {
			s.Win = append(s.Win, -1)
		}
	}
	raw, _ := json.Marshal(s)
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write(raw)
	zw.Close()
	return `<desc id="sa30queue" nameSpace="` + queueNS + `">` + base64.StdEncoding.EncodeToString(b.Bytes()) + `</desc>`
}

var descRe = regexp.MustCompile(`<desc[^>]*` + regexp.QuoteMeta(queueNS) + `[^>]*>([A-Za-z0-9+/=\s]+)</desc>`)

// parsePlSaved liest den abgelegten Ausschnitt aus CurrentURIMetaData (nil = keine Playlist dieser App).
func parsePlSaved(meta string) *plSaved {
	m := descRe.FindStringSubmatch(meta)
	if m == nil {
		return nil
	}
	gz, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(m[1]), ""))
	if err != nil {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(zr, 1<<20))
	if err != nil {
		return nil
	}
	var s plSaved
	if json.Unmarshal(raw, &s) != nil || s.V != 1 || len(s.IDs) == 0 || len(s.Win) == 0 || s.Idx < 0 || s.Idx >= len(s.IDs) {
		return nil
	}
	for _, w := range s.Win {
		if w >= len(s.IDs) {
			return nil
		}
	}
	return &s
}

// resumeWatch läuft im Playlist-Modus die ganze Zeit (App): übernimmt eine laufende Playlist, wenn der Player ruht.
func (p *Player) resumeWatch() {
	for {
		time.Sleep(4 * time.Second)
		if !p.resumeWanted() {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		p.plResume(ctx)
		cancel()
	}
}

// resumeWanted: Player ruht, Musikserver eingerichtet, Oberfläche offen, SA30 verbunden, an und auf NET/USB.
func (p *Player) resumeWanted() bool {
	a := p.amp
	if p.src() == nil || !a.state.Bool("connected") || a.state.Get("power") != true || a.state.SubCount() == 0 {
		return false
	}
	if in, ok := a.state.Int("input"); !ok || in != 0x0B {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.active && !p.loop
}

// plResume: Playlist im SA30 übernehmen, falls es eine dieser App ist. Gibt true zurück, wenn übernommen.
func (p *Player) plResume(ctx context.Context) bool {
	src := p.src()
	ctrl, err := p.radio.controlURL()
	if src == nil || err != nil {
		return false
	}
	mi, err := soap(ctrl, "GetMediaInfo", "")
	if err != nil {
		return false
	}
	uri := soapTag(mi, "CurrentURI")
	p.mu.Lock()
	tried := uri != "" && uri == p.resumeTried
	p.mu.Unlock()
	if uri == "" || tried {
		return false
	}
	s := parsePlSaved(soapTag(mi, "CurrentURIMetaData"))
	if s == nil || s.Kind != src.Kind() {
		p.noteResumeTried(uri)
		return false
	}
	ti, err1 := soap(ctrl, "GetTransportInfo", "")
	pi, err2 := soap(ctrl, "GetPositionInfo", "")
	if err1 != nil || err2 != nil {
		return false
	}
	state := soapTag(ti, "CurrentTransportState")
	if state != "PLAYING" && state != "PAUSED_PLAYBACK" && state != "TRANSITIONING" {
		return false // nichts läuft: später noch einmal schauen (z. B. nach Play an der Fernbedienung)
	}
	track, _ := strconv.Atoi(soapTag(pi, "Track"))
	if track < 1 || track > len(s.Win) || s.Win[track-1] < 0 {
		p.noteResumeTried(uri)
		return false
	}

	// Titel per ID vom eigenen Musikserver holen (in Stücken, Subsonic nimmt höchstens 200 je Anfrage)
	byID := map[string]MusicItem{}
	for i := 0; i < len(s.IDs); i += 50 {
		chunk := s.IDs[i:min(i+50, len(s.IDs))]
		items, err := src.Tracks(ctx, "track", strings.Join(chunk, ","))
		if err != nil {
			if ctx.Err() != nil {
				return false
			}
			continue
		}
		for _, t := range items {
			byID[t.ID] = t
		}
	}
	queue := make([]MusicItem, 0, len(s.IDs))
	newIdx := make([]int, len(s.IDs)) // Index in IDs → Index in der neuen Warteschlange (-1 = nicht gefunden)
	for i, id := range s.IDs {
		if t, ok := byID[id]; ok {
			newIdx[i] = len(queue)
			queue = append(queue, t)
		} else {
			newIdx[i] = -1
		}
	}
	cur := newIdx[s.Win[track-1]]
	if cur < 0 {
		p.amp.addEvent("Musik: Playlist im SA30 gefunden, Titel aber nicht auf dem eigenen Musikserver (anderer Server?)")
		p.noteResumeTried(uri)
		return false
	}
	win := make([]int, len(s.Win))
	ids := make([]string, len(s.Win))
	for k, w := range s.Win {
		win[k], ids[k] = -1, ""
		if w >= 0 {
			win[k], ids[k] = newIdx[w], s.IDs[w]
		}
	}
	st := src.Stream(queue[cur]) // umgewandelt? (Spulen, Hinweis); die Adresse selbst kennt nur die alte Playlist
	rel, relOK := parseHMS(soapTag(pi, "RelTime"))
	dur, durOK := parseHMS(soapTag(pi, "TrackDuration"))

	p.mu.Lock()
	if p.active || p.loop || p.src() != src {
		p.mu.Unlock()
		return false
	}
	p.gen++
	p.queue, p.idx, p.repeat = queue, cur, s.Repeat
	p.queueChangedLocked()
	p.rev++
	p.pl = &plState{url: uri, win: win, ids: ids, strs: make([]Stream, len(win)), track: track, playing: state == "PLAYING"}
	p.active, p.seen, p.fails, p.errMsg = true, true, 0, ""
	p.pl.dirty = false
	p.cur = st
	p.cur.URL = soapTag(pi, "TrackURI")
	p.curURI, p.nextURI, p.nextFor, p.nextID = p.cur.URL, "", "", ""
	p.setAt = time.Now().Add(-10 * time.Second)
	p.dur = queue[cur].Duration
	if durOK && dur > 0 {
		p.dur = dur
	}
	p.pos, p.posAt = 0, time.Now()
	if relOK {
		p.pos = rel
	}
	switch state {
	case "PLAYING":
		p.status = "playing"
	case "PAUSED_PLAYBACK":
		p.status, p.pausedAt = "paused", time.Now()
	default:
		p.status = "loading"
	}
	p.loop = true
	p.publishLocked(true)
	p.mu.Unlock()
	p.amp.addEvent(fmt.Sprintf("Musik: laufende Playlist im SA30 übernommen (%d Titel in der Warteschlange, Track %d/%d, %q)",
		len(queue), track, len(win), queue[cur].Title))
	go p.run()
	return true
}

func (p *Player) noteResumeTried(uri string) {
	p.mu.Lock()
	p.resumeTried = uri
	p.mu.Unlock()
}
