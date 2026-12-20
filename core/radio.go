package core

// Webradio über UPnP/DLNA: Der Streaming-Teil des SA30 ist ein UPnP-MediaRenderer.
// Ablauf: SSDP-Suche -> AVTransport-controlURL -> Stop, SetAVTransportURI, Play.

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	avt = "urn:schemas-upnp-org:service:AVTransport:1"
	ua  = "SA30Remote/2"
)

var mimeByCodec = map[string]string{"MP3": "audio/mpeg", "AAC": "audio/aac", "AAC+": "audio/aac", "OGG": "application/ogg",
	"FLAC": "audio/flac", "OPUS": "audio/ogg"}

var playlistTypes = map[string]bool{"audio/x-mpegurl": true, "audio/mpegurl": true, "application/x-mpegurl": true,
	"audio/x-scpls": true, "application/pls+xml": true, "application/xspf+xml": true}

var rbServers = []string{"de1", "de2", "fi1", "nl1", "at1"}

func httpGet(u string, timeout time.Duration, maxBytes int64) ([]byte, string, string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", "", fmt.Errorf("HTTP Error %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	return body, resp.Header.Get("Content-Type"), resp.Request.URL.String(), err
}

// resolveStream löst .m3u/.pls-Playlists auf und ermittelt den Content-Type des Streams.
func resolveStream(u string) (string, string, error) {
	client := &http.Client{Timeout: 8 * time.Second}
	for i := 0; i < 4; i++ {
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			return "", "", err
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Icy-MetaData", "0")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		ctype := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		final := resp.Request.URL.String()
		path := strings.ToLower(resp.Request.URL.Path)
		if resp.StatusCode >= 400 {
			resp.Body.Close()
			return "", "", fmt.Errorf("HTTP Error %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		}
		if !playlistTypes[ctype] && !strings.HasSuffix(path, ".m3u") && !strings.HasSuffix(path, ".pls") {
			resp.Body.Close() // Live-Stream nicht lesen
			return final, ctype, nil
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 65536))
		resp.Body.Close()
		next := ""
		for _, line := range strings.Split(strings.ToValidUTF8(string(body), "�"), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToLower(line), "file") && strings.Contains(line, "=") {
				line = strings.TrimSpace(strings.SplitN(line, "=", 2)[1])
			}
			if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
				next = line
				break
			}
		}
		if next == "" {
			return "", "", ampError{Code: "playlist_empty", Msg: "Die Playlist des Senders enthält keinen Stream"}
		}
		u = next
	}
	return u, "", nil
}

func ssdpLocations(host string, timeout time.Duration) []string {
	const tpl = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n"
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil
	}
	defer pc.Close()
	for _, st := range []string{avt, "urn:schemas-upnp-org:device:MediaRenderer:1", "ssdp:all"} {
		for _, dest := range []string{net.JoinHostPort(host, "1900"), "239.255.255.250:1900"} {
			if addr, err := net.ResolveUDPAddr("udp4", dest); err == nil {
				pc.WriteTo([]byte(fmt.Sprintf(tpl, st)), addr)
			}
		}
	}
	var locs []string
	end := time.Now().Add(timeout)
	buf := make([]byte, 65535)
	for time.Now().Before(end) {
		pc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			break
		}
		for _, line := range strings.Split(string(buf[:n]), "\r\n") {
			if strings.HasPrefix(strings.ToLower(line), "location:") {
				loc := strings.TrimSpace(line[len("location:"):])
				if pu, err := url.Parse(loc); err == nil && pu.Hostname() == host && !contains(locs, loc) {
					locs = append(locs, loc)
				}
			}
		}
	}
	return locs
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type xnode struct {
	XMLName xml.Name
	Content string  `xml:",chardata"`
	Nodes   []xnode `xml:",any"`
}

func (n *xnode) walk(f func(*xnode)) {
	f(n)
	for i := range n.Nodes {
		n.Nodes[i].walk(f)
	}
}

