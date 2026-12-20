package core

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	//go:embed web/index.html
	pageHTML string
	//go:embed web/icon.svg
	iconSVG []byte
	//go:embed web/icon-192.png
	iconPNG []byte
)

const manifestTpl = `{"name": "SA30 Remote", "short_name": "SA30", "start_url": "/", "display": "standalone", "background_color": "#0a0a0c", "theme_color": "#0a0a0c", "icons": [{"src": "/icon-192.png?v=__SA30_BUILD__", "sizes": "192x192", "type": "image/png", "purpose": "any"}, {"src": "/icon.svg?v=__SA30_BUILD__", "sizes": "any", "type": "image/svg+xml"}]}`

type Server struct {
	cfg    *Config
	amp    *Amp
	radio  *Radio
	setup  *MusicSetup
	player *Player
	page   []byte
}

func newServer(cfg *Config, a *Amp, r *Radio, ms *MusicSetup, p *Player) *Server {
	page := strings.NewReplacer("__SA30_BUILD__", Build, "__SA30_VERSION__", Version).Replace(pageHTML)
	return &Server{cfg: cfg, amp: a, radio: r, setup: ms, player: p, page: []byte(page)}
}

func (s *Server) send(w http.ResponseWriter, body []byte, ctype, cache string) {
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", cache)
	h.Set("X-SA30-Version", Version+"+"+Build)
	h.Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(200)
	w.Write(body)
}

func writeJSON(w http.ResponseWriter, v any, code int) {
	var body []byte
	switch x := v.(type) {
	case []byte:
		body = x
	default:
		body, _ = json.Marshal(v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(code)
	w.Write(body)
}

// authorized: optionaler Passwortschutz. /healthz bleibt offen (Docker-Healthcheck).
func (s *Server) authorized(w http.ResponseWriter, r *http.Request) bool {
	if s.cfg.AuthPass == "" || strings.HasPrefix(r.URL.Path, "/healthz") {
		return true
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Basic ") {
		user, pw := "", ""
		if raw, err := base64.StdEncoding.DecodeString(h[6:]); err == nil {
			user, pw, _ = strings.Cut(string(raw), ":")
		}
		if subtle.ConstantTimeCompare([]byte(user), []byte(s.cfg.AuthUser)) == 1 &&
			subtle.ConstantTimeCompare([]byte(pw), []byte(s.cfg.AuthPass)) == 1 {
			return true
		}
	}
	// App (WKWebView): EventSource und fetch können keinen Authorization-Header mitschicken, das Cookie schon.
	if s.cfg.AuthCookie != "" {
		if c, err := r.Cookie(s.cfg.AuthCookie); err == nil &&
			subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.cfg.AuthPass)) == 1 {
			return true
		}
	}
	body := []byte("Anmeldung erforderlich / Login required")
	w.Header().Set("WWW-Authenticate", `Basic realm="SA30 Remote", charset="UTF-8"`)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(401)
	w.Write(body)
	return false
}

