package core

// Player für die eigene Musikbibliothek: Warteschlange auf dem Server, Wiedergabe über den UPnP-Renderer des SA30.
// Der SA30 holt jeden Titel selbst vom Musikserver. Der Server fragt jede Sekunde den Zustand des Renderers ab
// (GetTransportInfo, GetPositionInfo) und startet am Titelende den nächsten Titel. Wenn der SA30 es kann, wird der
// nächste Titel zusätzlich vorab übergeben (SetNextAVTransportURI, lückenlos). Spielt jemand anderes etwas ab
// (Webradio, Arcam-App), andere Quelle am SA30 oder Standby: Der Player gibt die Steuerung ab.

import (
	"context"
	"fmt"
	"html"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxQueue = 2000

type Player struct {
	amp   *Amp
	radio *Radio
	srcv  atomic.Value // srcBox: Musikquelle, zur Laufzeit austauschbar (Einrichtung in der App)
	ev    *upnpEvents  // UPnP-Ereignisse (Weiche: nutzbar → sofort reagieren, sonst Abfrage jede Sekunde)

	mu         sync.Mutex
	queue      []MusicItem
	idx        int
	rev        int  // Version der Warteschlange (Oberfläche lädt sie bei Änderung neu)
	active     bool // der Player steuert den SA30
	status     string
	gen        int // jede neue Wiedergabe erhöht gen, alte Abfragen werden verworfen
	cur        Stream
	curURI     string
	nextURI    string
	nextFor    string // ID des Titels, der vorab übergeben werden soll/wurde
	nextID     string // ID zu nextURI
	nextStream Stream
	gapless    int // 0 unbekannt, 1 ja, -1 nein
	setAt      time.Time
	seen       bool // Renderer hat den aktuellen Titel schon abgespielt
	pos, dur   float64
	posAt      time.Time
	repeat     bool
	fails      int
	pausedAt   time.Time
	loop       bool
	pubPos     float64
	pubAt      time.Time
	errMsg     string
	errT       int64

	// Wiedergabe als Playlist im SA30 (App, ADR 0002): der SA30 spielt die Liste selbst weiter, auch wenn die App
	// schläft. Siehe player_playlist.go.
	plMode  bool
	pl      *plState
	plsrv   *plServer
	streams map[string]Stream // Stream je Titel-ID (Playlist: viele Titel auf einmal, Navidrome fragt je Titel nach)
	// Playlist-Adresse, deren Übernahme schon versucht wurde oder die nach langer Pause abgegeben wurde (nicht wieder übernehmen)
	resumeTried string
}

type srcBox struct{ s MusicSource }

func newPlayer(a *Amp, r *Radio, src MusicSource) *Player {
	p := &Player{amp: a, radio: r, status: "stopped"}
	r.player = p
	p.SetSource(src)
	return p
}

// src: aktuelle Musikquelle, nil = kein Musikserver eingerichtet.
func (p *Player) src() MusicSource {
	b, _ := p.srcv.Load().(srcBox)
	return b.s
}

// SetSource tauscht die Quelle (neue Einrichtung, Trennen). Die Warteschlange gehört zum alten Server und wird geleert.
func (p *Player) SetSource(src MusicSource) {
	p.mu.Lock()
	p.active, p.status = false, "stopped"
	p.gen++
	p.queue, p.idx, p.pos, p.dur = nil, 0, 0, 0
	p.curURI, p.nextURI, p.nextFor, p.nextID = "", "", "", ""
	p.cur = Stream{}
	p.pl, p.streams = nil, nil
	p.rev++
	p.srcv.Store(srcBox{src})
	if src == nil {
		p.amp.state.Set("music", nil)
		p.amp.state.Set("player", nil)
	} else {
		f := src.Features()
		p.amp.state.Set("music", map[string]any{"kind": src.Kind(), "name": src.Name(), "tabs": f.Tabs, "search": f.Search})
		p.publishLocked(true)
	}
	p.mu.Unlock()
}

func (p *Player) redact(s string) string {
	if src := p.src(); src != nil {
		return src.Redact(s)
	}
	return s
}

var errMusicOff = ampError{Code: "music_off", Msg: "Kein Musikserver eingerichtet"}

// ---- Zustand für die Oberfläche ----

func (p *Player) publishLocked(force bool) {
	pos := p.pos
	if p.status == "playing" {
		pos += time.Since(p.posAt).Seconds()
	}
	// Position nur bei Abweichung schicken: der Browser rechnet selbst weiter
	expected := p.pubPos
	if p.status == "playing" {
		expected += time.Since(p.pubAt).Seconds()
	}
	if !force && absf(expected-pos) < 1.5 {
		pos = p.pubPos
	} else {
		p.pubPos, p.pubAt = pos, time.Now()
	}
	st := map[string]any{"active": p.active, "status": p.status, "idx": p.idx, "len": len(p.queue), "rev": p.rev,
		"pos": round1(p.pubPos), "pos_t": p.pubAt.UnixMilli(), "dur": p.dur, "repeat": p.repeat,
		"seekable": !p.cur.Transcoded, "note": p.cur.Note, "source": "", "mode": map[bool]string{true: "playlist", false: "queue"}[p.plMode]}
	if src := p.src(); src != nil {
		st["source"] = src.Name()
	}
	if p.idx < len(p.queue) {
		st["track"] = p.queue[p.idx]
	}
	if p.errMsg != "" {
		st["error"] = map[string]any{"code": "music_failed", "msg": p.errMsg, "t": p.errT}
	}
	p.amp.state.Set("player", st)
}

func (p *Player) publish() {
	p.mu.Lock()
	p.publishLocked(true)
	p.mu.Unlock()
}

func absf(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func round1(f float64) float64 { return float64(int(f*10)) / 10 }

func (p *Player) Queue() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]any{"items": p.queue, "idx": p.idx, "rev": p.rev}
}