// findAVTransport: controlURL und eventSubURL (UPnP-Ereignisse) des AVTransport-Dienstes.
func findAVTransport(loc string) (string, string, error) {
	body, _, final, err := httpGet(loc, 4*time.Second, 200000)
	if err != nil {
		return "", "", err
	}
	var root xnode
	if err := xml.Unmarshal(body, &root); err != nil {
		return "", "", err
	}
	base := final
	root.walk(func(n *xnode) {
		if n.XMLName.Local == "URLBase" && strings.TrimSpace(n.Content) != "" && base == final {
			base = strings.TrimSpace(n.Content)
		}
	})
	result, event := "", ""
	root.walk(func(n *xnode) {
		if result != "" || n.XMLName.Local != "service" {
			return
		}
		f := map[string]string{}
		for _, c := range n.Nodes {
			f[c.XMLName.Local] = strings.TrimSpace(c.Content)
		}
		if strings.Contains(f["serviceType"], "AVTransport") {
			b, err1 := url.Parse(base)
			r, err2 := url.Parse(f["controlURL"])
			if err1 == nil && err2 == nil {
				result = b.ResolveReference(r).String()
				if e, err := url.Parse(f["eventSubURL"]); err == nil && f["eventSubURL"] != "" {
					event = b.ResolveReference(e).String()
				}
			}
		}
	})
	return result, event, nil
}

var (
	errorCodeRe = regexp.MustCompile(`<errorCode>(\d+)</errorCode>`)
	countryRe   = regexp.MustCompile(`^[A-Z]{2}$`)
)

func soap(ctrl, action, args string) (string, error) {
	return soapT(ctrl, action, args, 8*time.Second)
}