// fromOwnPage: Schutz gegen fremde Webseiten, die im Hintergrund Befehle schicken (CSRF).
// Befehle müssen als JSON kommen (fremde Seiten können das nicht ohne CORS-Freigabe, die es hier nicht gibt)
// und, falls der Browser es mitteilt, von derselben Adresse stammen.
func fromOwnPage(r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if ct != "application/json" {
		return false
	}
	if site := strings.ToLower(r.Header.Get("Sec-Fetch-Site")); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		s.get(w, r)
	case "HEAD":
		s.head(w, r)
	case "POST":
		s.post(w, r)
	case "NOTIFY": // UPnP-Ereignisse des SA30 (ohne Anmeldung, Token in der Adresse)
		if strings.HasPrefix(r.URL.Path, "/upnp/event/") {
			s.player.ev.handle(w, r)
			return
		}
		w.WriteHeader(http.StatusNotImplemented)
	default:
		// bewusst kein CORS/OPTIONS: Preflight-Anfragen fremder Seiten scheitern
		w.WriteHeader(http.StatusNotImplemented)
	}
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") || path == "/events" {
		// Nur echte Nutzung zählt. Die Seite selbst nicht: Dort muss erst der Haftungshinweis bestätigt
		// werden, bevor eine Verbindung zum Verstärker entsteht. Healthcheck, Icons, Radio-Weiterleitung auch nicht.
		s.amp.touch()
		s.player.ev.noteHost(r) // LAN-Adresse als mögliche Rückmeldeadresse für UPnP-Ereignisse
	}
	switch {
	case path == "/":
		s.send(w, s.page, "text/html; charset=utf-8", "no-store")
	case path == "/healthz":
		writeJSON(w, map[string]any{"ok": true, "connected": s.amp.state.Bool("connected")}, 200)
	case path == "/manifest.webmanifest":
		s.send(w, []byte(strings.ReplaceAll(manifestTpl, "__SA30_BUILD__", Build)), "application/manifest+json", "no-cache")
	case path == "/icon.svg" || path == "/favicon.svg":
		s.send(w, iconSVG, "image/svg+xml", "max-age=86400")
	case path == "/icon-192.png" || path == "/apple-touch-icon.png" || path == "/apple-touch-icon-precomposed.png":
		s.send(w, iconPNG, "image/png", "max-age=86400")
	case path == "/api/state":
		writeJSON(w, s.amp.stateJSON(), 200)
	case path == "/api/radio/search":
		res, err := radioSearch(strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("country"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, res, 200)
	case strings.HasPrefix(path, "/api/music/"):
		s.musicGet(w, r)
	case path == "/api/diag":
		lang := r.URL.Query().Get("lang")
		text := s.amp.diag(lang)
		if host := s.amp.Host(); host != "" {
			s.radio.controlURL()
			info, lastPlay := s.radio.diagInfo(lang)
			format := "\n\nUPnP: %s\nRadio-Stream (holt der SA30 selbst): %s\nWeb-Oberfläche: %s"
			if lang == "en" {
				format = "\n\nUPnP: %s\nRadio stream (fetched by the SA30): %s\nWeb interface: %s"
			}
			text += fmt.Sprintf(format, info, lastPlay, webProbe(host))
			text += tr2(lang, "\n\nUPnP-Dienste des SA30:\n", "\n\nUPnP services of the SA30:\n") + upnpSurvey(host)
		}
		if src := s.player.src(); src != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			how := map[bool]string{true: "Umgebungsvariablen", false: "in der App eingerichtet"}[s.setup.locked]
			text += tr2(lang, "\n\nMusikserver: ", "\n\nMusic server: ") + src.Diag(ctx) + "\n  Einrichtung: " + how + "\n" + s.player.diag()
			cancel()
		}
		body := []byte(text)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.WriteHeader(200)
		w.Write(body)
	case path == "/api/scan":
		extra := []string{r.URL.Query().Get("net")}
		extra = append(extra, clientNets(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-Ip"))...)
		found, scanned := scan(s.amp.Host(), s.amp.state, extra...)
		w.Header().Set("X-SA30-Scanned", strings.Join(scanned, ", "))
		writeJSON(w, found, 200)
	case path == "/events":
		s.events(w, r)
	default:
		writeJSON(w, map[string]string{"error": "not found"}, 404)
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		w.WriteHeader(500)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // Reverse-Proxys sollen Events nicht puffern
	w.WriteHeader(200)
	ch := s.amp.state.Subscribe()
	defer func() {
		s.amp.state.Unsubscribe(ch)
		s.amp.touch() // Ruhezeit läuft ab dem Schließen der letzten Seite
	}()
	if _, err := fmt.Fprintf(w, "data: %s\n\n", s.amp.stateJSON()); err != nil {
		return
	}
	fl.Flush()
	ping := time.NewTicker(5 * time.Second) // kurzes Ping-Intervall: geschlossene Seiten schnell bemerken
	defer ping.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, err = fmt.Fprintf(w, "data: %s\n\n", msg)
		case <-ping.C:
			_, err = io.WriteString(w, ": ping\n\n")
		}
		if err != nil {
			return
		}
		fl.Flush()
	}
}