// ---- Bedienung ----

// Play ersetzt die Warteschlange (mode now) oder fügt hinzu (next, append).
func (p *Player) Play(ctx context.Context, kind, id string, start int, startID string, shuffle bool, mode string) error {
	src := p.src()
	if src == nil {
		return errMusicOff
	}
	tracks, err := src.Tracks(ctx, kind, id)
	if err != nil {
		return err
	}
	if len(tracks) == 0 {
		return ampError{Code: "music_empty", Msg: "Keine abspielbaren Titel"}
	}
	if startID != "" {
		for i, t := range tracks {
			if t.ID == startID {
				start = i
				break
			}
		}
	}
	if start < 0 || start >= len(tracks) {
		start = 0
	}
	if shuffle {
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
		start = 0
	}
	if len(tracks) > maxQueue {
		tracks = tracks[:maxQueue]
	}
	p.mu.Lock()
	if mode == "next" || mode == "append" {
		if len(p.queue) == 0 {
			mode = "now"
		} else {
			at := len(p.queue)
			if mode == "next" {
				at = p.idx + 1
			}
			room := maxQueue - len(p.queue)
			if room <= 0 {
				p.mu.Unlock()
				return ampError{Code: "music_queue_full", Msg: "Warteschlange ist voll"}
			}
			if len(tracks) > room {
				tracks = tracks[:room]
			}
			q := append([]MusicItem{}, p.queue[:at]...)
			q = append(q, tracks...)
			p.queue = append(q, p.queue[at:]...)
			p.rev++
			p.queueChangedLocked()
			p.publishLocked(true)
			p.mu.Unlock()
			p.amp.addEvent(fmt.Sprintf("Musik: %d Titel %s eingereiht", len(tracks), map[string]string{"next": "als nächste", "append": "hinten"}[mode]))
			return nil
		}
	}
	p.queue, p.idx = tracks, start
	p.rev++
	p.queueChangedLocked()
	p.mu.Unlock()
	return p.startCurrent(true)
}