// soapT: wie soap, mit eigener Zeitgrenze (Playlist-Test: der SA30 lädt eine große Playlist, bevor er antwortet).
func soapT(ctrl, action, args string, timeout time.Duration) (string, error) {
	body := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>` +
		fmt.Sprintf(`<u:%s xmlns:u="%s"><InstanceID>0</InstanceID>%s</u:%s></s:Body></s:Envelope>`, action, avt, args, action)
	req, err := http.NewRequest("POST", ctrl, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", fmt.Sprintf(`"%s#%s"`, avt, action))
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		code := fmt.Sprint(resp.StatusCode)
		if m := errorCodeRe.FindSubmatch(data); m != nil {
			code = string(m[1])
		}
		return "", ampError{Code: "upnp_rejected", Msg: fmt.Sprintf("Der SA30 hat '%s' abgelehnt (Fehler %s)", action, code),
			Detail: action + " " + code}
	}
	return string(data), nil
}

var xesc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace

func didl(title, u, mime, art string) string {
	artXML := ""
	if art != "" {
		artXML = "<upnp:albumArtURI>" + xesc(art) + "</upnp:albumArtURI>"
	}
	return `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="radio" parentID="0" restricted="1">` +
		"<dc:title>" + xesc(title) + "</dc:title><upnp:class>object.item.audioItem.audioBroadcast</upnp:class>" + artXML +
		`<res protocolInfo="http-get:*:` + mime + `:*">` + xesc(u) + "</res></item></DIDL-Lite>"
}

type Station struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Favicon string `json:"favicon"`
	Codec   string `json:"codec"`
	Bitrate int    `json:"bitrate"`
	Country string `json:"country"`
}

// radioSearch sucht per Name, ohne Suchbegriff die beliebtesten Sender im Land des Browsers (ISO-Code, Standard DE).
func radioSearch(q, country string) ([]Station, error) {
	params := url.Values{"limit": {"40"}, "hidebroken": {"true"}, "order": {"clickcount"}, "reverse": {"true"}}
	if q != "" {
		params.Set("name", q)
	} else {
		country = strings.ToUpper(country)
		if !countryRe.MatchString(country) {
			country = "DE"
		}
		params.Set("countrycode", country)
	}
	var last error
	for _, srv := range rbServers {
		body, _, _, err := httpGet("https://"+srv+".api.radio-browser.info/json/stations/search?"+params.Encode(),
			6*time.Second, 5_000_000)
		if err != nil {
			last = err
			continue
		}
		var raw []map[string]any
		if err := json.Unmarshal(body, &raw); err != nil {
			last = err
			continue
		}
		out := []Station{}
		for _, st := range raw {
			u := str(st["url_resolved"])
			if u == "" {
				u = str(st["url"])
			}
			if u == "" {
				continue
			}
			br, _ := st["bitrate"].(float64)
			out = append(out, Station{Name: strings.TrimSpace(str(st["name"])), URL: u, Favicon: str(st["favicon"]),
				Codec: str(st["codec"]), Bitrate: int(br), Country: str(st["countrycode"])})
		}
		return out, nil
	}
	return nil, ampError{Code: "directory_unreachable", Msg: fmt.Sprintf("Senderverzeichnis nicht erreichbar (%v)", last), Detail: fmt.Sprint(last)}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

const errBadURL = badRequest("Ungültige Stream-Adresse")

func cleanStation(st map[string]any) (map[string]string, error) {
	u := strings.TrimSpace(fmt.Sprint(orEmpty(st["url"])))
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, errBadURL
	}
	name := strings.TrimSpace(str(st["name"]))
	if name == "" {
		name = "Radio"
	}
	return map[string]string{"name": truncRunes(name, 80), "url": u,
		"favicon": truncRunes(str(st["favicon"]), 500), "codec": truncRunes(str(st["codec"]), 20)}, nil
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

type Radio struct {
	amp *Amp

	mu       sync.Mutex // Felder unten
	ctrl     string
	ctrlHost string
	evt      string // eventSubURL des AVTransport (UPnP-Ereignisse)
	info     string
	lastURL  string // zuletzt an den Verstärker übergeben
	lastMime string

	playLock sync.Mutex
	player   *Player // eigene Musik (nil = kein Musikserver)
}

// forget: controlURL neu suchen (nach Fehlern).
func (r *Radio) forget() {
	r.mu.Lock()
	r.ctrl = ""
	r.mu.Unlock()
}

// noteStream merkt sich die zuletzt übergebene Adresse für die Diagnose.
func (r *Radio) noteStream(u, mime string) {
	r.mu.Lock()
	r.lastURL, r.lastMime = u, mime
	r.mu.Unlock()
}

func newRadio(a *Amp) *Radio {
	return &Radio{amp: a, info: "noch nicht gesucht"}
}

// eventURL: eventSubURL des AVTransport (nach controlURL bekannt), leer = unbekannt.
func (r *Radio) eventURL() string {
	if _, err := r.controlURL(); err != nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.evt
}

func (r *Radio) controlURL() (string, error) {
	host := r.amp.Host()
	r.mu.Lock()
	if r.ctrl != "" && r.ctrlHost == host {
		c := r.ctrl
		r.mu.Unlock()
		return c, nil
	}
	r.mu.Unlock()
	locs := ssdpLocations(host, 2500*time.Millisecond)
	info := "SSDP: keine Antwort vom Gerät"
	if len(locs) > 0 {
		info = "SSDP: " + strings.Join(locs, ", ")
	}
	defer func() {
		r.mu.Lock()
		r.info = info
		r.mu.Unlock()
	}()
	for _, loc := range locs {
		c, ev, err := findAVTransport(loc)
		if err != nil { // kaputte Beschreibung -> nächste probieren
			info += fmt.Sprintf(" | %s: %v", loc, err)
			continue
		}
		if c != "" {
			r.mu.Lock()
			r.ctrl, r.ctrlHost, r.evt = c, host, ev
			r.mu.Unlock()
			info += " | AVTransport: " + c
			return c, nil
		}
	}
	return "", ampError{Code: "upnp_unavailable", Msg: "Der Streaming-Teil des SA30 meldet sich nicht (UPnP). Ist Netzwerk-Standby aktiv?"}
}

// prepareNet: vor dem Abspielen über UPnP bei Bedarf einschalten und auf NET/USB umschalten.
func prepareNet(a *Amp) error {
	if !a.state.Bool("connected") {
		return ampError{Code: "not_connected", Msg: "Nicht mit dem Verstärker verbunden"}
	}
	if !a.state.Bool("power") {
		a.command("power", "on")
		for i := 0; i < 40 && !a.state.Bool("power"); i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if in, _ := a.state.Int("input"); in != 0x0B {
		a.command("input", float64(0x0B))
		time.Sleep(1500 * time.Millisecond)
	}
	return nil
}

func (r *Radio) play(st map[string]string) error {
	a := r.amp
	if err := prepareNet(a); err != nil {
		return err
	}
	if r.player != nil {
		r.player.takenOver() // eigene Musik endet, der Sender übernimmt
	}
	u, ctype, err := resolveStream(st["url"])
	if err != nil {
		var ae ampError
		if errors.As(err, &ae) {
			return err
		}
		return ampError{Code: "station_unreachable", Msg: fmt.Sprintf("Sender nicht erreichbar (%v)", err), Detail: err.Error()}
	}
	mime := ctype
	if !strings.HasPrefix(ctype, "audio/") && ctype != "application/ogg" {
		mime = mimeByCodec[strings.ToUpper(st["codec"])]
		if mime == "" {
			mime = "audio/mpeg"
		}
	}
	r.playLock.Lock()
	defer r.playLock.Unlock()
	// Der SA30 holt den Stream selbst, auch https (am echten Gerät bestätigt). Der Server streamt nie.
	playURL := u
	r.mu.Lock()
	r.lastURL, r.lastMime = playURL, mime
	r.mu.Unlock()
	name := st["name"]
	if name == "" {
		name = "Radio"
	}
	meta := didl(name, playURL, mime, st["favicon"])
	var last error
	done := false
	for i := 0; i < 6 && !done; i++ { // nach dem Einschalten braucht das Netzwerkmodul etwas
		ctrl, err := r.controlURL()
		if err == nil {
			soap(ctrl, "Stop", "")
			_, err = soap(ctrl, "SetAVTransportURI",
				"<CurrentURI>"+xesc(playURL)+"</CurrentURI><CurrentURIMetaData>"+xesc(meta)+"</CurrentURIMetaData>")
			if err == nil {
				_, err = soap(ctrl, "Play", "<Speed>1</Speed>")
			}
		}
		if err == nil {
			done = true
			break
		}
		last = err
		if ae, ok := err.(ampError); !ok || ae.Code != "upnp_rejected" {
			r.mu.Lock()
			r.ctrl = ""
			r.mu.Unlock()
		}
		time.Sleep(2 * time.Second)
	}
	if !done {
		if ae, ok := last.(ampError); ok {
			return ae
		}
		return ampError{Code: "upnp_failed", Msg: last.Error(), Detail: last.Error()}
	}
	a.state.Set("radio", map[string]any{"name": name, "favicon": st["favicon"], "url": st["url"]})
	return nil
}

func (r *Radio) stop() error {
	ctrl, err := r.controlURL()
	if err != nil {
		return err
	}
	_, err = soap(ctrl, "Stop", "")
	return err
}

// diagInfo für die Diagnose (lang "en" oder deutsch).
func (r *Radio) diagInfo(lang string) (info, lastPlay string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, lastPlay = r.info, "–"
	if r.lastURL != "" {
		lastPlay = fmt.Sprintf("%s (%s)", r.lastURL, r.lastMime)
	}
	if lang == "en" {
		info = strings.NewReplacer("noch nicht gesucht", "not searched yet", "keine Antwort vom Gerät", "no answer from the device").Replace(info)
	}
	return info, lastPlay
}

var (
	refRe = regexp.MustCompile(`(?:src|href)="([^"]+)"`)
	apiRe = regexp.MustCompile(`["'](/[a-zA-Z0-9_\-/]*api[a-zA-Z0-9_\-/]*)`)
)

func uniqueSorted(matches [][]string, limit int) []string {
	set := map[string]bool{}
	for _, m := range matches {
		set[m[1]] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func webProbe(host string) string {
	body, ctype, final, err := httpGet("http://"+host+"/", 3*time.Second, 20000)
	if err != nil {
		return fmt.Sprintf("nicht erreichbar (%v)", err)
	}
	txt := string(body)
	refs := uniqueSorted(refRe.FindAllStringSubmatch(txt, -1), 30)
	apis := uniqueSorted(apiRe.FindAllStringSubmatch(txt, -1), 20)
	apiText := strings.Join(apis, ", ")
	if apiText == "" {
		apiText = "–"
	}
	return fmt.Sprintf("%s (%s, %d Bytes)\n  Verweise: %s\n  API-Pfade: %s", final, ctype, len(body), strings.Join(refs, ", "), apiText)
}
