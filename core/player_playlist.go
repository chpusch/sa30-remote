package core

// Wiedergabe als Playlist im SA30 (ADR 0002, Art C; in der iOS- und Mac-App).
//
// Der Kern übergibt dem SA30 nicht jeden Titel einzeln, sondern eine DIDL_S-Playlist mit bis zu plWindow Titeln
// (ab dem gewählten Titel). Der SA30 (Rygel) lädt sie einmal beim SetAVTransportURI, holt danach jeden Titel selbst
// vom Musikserver und schaltet selbst weiter. So läuft die Musik weiter, wenn die App im Hintergrund ist, das iPhone
// gesperrt ist oder der Mac schläft. Am Gerät erprobt mit dem früheren Playlist-Test (2.12.x, Stand fe77c72):
//   - Rygel 0.38.3 vergleicht den Content-Type wörtlich mit "text/xml" und prüft per HEAD contentFeatures (DIDL_S).
//   - Vor dem Wechsel auf eine Playlist Titel 1 einzeln übergeben (ohne Play), sonst behält Rygel den Medientyp der
//     letzten Einzeladresse (kein Ton, TRANSITIONING).
//   - Play nach dem Ersetzen einer laufenden Liste → 701 (spielt schon), kein Fehler.
//   - Next/Previous und Seek TRACK_NR wirken sofort; GetPositionInfo meldet Track n und TrackURI; REL_TIME-Spulen
//     erst, wenn der Titel wieder PLAYING meldet.
//   - Ersetzen am Titelende fällt nicht auf, sofort ersetzen ist hörbar (Titel beginnt neu).
//
// Solange die App läuft, verfolgt der Kern den laufenden Titel (Track n → Index in der Warteschlange). Änderungen an
// der Warteschlange (Einreihen, Entfernen, Wiederholen) übernimmt er beim nächsten Titelwechsel mit einer neuen
// Playlist ab dem gerade begonnenen Titel. Ebenso kurz vor dem Ende der Playlist, wenn die Warteschlange länger ist.

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// plWindow: Titel je Playlist. 1000 Titel lud der SA30 in 1,8 s, 5 Titel in 0,1 s. 100 Titel reichen für viele
// Stunden ohne App; danach endet die Musik, bis die App wieder läuft.
const plWindow = 100

// plState: die Playlist, die der SA30 gerade spielt.
type plState struct {
	url     string   // Adresse der Playlist-Datei
	win     []int    // Index in der Warteschlange je Titel der Playlist
	ids     []string // Titel-ID je Eintrag (Warteschlange kann sich inzwischen verschoben haben)
	strs    []Stream // Stream je Eintrag
	track   int      // zuletzt gemeldeter Track (1-basiert)
	playing bool     // diesen Track schon spielen gesehen (sonst lief er, während die App schlief)
	dirty   bool     // Warteschlange geändert: beim nächsten Titelwechsel neue Playlist
}

// plFast: Titelwechsel schnell bemerken, weil danach eine neue Playlist fällig ist.
func (p *Player) plFast() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pl != nil && p.pl.dirty && p.status == "playing"
}

// plWindowLocked: Warteschlangen-Indizes ab idx (mit Wiederholen: von vorn weiter), höchstens plWindow.
func (p *Player) plWindowLocked(idx int) []int {
	var win []int
	for k := 0; k < plWindow; k++ {
		i := idx + k
		if i >= len(p.queue) {
			if !p.repeat || len(p.queue) == 0 {
				break
			}
			i %= len(p.queue)
		}
		win = append(win, i)
	}
	return win
}

// plStreams ermittelt die Stream-Adressen (parallel, gemerkt je Titel-ID: Navidrome fragt je Titel nach).
func (p *Player) plStreams(src MusicSource, tracks []MusicItem) []Stream {
	out := make([]Stream, len(tracks))
	p.mu.Lock()
	cache := p.streams
	if cache == nil {
		cache = map[string]Stream{}
		p.streams = cache
	}
	todo := []int{}
	for i, t := range tracks {
		if s, ok := cache[t.ID]; ok {
			out[i] = s
		} else {
			todo = append(todo, i)
		}
	}
	p.mu.Unlock()
	var wg sync.WaitGroup
	ch := make(chan int)
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range ch {
				out[i] = src.Stream(tracks[i])
			}
		}()
	}
	for _, i := range todo {
		ch <- i
	}
	close(ch)
	wg.Wait()
	p.mu.Lock()
	if p.streams != nil {
		for _, i := range todo {
			if out[i].URL != "" {
				p.streams[tracks[i].ID] = out[i]
			}
		}
	}
	p.mu.Unlock()
	return out
}