// Control: pause, play, toggle, next, prev, seek, jump, remove, clear, stop, repeat.
func (p *Player) Control(action string, value any) error {
	switch action {
	case "pause", "play", "toggle":
		p.mu.Lock()
		st, active, has := p.status, p.active, len(p.queue) > 0
		p.mu.Unlock()
		if action == "toggle" {
			action = "pause"
			if st != "playing" && st != "loading" {
				action = "play"
			}
		}
		if action == "play" {
			if !has {
				return nil
			}
			if !active || st == "stopped" {
				return p.startCurrent(true)
			}
			if err := p.transport("Play", "<Speed>1</Speed>"); err != nil {
				return err
			}
			p.mu.Lock()
			p.status, p.posAt = "playing", time.Now()
			p.publishLocked(true)
			p.mu.Unlock()
			return nil
		}
		if !active {
			return nil
		}
		if err := p.transport("Pause", ""); err != nil {
			return err
		}
		p.mu.Lock()
		if p.status == "playing" {
			p.pos += time.Since(p.posAt).Seconds()
		}
		p.status, p.posAt, p.pausedAt = "paused", time.Now(), time.Now()
		p.publishLocked(true)
		p.mu.Unlock()
		return nil
	case "next", "prev":
		p.mu.Lock()
		if len(p.queue) == 0 {
			p.mu.Unlock()
			return nil
		}
		pos := p.pos
		if p.status == "playing" {
			pos += time.Since(p.posAt).Seconds()
		}
		if action == "prev" && pos > 4 && p.active && !p.cur.Transcoded {
			p.mu.Unlock()
			return p.seek(0) // wie bei jedem Player: erst an den Anfang des Titels
		}
		n := p.idx + 1
		if action == "prev" {
			n = p.idx - 1
		}
		if n < 0 {
			n = 0
		}
		if n >= len(p.queue) {
			if !p.repeat {
				p.mu.Unlock()
				return nil
			}
			n = 0
		}
		p.idx = n
		p.mu.Unlock()
		return p.startCurrent(false)
	case "jump":
		i, err := intValue(value)
		if err != nil {
			return badRequest("value")
		}
		p.mu.Lock()
		if i < 0 || i >= len(p.queue) {
			p.mu.Unlock()
			return badRequest("value")
		}
		p.idx = i
		p.mu.Unlock()
		return p.startCurrent(false)
	case "seek":
		f, ok := value.(float64)
		if !ok || f < 0 {
			return badRequest("value")
		}
		return p.seek(f)
	case "remove":
		i, err := intValue(value)
		if err != nil {
			return badRequest("value")
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if i < 0 || i >= len(p.queue) || (i == p.idx && p.active && p.status != "stopped") {
			return badRequest("value") // der laufende Titel bleibt (mit „Weiter“ überspringen)
		}
		p.queue = append(p.queue[:i:i], p.queue[i+1:]...)
		if i < p.idx {
			p.idx--
		}
		if p.idx >= len(p.queue) {
			p.idx = max(0, len(p.queue)-1)
		}
		p.rev++
		p.queueChangedLocked()
		p.publishLocked(true)
		return nil
	case "clear": // alles außer dem laufenden Titel
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.active && p.idx < len(p.queue) && p.status != "stopped" {
			p.queue = []MusicItem{p.queue[p.idx]}
		} else {
			p.queue = nil
			p.dur, p.pos = 0, 0
		}
		p.idx = 0
		p.rev++
		p.queueChangedLocked()
		p.publishLocked(true)
		return nil
	case "stop":
		p.mu.Lock()
		active := p.active
		p.mu.Unlock()
		if active {
			p.transport("Stop", "")
		}
		p.release("stopped")
		return nil
	case "repeat":
		p.mu.Lock()
		p.repeat = !p.repeat
		p.queueChangedLocked()
		p.publishLocked(true)
		p.mu.Unlock()
		return nil
	}
	return badRequest(fmt.Sprintf("Unbekannte Aktion: %s", action))
}

func (p *Player) transport(action, args string) error {
	ctrl, err := p.radio.controlURL()
	if err != nil {
		return err
	}
	_, err = soap(ctrl, action, args)
	return err
}

func (p *Player) seek(sec float64) error {
	p.mu.Lock()
	if !p.active || p.cur.Transcoded {
		p.mu.Unlock()
		return nil
	}
	if p.dur > 0 && sec > p.dur-1 {
		sec = p.dur - 1
	}
	p.mu.Unlock()
	if err := p.transport("Seek", "<Unit>REL_TIME</Unit><Target>"+hms(sec)+"</Target>"); err != nil {
		return err
	}
	p.mu.Lock()
	p.pos, p.posAt = sec, time.Now()
	p.publishLocked(true)
	p.mu.Unlock()
	return nil
}

// release: Der Player steuert den SA30 nicht mehr (Warteschlange bleibt).
func (p *Player) release(status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active && p.status == status {
		return
	}
	if p.status == "playing" {
		p.pos += time.Since(p.posAt).Seconds()
	}
	p.active = false
	p.status = status
	p.gen++
	p.curURI, p.nextURI, p.nextFor, p.nextID = "", "", "", ""
	p.pl = nil
	p.publishLocked(true)
}

// queueChangedLocked: Warteschlange oder Wiederholen geändert. Der vorab übergebene Titel (bzw. die Playlist im
// SA30) wird neu bestimmt; die Playlist erst beim nächsten Titelwechsel, damit nichts hörbar unterbricht.
func (p *Player) queueChangedLocked() {
	p.nextFor = ""
	if p.pl != nil {
		p.pl.dirty = true
	}
}

func (p *Player) isActive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.active
}

