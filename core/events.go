package core

// UPnP-Ereignisse (seit 2.13.0): Statt jede Sekunde nachzufragen, kann der Renderer des SA30 Änderungen selbst melden
// (GENA: SUBSCRIBE an die eventSubURL des AVTransport, danach NOTIFY mit „LastChange“ an unsere Rückmeldeadresse).
// Weiche: Kommt nach dem Abonnieren die erste Meldung an, ist SA30 Remote für den SA30 erreichbar. Dann reagiert der
// Player sofort auf Meldungen (Pause, Titelwechsel, auch an der Fernbedienung) und fragt nur noch alle 5 s nach.
// Sonst bleibt alles wie bisher (Abfrage jede Sekunde).
//
// Einschränkung aus GUPnP 1.4.1 (gupnp-service.c, Schutz vor CVE-2020-12695): Die Rückmeldeadresse muss eine
// IP-Adresse im Netz des SA30 sein, ein Name (Domain hinter Traefik) wird ignoriert. Kandidaten: die eigene
// Adresse der Verbindung zum SA30 (Host-Netz, Programm auf dem PC) und eine im Browser benutzte LAN-IP.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type upnpEvents struct {
	amp   *Amp
	radio *Radio
	cfg   *Config

	mu      sync.Mutex
	gen     int
	token   string
	sid     string
	evURL   string
	cbs     []string
	ok      bool // erste Meldung angekommen: Ereignisse nutzbar
	count   int
	last    time.Time
	lastVal string // letzter gemeldeter Zustand (Diagnose)
	since   time.Time
	info    string // Ergebnis des letzten Versuchs (Diagnose)
	lanHost string // im Browser benutzte LAN-Adresse (IP:Port)
	wake    chan struct{}
}

func newUPnPEvents(a *Amp, r *Radio, cfg *Config) *upnpEvents {
	return &upnpEvents{amp: a, radio: r, cfg: cfg, wake: make(chan struct{}, 1), info: "noch nicht versucht"}
}

// privateIPv4: Adresse im Heimnetz (RFC 1918).
func privateIPv4(s string) net.IP {
	ip := net.ParseIP(s).To4()
	if ip == nil || !ip.IsPrivate() {
		return nil
	}
	return ip
}

// noteHost merkt sich die Browser-Adresse, wenn sie eine LAN-IP ist (z. B. http://192.168.1.20:8030).
func (e *upnpEvents) noteHost(r *http.Request) {
	if e == nil || r.Header.Get("X-Forwarded-Host") != "" {
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "80"
	}
	if privateIPv4(host) == nil || r.TLS != nil {
		return
	}
	hp := net.JoinHostPort(host, port)
	e.mu.Lock()
	e.lanHost = hp
	e.mu.Unlock()
}

// callbacks: mögliche Rückmeldeadressen (ohne Token).
func (e *upnpEvents) callbacks() []string {
	var out []string
	add := func(hp string) {
		if hp != "" && !contains(out, hp) {
			out = append(out, hp)
		}
	}
	if !e.cfg.Local {
		if c := e.amp.getConn(); c != nil {
			// Loopback nur für den Simulator (Verstärker auf 127.0.0.1)
			if la, ok := c.LocalAddr().(*net.TCPAddr); ok && (privateIPv4(la.IP.String()) != nil || la.IP.IsLoopback() && net.ParseIP(e.amp.Host()).IsLoopback()) {
				add(net.JoinHostPort(la.IP.String(), strconv.Itoa(e.cfg.Port)))
			}
		}
	}
	e.mu.Lock()
	add(e.lanHost)
	e.mu.Unlock()
	return out
}

// usable: Ereignisse kommen an.
func (e *upnpEvents) usable() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ok
}

func (e *upnpEvents) wakeC() <-chan struct{} {
	if e == nil {
		return nil
	}
	return e.wake
}

// poke: Player gleich noch einmal nachfragen lassen (z. B. nach einem Titelwechsel den nächsten Titel vorab übergeben).
func (e *upnpEvents) poke() {
	if e == nil {
		return
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *upnpEvents) setInfo(s string) {
	e.mu.Lock()
	e.info = s
	e.mu.Unlock()
}

// start abonniert die Ereignisse (im Hintergrund). Läuft, bis stop aufgerufen wird.
func (e *upnpEvents) start() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.gen++
	gen := e.gen
	e.mu.Unlock()
	go e.run(gen)
}

func (e *upnpEvents) current(gen int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.gen == gen
}