// plStart spielt queue[idx]: liegt der Titel in der laufenden (aktuellen) Playlist, springt der SA30 per Seek TRACK_NR
// dorthin; sonst bekommt er eine neue Playlist ab diesem Titel.
func (p *Player) plStart() error {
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
	idx := p.idx
	if pl := p.pl; pl != nil && p.active && !pl.dirty {
		if k := pl.find(idx, p.queue[idx].ID); k >= 0 {
			p.mu.Unlock()
			return p.plJump(k)
		}
	}
	win := p.plWindowLocked(idx)
	tracks := make([]MusicItem, len(win))
	for i, q := range win {
		tracks[i] = p.queue[q]
	}
	p.gen++
	gen := p.gen
	p.active, p.status, p.pl = true, "loading", nil
	p.curURI, p.nextURI, p.nextFor, p.nextID = "", "", "", ""
	p.pos, p.dur, p.posAt, p.seen, p.setAt = 0, tracks[0].Duration, time.Now(), false, time.Now()
	p.publishLocked(true)
	p.mu.Unlock()
	p.amp.state.Set("radio", nil) // Webradio ist damit beendet

	strs := p.plStreams(src, tracks)
	// Ungetestete Formate (z. B. FLAC über 384 kHz, Mehrkanal, Dolby/DTS vom UPnP-Server) kommen nicht in die Playlist.
	if strs[0].URL == "" && strings.HasPrefix(strs[0].Note, "über der Grenze") {
		p.amp.addEvent(fmt.Sprintf("Musik: %q nicht gesendet (%s)", tracks[0].Title, strs[0].Note))
		p.plFailed(gen)
		return ampError{Code: "music_format", Msg: "Dieses Format spielt der SA30 nicht ab (" + strings.TrimPrefix(strs[0].Note, "über der Grenze des SA30, nicht gesendet: ") + ")"}
	}
	for k := len(strs) - 1; k > 0; k-- {
		if strs[k].URL == "" {
			p.amp.addEvent(fmt.Sprintf("Musik: %q nicht in die Playlist (%s)", tracks[k].Title, strs[k].Note))
			win = append(win[:k:k], win[k+1:]...)
			tracks = append(tracks[:k:k], tracks[k+1:]...)
			strs = append(strs[:k:k], strs[k+1:]...)
		}
	}
	var body strings.Builder
	body.WriteString(didlHead)
	for i, t := range tracks {
		body.WriteString(didlItem(t, strs[i]))
	}
	body.WriteString("</DIDL-Lite>")
	plsURL, err := p.plServe([]byte(body.String()))
	if err != nil {
		p.amp.addEvent("Musik: Playlist nicht bereitgestellt: " + err.Error())
		p.plFailed(gen)
		return err
	}
	p.mu.Lock()
	saved := p.plSaveLocked(src.Kind(), win) // Warteschlange im SA30 ablegen: andere/neu gestartete Apps übernehmen sie
	p.mu.Unlock()
	meta := didlHead + `<item id="sa30-playlist" parentID="0" restricted="1"><dc:title>` + xesc(tracks[0].Title) + `</dc:title>` +
		`<upnp:class>object.item</upnp:class>` + saved + `<res protocolInfo="http-get:*:text/xml:DLNA.ORG_PN=DIDL_S">` + xesc(plsURL) + `</res></item></DIDL-Lite>`

	p.radio.playLock.Lock()
	var last error
	sent := time.Now()
	for i := 0; i < 3; i++ {
		ctrl, err := p.radio.controlURL()
		if err == nil {
			soap(ctrl, "Stop", "")
			// Medientyp des ersten Titels setzen (Rygel übernimmt ihn sonst nicht von der Playlist)
			soap(ctrl, "SetAVTransportURI", "<CurrentURI>"+xesc(strs[0].URL)+"</CurrentURI><CurrentURIMetaData>"+
				xesc(trackDIDL(tracks[0], strs[0]))+"</CurrentURIMetaData>")
			_, err = soapT(ctrl, "SetAVTransportURI", "<CurrentURI>"+xesc(plsURL)+"</CurrentURI><CurrentURIMetaData>"+
				xesc(meta)+"</CurrentURIMetaData>", 60*time.Second)
			if err == nil {
				err = playOK(soap(ctrl, "Play", "<Speed>1</Speed>"))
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
	p.radio.noteStream(p.redact(plsURL), "text/xml (DIDL_S)")
	if last != nil {
		p.amp.addEvent("Musik: Playlist abgelehnt: " + last.Error())
		p.plFailed(gen)
		return last
	}
	p.amp.addEvent(p.redact(fmt.Sprintf("Musik: Playlist mit %d Titeln an den SA30 (%.1f s), ab %q (%s) → %s",
		len(tracks), time.Since(sent).Seconds(), tracks[0].Title, tracks[0].Format, plsURL)))
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	p.mu.Lock()
	if p.gen == gen {
		p.pl = &plState{url: plsURL, win: win, ids: ids, strs: strs, track: 1}
		p.cur, p.curURI, p.setAt = strs[0], strs[0].URL, time.Now()
	}
	run := !p.loop
	p.loop = true
	p.mu.Unlock()
	if run {
		go p.run()
	}
	return nil
}

// playOK: Play mit 701 („Transition not available“) heißt: spielt schon (neue Liste in laufender Wiedergabe).
func playOK(_ string, err error) error {
	var ae ampError
	if errors.As(err, &ae) && strings.HasSuffix(ae.Detail, " 701") {
		return nil
	}
	return err
}

func (p *Player) plFailed(gen int) {
	p.mu.Lock()
	if p.gen == gen {
		p.active, p.status, p.pl = false, "stopped", nil
		p.publishLocked(true)
	}
	p.mu.Unlock()
}

// find: Eintrag der Playlist für Warteschlangen-Index idx (Titel-ID muss noch passen), ab dem laufenden Track.
func (pl *plState) find(idx int, id string) int {
	for d := 0; d < len(pl.win); d++ {
		k := (pl.track - 1 + d) % len(pl.win)
		if pl.win[k] == idx && pl.ids[k] == id {
			return k
		}
	}
	return -1
}

// plJump: innerhalb der Playlist springen (Seek TRACK_NR, k 0-basiert).
func (p *Player) plJump(k int) error {
	ctrl, err := p.radio.controlURL()
	if err != nil {
		return err
	}
	if _, err := soap(ctrl, "Seek", "<Unit>TRACK_NR</Unit><Target>"+strconv.Itoa(k+1)+"</Target>"); err != nil {
		return err
	}
	p.mu.Lock()
	if p.pl != nil && k < len(p.pl.win) {
		p.plTrackLocked(k + 1)
		p.status = "loading"
		p.publishLocked(true)
	}
	p.mu.Unlock()
	return nil
}

// plTrackLocked: der SA30 spielt Track n der Playlist.
func (p *Player) plTrackLocked(n int) {
	pl := p.pl
	pl.track, pl.playing = n, false
	if pl.win[n-1] >= 0 { // -1: Titel außerhalb des übernommenen Ausschnitts (Wiederaufnahme)
		p.idx = pl.win[n-1]
	}
	if pl.ids[n-1] != "" && (p.idx >= len(p.queue) || p.queue[p.idx].ID != pl.ids[n-1]) {
		// Warteschlange hat sich inzwischen verschoben: Titel per ID suchen
		for i, t := range p.queue {
			if t.ID == pl.ids[n-1] {
				p.idx = i
				break
			}
		}
	}
	if pl.strs[n-1].URL != "" { // nach einer Wiederaufnahme kennt der Kern die Stream-Adressen der alten Liste nicht
		p.cur, p.curURI = pl.strs[n-1], pl.strs[n-1].URL
	}
	p.pos, p.posAt, p.setAt = 0, time.Now(), time.Now()
	if p.idx < len(p.queue) {
		p.dur = p.queue[p.idx].Duration
	}
}

// plTick: Zustand des SA30 abfragen (wie tick, für die Playlist).
func (p *Player) plTick(gen int) {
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
	mi, err3 := soap(ctrl, "GetMediaInfo", "")
	if err1 != nil || err2 != nil || err3 != nil {
		return
	}
	state := soapTag(ti, "CurrentTransportState")
	track, _ := strconv.Atoi(soapTag(pi, "Track"))
	cur := soapTag(mi, "CurrentURI")
	rel, relOK := parseHMS(soapTag(pi, "RelTime"))
	dur, durOK := parseHMS(soapTag(pi, "TrackDuration"))

	p.mu.Lock()
	pl := p.pl
	if gen != p.gen || !p.active || pl == nil {
		p.mu.Unlock()
		return
	}
	since := time.Since(p.setAt)
	if cur != "" && cur != pl.url && cur != pl.strs[0].URL && since > 6*time.Second {
		p.mu.Unlock()
		a.addEvent(p.redact("Musik: SA30 spielt etwas anderes (" + truncRunes(cur, 120) + "), Steuerung abgegeben"))
		p.release("stopped")
		return
	}
	changed := false
	if track >= 1 && track <= len(pl.win) && track != pl.track {
		p.plTrackLocked(track)
		changed = true
		since = 0
		p.seen = true // der SA30 hat weitergeschaltet, die Playlist lief also
	}
	if relOK && (state == "PLAYING" || state == "PAUSED_PLAYBACK") {
		p.pos, p.posAt = rel, time.Now()
	}
	if durOK && dur > 0 {
		p.dur = dur
	}
	renew, ended := false, false
	switch state {
	case "PLAYING":
		p.seen, p.status, p.fails, p.errMsg = true, "playing", 0, ""
		pl.playing = true
		// neue Playlist: Warteschlange geändert (beim Titelwechsel) oder Ende der Playlist naht, Warteschlange geht weiter
		more := len(pl.win) == plWindow
		renew = changed && (pl.dirty || (more && len(pl.win)-pl.track < 3))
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
		case p.seen && pl.track >= len(pl.win) && (!pl.playing || p.dur <= 0 || p.estPosLocked() >= p.dur-6):
			// letzter Titel der Playlist zu Ende (oder er lief und endete, während die App schlief)
			ended = true
		case p.seen:
			p.mu.Unlock()
			a.addEvent("Musik: am SA30 gestoppt")
			p.release("stopped")
			return
		case since > 20*time.Second:
			p.mu.Unlock()
			p.fail("Der SA30 hat die Playlist nicht abgespielt")
			a.addEvent("Musik: Playlist startet nicht")
			p.release("stopped")
			return
		}
	}
	if !renew && !ended {
		p.publishLocked(changed)
		p.mu.Unlock()
		return
	}
	if ended {
		n, ok := p.nextIndexLocked()
		if !ok {
			p.pos = 0
			p.mu.Unlock()
			a.addEvent("Musik: Warteschlange zu Ende")
			p.release("stopped")
			return
		}
		p.idx = n
	}
	p.mu.Unlock()
	if renew {
		a.addEvent("Musik: neue Playlist ab dem laufenden Titel (Warteschlange geändert oder Playlist fast zu Ende)")
	}
	if err := p.startCurrent(false); err != nil {
		a.addEvent("Musik: neue Playlist nicht gestartet: " + err.Error())
	}
}

// ---- Playlist-Datei für den SA30 ----

// plServer liefert die Playlist-Datei an den SA30. Eigener kleiner HTTP-Dienst auf der IP, über die der Kern den SA30
// erreicht (die App lauscht sonst nur auf 127.0.0.1). Abrufbar nur mit dem Zufallstoken der aktuellen bzw. vorigen
// Playlist; sie enthält die Stream-Adressen mit Zugangsdaten des Musikservers.
type plServer struct {
	mu    sync.Mutex
	ip    string
	base  string
	ln    net.Listener
	files map[string][]byte
	order []string
}

// plServe stellt body bereit und gibt die Adresse für den SA30 zurück.
func (p *Player) plServe(body []byte) (string, error) {
	host := p.amp.Host()
	if host == "" {
		return "", errors.New("kein Verstärker gewählt")
	}
	ip, err := localIPFor(host)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	if p.plsrv == nil {
		p.plsrv = &plServer{files: map[string][]byte{}}
	}
	s := p.plsrv
	p.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil || s.ip != ip {
		if s.ln != nil {
			s.ln.Close()
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
		if err != nil {
			return "", err
		}
		s.ln, s.ip = ln, ip
		s.base = "http://" + ln.Addr().String()
		srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(ln)
	}
	tok := newToken()
	s.files[tok] = body
	s.order = append(s.order, tok)
	for len(s.order) > 2 { // nur aktuelle und vorige Playlist
		delete(s.files, s.order[0])
		s.order = s.order[1:]
	}
	return s.base + "/pl/" + tok + ".xml", nil
}

// localIPFor: eigene IP auf dem Weg zum Verstärker (UDP-„Verbindung“ sendet nichts).
func localIPFor(host string) (string, error) {
	c, err := net.Dial("udp4", net.JoinHostPort(host, "9"))
	if err != nil {
		return "", err
	}
	defer c.Close()
	ip := c.LocalAddr().(*net.UDPAddr).IP
	if ip.IsLoopback() && !net.ParseIP(host).IsLoopback() {
		return "", errors.New("keine Netzwerkadresse zum Verstärker")
	}
	return ip.String(), nil
}

func (s *plServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/pl/"), ".xml")
	s.mu.Lock()
	body, ok := s.files[tok]
	s.mu.Unlock()
	if !ok || (r.Method != "GET" && r.Method != "HEAD") {
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(404)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/xml") // Rygel 0.38.3 vergleicht wörtlich (mit charset → Fehler 714)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("contentFeatures.dlna.org", "DLNA.ORG_PN=DIDL_S")
	h.Set("transferMode.dlna.org", "Interactive")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	if r.Method == "GET" {
		w.Write(body)
	}
}

const didlHead = `<?xml version="1.0" encoding="utf-8"?><DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" ` +
	`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">`

// didlItem: <item>…</item> aus trackDIDL (ohne den DIDL-Lite-Rahmen).
func didlItem(t MusicItem, s Stream) string {
	d := trackDIDL(t, s)
	if i := strings.Index(d, "<item"); i >= 0 {
		d = d[i:]
	}
	return strings.TrimSuffix(d, "</DIDL-Lite>")
}