// takenOver: Webradio wird gestartet.
func (p *Player) takenOver() { p.release("stopped") }

func (p *Player) fail(msg string) {
	p.mu.Lock()
	p.errMsg, p.errT = msg, time.Now().UnixMilli()
	p.mu.Unlock()
}

// startCurrent spielt queue[idx]. wake: bei Bedarf einschalten und auf NET/USB umschalten.
func (p *Player) startCurrent(wake bool) error {
	if wake {
		if err := prepareNet(p.amp); err != nil {
			return err
		}
	} else if err := p.checkAmp(); err != nil {
		p.release("stopped")
		return err
	}
	if p.plMode {
		return p.plStart()
	}
	p.mu.Lock()
	if p.idx >= len(p.queue) {
		p.mu.Unlock()
		return nil
	}
	src := p.src()
	if src == nil {
		p.mu.Unlock()
		return errMusicOff
	}
	t, idx := p.queue[p.idx], p.idx
	p.mu.Unlock()
	// Stream-Adresse außerhalb der Sperre: manche Quellen fragen dafür den Server (Navidrome: Formatentscheidung)
	s := src.Stream(t)
	if s.URL == "" && strings.HasPrefix(s.Note, "über der Grenze") {
		// Ungetestetes Format (z. B. FLAC über 384 kHz vom UPnP-Server): nichts an den SA30 schicken.
		p.amp.addEvent(fmt.Sprintf("Musik: %q nicht gesendet (%s)", t.Title, s.Note))
		p.release("stopped")
		return ampError{Code: "music_format", Msg: "Dieses Format spielt der SA30 nicht ab (" + strings.TrimPrefix(s.Note, "über der Grenze des SA30, nicht gesendet: ") + ")"}
	}
	p.mu.Lock()
	if p.idx != idx || p.idx >= len(p.queue) || p.queue[p.idx].ID != t.ID {
		p.mu.Unlock()
		return nil // inzwischen anderer Titel gewählt
	}
	p.gen++
	gen := p.gen
	p.active, p.status, p.cur = true, "loading", s
	p.curURI, p.nextURI, p.nextFor, p.nextID = s.URL, "", "", ""
	p.pos, p.dur, p.posAt, p.seen = 0, t.Duration, time.Now(), false
	p.setAt = time.Now()
	p.publishLocked(true)
	p.mu.Unlock()
	p.amp.state.Set("radio", nil) // Webradio ist damit beendet

	meta := trackDIDL(t, s)
	p.radio.playLock.Lock()
	var last error
	for i := 0; i < 5; i++ {
		ctrl, err := p.radio.controlURL()
		if err == nil {
			soap(ctrl, "Stop", "")
			_, err = soap(ctrl, "SetAVTransportURI", "<CurrentURI>"+xesc(s.URL)+"</CurrentURI><CurrentURIMetaData>"+xesc(meta)+"</CurrentURIMetaData>")
			if err == nil {
				_, err = soap(ctrl, "Play", "<Speed>1</Speed>")
			}
		}
		if last = err; err == nil {
			break
		}
		if ae, ok := err.(ampError); !ok || ae.Code != "upnp_rejected" {
			p.radio.forget()
		}
		time.Sleep(1500 * time.Millisecond)
	}
	p.radio.playLock.Unlock()
	p.radio.noteStream(p.redact(s.URL), s.Mime)
	p.amp.addEvent(p.redact(fmt.Sprintf("Musik: %q (%s%s) → %s", t.Title, t.Format, map[bool]string{true: ", " + s.Note}[s.Transcoded], s.URL)))
	if last != nil {
		p.amp.addEvent("Musik: Start fehlgeschlagen: " + last.Error())
		p.mu.Lock()
		if p.gen == gen {
			p.active, p.status = false, "stopped"
			p.publishLocked(true)
		}
		p.mu.Unlock()
		return last
	}
	p.mu.Lock()
	p.setAt = time.Now()
	run := !p.loop
	p.loop = true
	p.mu.Unlock()
	if run {
		go p.run()
	}
	return nil
}