func (e *upnpEvents) run(gen int) {
	evURL := e.radio.eventURL()
	if evURL == "" {
		e.setInfo("nicht genutzt: der SA30 meldet keine Ereignis-Adresse")
		return
	}
	hosts := e.callbacks()
	if len(hosts) == 0 {
		e.setInfo("nicht genutzt: keine LAN-Adresse von SA30 Remote bekannt (Bridge-Netz/Traefik: der SA30 akzeptiert nur eine IP im eigenen Netz)")
		return
	}
	token := newToken()
	cbs := make([]string, len(hosts))
	for i, h := range hosts {
		cbs[i] = "http://" + h + "/upnp/event/" + token
	}
	e.mu.Lock()
	if e.gen != gen {
		e.mu.Unlock()
		return
	}
	e.token, e.sid, e.evURL, e.cbs, e.ok, e.count, e.lastVal = token, "", evURL, cbs, false, 0, ""
	e.mu.Unlock()

	sid, timeout, err := gena("SUBSCRIBE", evURL, map[string]string{"CALLBACK": "<" + strings.Join(cbs, "><") + ">", "NT": "upnp:event", "TIMEOUT": "Second-300"})
	if err != nil {
		e.mu.Lock()
		if e.gen == gen {
			e.token = ""
			e.info = "nicht genutzt: Abonnieren abgelehnt (" + err.Error() + ")"
		}
		e.mu.Unlock()
		return
	}
	e.mu.Lock()
	if e.gen != gen {
		e.mu.Unlock()
		gena("UNSUBSCRIBE", evURL, map[string]string{"SID": sid})
		return
	}
	e.sid = sid
	e.mu.Unlock()

	// Weiche: Rygel schickt sofort eine erste Meldung mit dem ganzen Zustand. Kommt sie nicht, erreicht er uns nicht.
	for i := 0; i < 50 && !e.usable() && e.current(gen); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !e.current(gen) {
		return
	}
	if !e.usable() {
		e.mu.Lock()
		e.token, e.sid = "", ""
		e.info = "nicht genutzt: der SA30 erreicht SA30 Remote nicht (keine Meldung an " + strings.Join(hosts, ", ") + ") → Abfrage jede Sekunde"
		e.mu.Unlock()
		gena("UNSUBSCRIBE", evURL, map[string]string{"SID": sid})
		return
	}
	e.mu.Lock()
	e.since = time.Now()
	e.info = "aktiv (Rückmeldung an " + strings.Join(hosts, ", ") + ")"
	e.mu.Unlock()
	e.amp.addEvent("Musik: UPnP-Ereignisse aktiv, Abfrage nur noch alle 5 s")

	// Abo verlängern, solange der Player läuft
	for {
		wait := time.Duration(timeout/2) * time.Second
		if wait < 30*time.Second {
			wait = 30 * time.Second
		}
		for t := time.Duration(0); t < wait; t += time.Second {
			if !e.current(gen) {
				return
			}
			time.Sleep(time.Second)
		}
		e.mu.Lock()
		cur := e.sid
		e.mu.Unlock()
		_, to, err := gena("SUBSCRIBE", evURL, map[string]string{"SID": cur, "TIMEOUT": "Second-300"})
		if !e.current(gen) {
			return
		}
		if err != nil {
			e.mu.Lock()
			e.ok, e.token, e.sid = false, "", ""
			e.info = "abgebrochen: Verlängern abgelehnt (" + err.Error() + ") → Abfrage jede Sekunde"
			e.mu.Unlock()
			e.amp.addEvent("Musik: UPnP-Ereignisse beendet (" + err.Error() + "), Abfrage jede Sekunde")
			return
		}
		timeout = to
	}
}

// stop beendet das Abo (Player gibt die Steuerung ab).
func (e *upnpEvents) stop() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.gen++
	sid, evURL, wasOK := e.sid, e.evURL, e.ok
	e.token, e.sid, e.ok = "", "", false
	if wasOK {
		e.info = fmt.Sprintf("zuletzt aktiv (%d Meldungen)", e.count)
	}
	e.mu.Unlock()
	if sid != "" {
		go gena("UNSUBSCRIBE", evURL, map[string]string{"SID": sid})
	}
}

// gena schickt SUBSCRIBE/UNSUBSCRIBE. Ergebnis: SID und Laufzeit in Sekunden.
func gena(method, u string, headers map[string]string) (string, int, error) {
	req, err := http.NewRequest(method, u, nil)
	if err != nil {
		return "", 0, err
	}
	for k, v := range headers {
		req.Header[k] = []string{v} // GENA-Kopfzeilen wörtlich (CALLBACK, NT, SID, TIMEOUT)
	}
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return "", 0, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		msg := "HTTP " + strconv.Itoa(resp.StatusCode)
		if resp.StatusCode == 412 {
			msg += ", Rückmeldeadresse nicht im Netz des SA30"
		}
		return "", 0, fmt.Errorf("%s", msg)
	}
	timeout := 300
	if t := resp.Header.Get("TIMEOUT"); strings.HasPrefix(strings.ToLower(t), "second-") {
		if n, err := strconv.Atoi(t[7:]); err == nil && n > 0 {
			timeout = n
		}
	}
	return resp.Header.Get("SID"), timeout, nil
}

var transportStateRe = regexp.MustCompile(`<TransportState\s+val="([^"]*)"`)

// handle nimmt NOTIFY des SA30 an (/upnp/event/<token>, ohne Passwortschutz: der SA30 kann sich nicht anmelden).
func (e *upnpEvents) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	token := strings.TrimPrefix(r.URL.Path, "/upnp/event/")
	if e == nil {
		w.WriteHeader(412)
		return
	}
	e.mu.Lock()
	valid := e.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(e.token)) == 1 &&
		(e.sid == "" || r.Header.Get("SID") == e.sid)
	if !valid {
		e.mu.Unlock()
		w.WriteHeader(412) // unbekanntes Abo: der SA30 beendet es
		return
	}
	e.ok = true
	e.count++
	e.last = time.Now()
	if m := transportStateRe.FindSubmatch([]byte(html.UnescapeString(string(body)))); m != nil {
		e.lastVal = string(m[1])
	}
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
	w.WriteHeader(200)
}

func (e *upnpEvents) diag() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := "UPnP-Ereignisse: " + e.info
	if e.count > 0 {
		s += fmt.Sprintf(", %d Meldungen", e.count)
		if !e.last.IsZero() {
			s += ", letzte " + e.last.Format("15:04:05")
			if e.lastVal != "" {
				s += " (" + e.lastVal + ")"
			}
		}
	}
	return s
}

// newToken: zufälliges Token (16 Bytes, hex).
func newToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