func (s *Server) head(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(404)
}

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // Body immer lesen (Keep-Alive)
	if !fromOwnPage(r) {
		writeJSON(w, map[string]string{"error": "Befehl abgelehnt: kommt nicht von der SA30-Remote-Oberfläche",
			"code": "forbidden_origin"}, 403)
		return
	}
	body := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, map[string]string{"error": err.Error(), "code": "bad_request", "detail": err.Error()}, 400)
			return
		}
	}
	s.amp.touch()
	switch r.URL.Path {
	case "/api/cmd", "/api/radio/play", "/api/radio/stop", "/api/music/play", "/api/music/control":
		s.amp.ensureConnected(6 * time.Second)
	}
	var err error
	switch r.URL.Path {
	case "/api/connect":
		ipStr, _ := body["ip"].(string)
		ip := net.ParseIP(strings.TrimSpace(ipStr))
		if ip == nil {
			err = badRequest(fmt.Sprintf("'%s' does not appear to be an IPv4 or IPv6 address", strings.TrimSpace(ipStr)))
		} else {
			s.amp.setHost(ip.String())
		}
	case "/api/cmd":
		action, _ := body["action"].(string)
		err = s.amp.command(action, body["value"])
	case "/api/radio/play":
		st, ok := body["station"].(map[string]any)
		if !ok {
			err = badRequest("'station'")
			break
		}
		var clean map[string]string
		if clean, err = cleanStation(st); err == nil {
			err = s.radio.play(clean)
		}
	case "/api/radio/stop":
		err = s.radio.stop()
	case "/api/music/setup/discover":
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		hints := append(clientNets(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-Ip")), s.amp.Host())
		if ip := strField(body, "ip"); ip != "" {
			hints = append(hints, ip)
		}
		res, e := s.setup.discover(ctx, hints)
		if e != nil {
			writeError(w, e)
			return
		}
		if behindNAT(s.amp.Host()) {
			w.Header().Set("X-SA30-NAT", "1") // Oberfläche zeigt dann den Hinweis zur Eingabe von Hand
		}
		writeJSON(w, res, 200)
		return
	case "/api/music/setup/check", "/api/music/setup", "/api/music/setup/remove":
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		res, e := s.setup.handle(ctx, r.URL.Path, body)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, res, 200)
		return
	case "/api/music/play", "/api/music/control":
		if r.URL.Path == "/api/music/control" {
			action, _ := body["action"].(string)
			err = s.player.Control(action, body["value"])
			break
		}
		kind, _ := body["kind"].(string)
		id, _ := body["id"].(string)
		startID, _ := body["start_id"].(string)
		mode, _ := body["mode"].(string)
		shuffle, _ := body["shuffle"].(bool)
		start := 0
		if v, ok := body["start"]; ok {
			start, _ = intValue(v)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		err = s.player.Play(ctx, kind, id, start, startID, shuffle, mode)
		cancel()
	default:
		writeJSON(w, map[string]string{"error": "not found"}, 404)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true}, 200)
}

// writeError: "error" ist der deutsche Text (Skripte), "code" und "detail" übersetzt die Oberfläche.
func writeError(w http.ResponseWriter, err error) {
	status, code, detail := 502, "error", err.Error()
	var br badRequest
	var ae ampError
	if errors.As(err, &br) {
		status, code = 400, "bad_request"
		if br == errBadURL {
			code, detail = "invalid_url", ""
		}
	} else if errors.As(err, &ae) {
		code, detail = ae.Code, ae.Detail
	}
	writeJSON(w, map[string]string{"error": err.Error(), "code": code, "detail": detail}, status)
}

func tr2(lang, de, en string) string {
	if lang == "en" {
		return en
	}
	return de
}

// musicGet: Bibliothek, Warteschlange und Cover des Musikservers.
func (s *Server) musicGet(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/music/setup" {
		writeJSON(w, s.setup.info(), 200)
		return
	}
	music := s.player.src()
	if music == nil {
		writeError(w, errMusicOff)
		return
	}
	q := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	path := r.URL.Path
	switch {
	case path == "/api/music/browse":
		view := q.Get("view")
		if !musicViews[view] {
			writeError(w, badRequest("view"))
			return
		}
		start, _ := strconv.Atoi(q.Get("start"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err := music.Browse(ctx, BrowseReq{View: view, ID: q.Get("id"), Q: truncRunes(strings.TrimSpace(q.Get("q")), 100),
			Sort: q.Get("sort"), Start: max(0, start), Limit: limit})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, page, 200)
	case path == "/api/music/queue":
		writeJSON(w, s.player.Queue(), 200)
	case strings.HasPrefix(path, "/api/music/cover/"):
		size, _ := strconv.Atoi(q.Get("s"))
		size = min(max(size, 64), 1200)
		resp, err := music.Cover(ctx, strings.TrimPrefix(path, "/api/music/cover/"), size)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		defer resp.Body.Close()
		ct := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "image/") {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, max-age=604800")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			w.Header().Set("Content-Length", cl)
		}
		w.WriteHeader(200)
		io.Copy(w, io.LimitReader(resp.Body, 20<<20))
	default:
		writeJSON(w, map[string]string{"error": "not found"}, 404)
	}
}