// checkAmp vor einem automatischen Titelwechsel: SA30 muss eingeschaltet sein und auf NET/USB stehen. Sonst
// nichts übergeben (UPnP könnte ihn sonst wieder aufwecken bzw. den Eingang umschalten).
func (p *Player) checkAmp() error {
	a := p.amp
	a.ensureConnected(5 * time.Second)
	if !a.state.Bool("connected") {
		return ampError{Code: "not_connected", Msg: "Nicht mit dem Verstärker verbunden"}
	}
	if !a.state.Bool("power") {
		return ampError{Code: "music_amp_off", Msg: "Der SA30 ist im Standby"}
	}
	if in, ok := a.state.Int("input"); ok && in != 0x0B {
		return ampError{Code: "music_other_input", Msg: "Der SA30 steht auf einem anderen Eingang"}
	}
	return nil
}

var (
	tagRe = map[string]*regexp.Regexp{}
	tagMu sync.Mutex
)

func soapTag(body, tag string) string {
	tagMu.Lock()
	re, ok := tagRe[tag]
	if !ok {
		re = regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?` + tag + `(?:\s[^>]*)?>([^<]*)</`)
		tagRe[tag] = re
	}
	tagMu.Unlock()
	if m := re.FindStringSubmatch(body); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// parseHMS: "0:03:12.500" oder "NOT_IMPLEMENTED" -> Sekunden, ok.
func parseHMS(s string) (float64, bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	sec, e3 := strconv.ParseFloat(parts[2], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, false
	}
	return float64(h*3600+m*60) + sec, true
}

func hms(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// run fragt den Renderer ab, solange der Player aktiv ist.
func (p *Player) run() {
	p.ev.start()
	defer func() {
		p.ev.stop()
		p.mu.Lock()
		p.loop = false
		p.mu.Unlock()
	}()
	for {
		p.mu.Lock()
		active, status, gen := p.active, p.status, p.gen
		paused := p.pausedAt
		p.mu.Unlock()
		if !active {
			return
		}
		wait := time.Second
		if status == "paused" {
			wait = 3 * time.Second
			if time.Since(paused) > time.Hour { // lange pausiert: Steuerung abgeben, Warteschlange bleibt
				p.mu.Lock()
				if p.pl != nil {
					p.resumeTried = p.pl.url // diese Playlist nicht gleich wieder übernehmen (resumeWatch)
				}
				p.mu.Unlock()
				p.release("stopped")
				return
			}
		}
		if p.ev.usable() { // der SA30 meldet Änderungen selbst: nur zur Sicherheit (und für die Position) nachfragen
			wait = 5 * time.Second
			if status == "paused" {
				wait = 10 * time.Second
			}
		}
		if p.plFast() {
			wait = 400 * time.Millisecond // geänderte Warteschlange: Titelwechsel schnell bemerken und Playlist erneuern
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-p.ev.wakeC():
			timer.Stop()
			time.Sleep(150 * time.Millisecond) // zusammengehörige Meldungen abwarten
		}
		if p.plMode {
			p.plTick(gen)
		} else {
			p.tick(gen)
		}
	}
}

func (p *Player) tick(gen int) {
	// andere Quelle am SA30 gewählt oder ausgeschaltet: nichts mehr steuern
	a := p.amp
	if a.state.Bool("connected") {
		if pw := a.state.Get("power"); pw == false {
			a.addEvent("Musik: SA30 im Standby, Wiedergabe beendet")
			p.release("stopped")
			return
		}
		if in, ok := a.state.Int("input"); ok && in != 0x0B {
			a.addEvent("Musik: anderer Eingang gewählt, Wiedergabe beendet")
			p.release("stopped")
			return
		}
	}
	ctrl, err := p.radio.controlURL()
	if err != nil {
		return
	}
	ti, err1 := soap(ctrl, "GetTransportInfo", "")
	pi, err2 := soap(ctrl, "GetPositionInfo", "")
	if err1 != nil || err2 != nil {
		return
	}
	state := soapTag(ti, "CurrentTransportState")
	uri := soapTag(pi, "TrackURI")
	rel, relOK := parseHMS(soapTag(pi, "RelTime"))
	dur, durOK := parseHMS(soapTag(pi, "TrackDuration"))

	p.mu.Lock()
	if gen != p.gen || !p.active {
		p.mu.Unlock()
		return
	}
	since := time.Since(p.setAt)
	// lückenlos weitergeschaltet?
	if uri != "" && p.nextURI != "" && uri == p.nextURI && uri != p.curURI {
		p.advancedLocked()
		p.mu.Unlock()
		a.addEvent("Musik: lückenlos zum nächsten Titel")
		p.ev.poke() // nächsten Titel gleich vorab übergeben, nicht erst bei der nächsten Abfrage
		return
	}
	if uri != "" && uri != p.curURI && since > 6*time.Second {
		p.mu.Unlock()
		a.addEvent(p.redact("Musik: SA30 spielt etwas anderes (" + truncRunes(uri, 120) + "), Steuerung abgegeben"))
		p.release("stopped")
		return
	}
	if relOK && (state == "PLAYING" || state == "PAUSED_PLAYBACK") {
		p.pos, p.posAt = rel, time.Now()
	}
	if durOK && dur > 0 {
		p.dur = dur
	}
	var next bool
	switch state {
	case "PLAYING":
		p.seen, p.status, p.fails, p.errMsg = true, "playing", 0, ""
	case "PAUSED_PLAYBACK":
		p.seen = true
		if p.status != "paused" {
			p.pausedAt = time.Now()
		}
		p.status = "paused"
	case "TRANSITIONING":
		if !p.seen {
			p.status = "loading"
		}
	case "STOPPED", "NO_MEDIA_PRESENT", "":
		switch {
		case since < 4*time.Second:
			// Renderer startet noch
		case p.seen && (p.dur <= 0 || p.estPosLocked() >= p.dur-6):
			next = true // Titel zu Ende
		case p.seen:
			// mitten im Titel gestoppt (am Gerät oder in einer anderen App): nicht weiterschalten
			p.mu.Unlock()
			a.addEvent("Musik: am SA30 gestoppt")
			p.release("stopped")
			return
		case since > 20*time.Second:
			p.fails++
			next = true
			a.addEvent("Musik: Titel startet nicht, überspringe")
		}
	}
	// nächsten Titel vorab übergeben (lückenlos), sobald der aktuelle läuft
	var setNext *MusicItem
	clearNext := false
	if p.seen && p.gapless >= 0 && !next {
		n, ok := p.nextIndexLocked()
		switch {
		case ok && p.nextFor != p.queue[n].ID:
			t := p.queue[n]
			setNext = &t
			p.nextFor = t.ID
		case !ok && p.nextURI != "": // Warteschlange geändert, kein nächster Titel mehr: Vorab-Titel zurücknehmen
			clearNext = true
			p.nextURI, p.nextID, p.nextFor = "", "", ""
		}
	}
	if next && p.fails >= 3 {
		p.mu.Unlock()
		p.fail("Mehrere Titel ließen sich nicht abspielen")
		p.release("stopped")
		return
	}
	if !next {
		p.publishLocked(false)
		p.mu.Unlock()
		if setNext != nil {
			p.sendNext(gen, *setNext)
		} else if clearNext {
			if ctrl, err := p.radio.controlURL(); err == nil {
				soap(ctrl, "SetNextAVTransportURI", "<NextURI></NextURI><NextURIMetaData></NextURIMetaData>")
			}
		}
		return
	}
	n, ok := p.nextIndexLocked()
	p.mu.Unlock()
	if !ok {
		a.addEvent("Musik: Warteschlange zu Ende")
		p.mu.Lock()
		p.pos = 0
		p.mu.Unlock()
		p.release("stopped")
		return
	}
	p.mu.Lock()
	if gen != p.gen {
		p.mu.Unlock()
		return
	}
	p.idx = n
	p.mu.Unlock()
	if err := p.startCurrent(false); err != nil {
		a.addEvent("Musik: nächster Titel nicht gestartet: " + err.Error())
	}
}

// estPosLocked: zuletzt gemeldete Position plus seither vergangene Zeit (beim Spielen). Wichtig, wenn nur alle 5 s
// nachgefragt wird: Das Titelende wird sonst für einen Stopp mitten im Titel gehalten.
func (p *Player) estPosLocked() float64 {
	if p.status == "playing" {
		return p.pos + time.Since(p.posAt).Seconds()
	}
	return p.pos
}

func (p *Player) nextIndexLocked() (int, bool) {
	n := p.idx + 1
	if n >= len(p.queue) {
		if !p.repeat || len(p.queue) == 0 {
			return 0, false
		}
		n = 0
	}
	return n, true
}

// advancedLocked: Der Renderer spielt den vorab übergebenen Titel.
func (p *Player) advancedLocked() {
	n, ok := -1, false
	for k := 1; k <= len(p.queue); k++ { // der Titel, der vorab übergeben wurde
		i := (p.idx + k) % len(p.queue)
		if p.queue[i].ID == p.nextID {
			n, ok = i, true
			break
		}
	}
	if !ok {
		if n, ok = p.nextIndexLocked(); !ok {
			return
		}
	}
	p.idx = n
	t := p.queue[n]
	p.cur = p.nextStream // beim Vorab-Übergeben ermittelt
	p.curURI, p.nextURI, p.nextFor, p.nextID = p.nextURI, "", "", ""
	p.pos, p.dur, p.posAt, p.setAt, p.seen, p.status = 0, t.Duration, time.Now(), time.Now(), true, "playing"
	p.gapless = 1
	p.publishLocked(true)
}

func (p *Player) sendNext(gen int, t MusicItem) {
	src := p.src()
	if src == nil {
		return
	}
	s := src.Stream(t)
	if s.URL == "" {
		return // kein Stream (Fehler oder nicht sendbares Format): der Titelwechsel per Abfrage meldet es dann
	}
	ctrl, err := p.radio.controlURL()
	if err != nil {
		return
	}
	_, err = soap(ctrl, "SetNextAVTransportURI", "<NextURI>"+xesc(s.URL)+"</NextURI><NextURIMetaData>"+xesc(trackDIDL(t, s))+"</NextURIMetaData>")
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if p.gapless >= 0 {
			p.gapless = -1
			p.amp.addEvent("Musik: SA30 kennt SetNextAVTransportURI nicht (" + err.Error() + "), Titelwechsel per Abfrage")
		}
		return
	}
	if gen == p.gen {
		p.nextURI, p.nextID, p.nextStream = s.URL, t.ID, s
	}
}

func (p *Player) diag() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	g := map[int]string{0: "unbekannt", 1: "ja", -1: "nein"}[p.gapless]
	cur := "–"
	if p.idx < len(p.queue) {
		cur = fmt.Sprintf("%d/%d %q", p.idx+1, len(p.queue), p.queue[p.idx].Title)
	}
	ev := ""
	if p.ev != nil {
		ev = "\n  " + p.ev.diag()
	}
	if p.plMode {
		g = "Playlist im SA30"
		if p.pl != nil {
			g += fmt.Sprintf(" (%d Titel, Track %d, %s)", len(p.pl.win), p.pl.track, map[bool]string{true: "wird erneuert", false: "aktuell"}[p.pl.dirty])
		}
	}
	return fmt.Sprintf("Player: %s, aktiv: %s, Titel %s, Position %.0f/%.0f s, lückenlos: %s\n  Stream: %s%s",
		p.status, pyBool(p.active), cur, p.pos, p.dur, g, p.redact(p.curURI), ev)
}

// trackDIDL: Metadaten für den SA30 (Titel, Interpret, Album, Cover, Dauer).
func trackDIDL(t MusicItem, s Stream) string {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="` + xesc(t.ID) + `" parentID="0" restricted="1">`)
	b.WriteString("<dc:title>" + xesc(t.Title) + "</dc:title><upnp:class>object.item.audioItem.musicTrack</upnp:class>")
	if t.Artist != "" {
		b.WriteString("<dc:creator>" + xesc(t.Artist) + "</dc:creator><upnp:artist>" + xesc(t.Artist) + "</upnp:artist>")
	}
	if t.Album != "" {
		b.WriteString("<upnp:album>" + xesc(t.Album) + "</upnp:album>")
	}
	if t.No > 0 {
		b.WriteString("<upnp:originalTrackNumber>" + strconv.Itoa(t.No) + "</upnp:originalTrackNumber>")
	}
	if s.ArtURL != "" {
		b.WriteString("<upnp:albumArtURI>" + xesc(s.ArtURL) + "</upnp:albumArtURI>")
	}
	attrs := ""
	if t.Duration > 0 {
		attrs += ` duration="` + hms(t.Duration) + `.000"`
	}
	if m := t.Media; m != nil && !s.Transcoded {
		if m.Size > 0 {
			attrs += ` size="` + strconv.FormatInt(m.Size, 10) + `"`
		}
		if m.Rate > 0 {
			attrs += ` sampleFrequency="` + strconv.Itoa(m.Rate) + `"`
		}
		if m.Bits > 0 {
			attrs += ` bitsPerSample="` + strconv.Itoa(m.Bits) + `"`
		}
		if m.Channels > 0 {
			attrs += ` nrAudioChannels="` + strconv.Itoa(m.Channels) + `"`
		}
	}
	flags := "*"
	if s.Transcoded {
		flags = "DLNA.ORG_OP=00;DLNA.ORG_CI=1"
	}
	b.WriteString(`<res protocolInfo="http-get:*:` + s.Mime + `:` + flags + `"` + attrs + `>` + xesc(s.URL) + "</res></item></DIDL-Lite>")
	return b.String()
}
