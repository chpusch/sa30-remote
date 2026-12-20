package core

// UPnP/DLNA-Medienserver als Musikquelle: MinimServer, Asset UPnP, Synology/QNAP-Medienserver, Twonky,
// Universal Media Server, Serviio, Jellyfin/Plex-DLNA … Ohne Anmeldung, alles im Heimnetz.
//
// Suche: SSDP M-SEARCH nach MediaServer per Multicast und per Unicast an jede Adresse im /24 des Verstärkers und
// des Browsers (im Docker-Bridge-Netz erreicht Multicast das Heimnetz nicht, Unicast schon). Oder Adresse von Hand
// (IP oder Adresse der Gerätebeschreibung).
//
// Bibliothek: ContentDirectory Browse/Search. UPnP kennt nur Ordner; die Reiter der Bibliothek werden auf
// gleichnamige Ordner der obersten Ebene abgebildet („Album“, „Artist“, „Playlists“ …, auch eine Ebene tiefer unter
// „Music“/„Musik“). Objekt-IDs sind beliebige Zeichenketten und werden base64url-kodiert.

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cdDefault = "urn:schemas-upnp-org:service:ContentDirectory:1"

type DLNA struct {
	desc      string // Adresse der Gerätebeschreibung
	host      string // Host des Servers (Cover nur von dort)
	streamOvr *url.URL
	product   string
	caps      musicCaps
	client    *http.Client

	mu       sync.Mutex
	ctrl     string
	svc      string
	name     string
	model    string
	lastErr  string
	tabs     map[string]string // albums/artists/playlists → Objekt-ID
	tabsOK   bool
	searchOK bool
}

func newDLNA(c MusicConfig, caps musicCaps) *DLNA {
	d := &DLNA{desc: c.URL, product: c.Product, name: c.Server, caps: caps, client: &http.Client{Timeout: 15 * time.Second}}
	if u, err := url.Parse(c.URL); err == nil {
		d.host = u.Hostname()
	}
	if c.StreamURL != "" {
		if u, err := url.Parse(c.StreamURL); err == nil && u.Host != "" {
			d.streamOvr = u
		}
	}
	if d.product == "" {
		d.product = "UPnP/DLNA"
	}
	return d
}

func (d *DLNA) Kind() string           { return "dlna" }
func (d *DLNA) Name() string           { return d.product }
func (d *DLNA) Redact(s string) string { return s }

// Features: Reiter je nach gefundenen Ordnern. Lädt die Zuordnung bei Bedarf (kurz, damit der Start nicht hängt).
func (d *DLNA) Features() MusicFeatures {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	d.loadTabs(ctx)
	return d.features()
}

func (d *DLNA) features() MusicFeatures {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := MusicFeatures{Tabs: []string{"home"}, Search: d.searchOK}
	for _, k := range []string{"albums", "artists", "playlists"} {
		if d.tabs[k] != "" {
			f.Tabs = append(f.Tabs, k)
		}
	}
	return f
}

func (d *DLNA) setErr(m string) {
	d.mu.Lock()
	d.lastErr = time.Now().Format("15:04:05") + " " + m
	d.mu.Unlock()
}

// ---- Gerätebeschreibung und Suche ----

type dlnaDesc struct {
	friendly, model, manufacturer, version string
	ctrl, svc                              string
}

func fetchDesc(ctx context.Context, loc string) (dlnaDesc, error) {
	var res dlnaDesc
	req, err := http.NewRequestWithContext(ctx, "GET", loc, nil)
	if err != nil {
		return res, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var root xnode
	if err := xml.Unmarshal(body, &root); err != nil {
		return res, err
	}
	base := resp.Request.URL.String()
	root.walk(func(n *xnode) {
		if n.XMLName.Local == "URLBase" && strings.TrimSpace(n.Content) != "" {
			base = strings.TrimSpace(n.Content)
		}
	})
	root.walk(func(n *xnode) {
		switch n.XMLName.Local {
		case "device":
			f := map[string]string{}
			for _, c := range n.Nodes {
				f[c.XMLName.Local] = strings.TrimSpace(c.Content)
			}
			if res.friendly == "" {
				res.friendly, res.model, res.manufacturer, res.version = f["friendlyName"], f["modelName"], f["manufacturer"], f["modelNumber"]
			}
		case "service":
			if res.ctrl != "" {
				return
			}
			f := map[string]string{}
			for _, c := range n.Nodes {
				f[c.XMLName.Local] = strings.TrimSpace(c.Content)
			}
			if strings.Contains(f["serviceType"], "ContentDirectory") {
				b, err1 := url.Parse(base)
				r, err2 := url.Parse(f["controlURL"])
				if err1 == nil && err2 == nil {
					res.ctrl, res.svc = b.ResolveReference(r).String(), f["serviceType"]
				}
			}
		}
	})
	if res.ctrl == "" {
		return res, ampError{Code: "music_not_dlna", Msg: "Das Gerät ist kein UPnP-Medienserver (kein ContentDirectory)", Detail: loc}
	}
	return res, nil
}

// productOf: kurzer Anzeigename (MinimServer, Asset UPnP, Twonky …).
func productOf(desc dlnaDesc) string {
	for _, k := range []string{"MinimServer", "Asset", "Twonky", "Serviio", "Universal Media Server", "Synology", "QNAP", "Jellyfin",
		"Plex", "Emby", "Kodi", "MinimWatch", "foobar", "JRiver", "BubbleUPnP", "Gerbera", "MiniDLNA", "ReadyMedia"} {
		if strings.Contains(strings.ToLower(desc.model+" "+desc.manufacturer+" "+desc.friendly), strings.ToLower(k)) {
			return k
		}
	}
	if desc.model != "" {
		return truncRunes(desc.model, 30)
	}
	return "UPnP/DLNA"
}

func infoOf(loc string, desc dlnaDesc) ServerInfo {
	return ServerInfo{Kind: "dlna", KindName: productOf(desc), Name: desc.friendly, Version: desc.version, URL: loc,
		Auth: []string{"none"}, Model: strings.TrimSpace(desc.manufacturer + " " + desc.model)}
}

// ssdpMediaServers: M-SEARCH an Multicast und per Unicast an die Ziele; liefert die LOCATION-Adressen.
func ssdpMediaServers(targets []string, timeout time.Duration) []string {
	const tpl = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n"
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil
	}
	defer pc.Close()
	msgs := [][]byte{[]byte(fmt.Sprintf(tpl, "urn:schemas-upnp-org:device:MediaServer:1")),
		[]byte(fmt.Sprintf(tpl, "urn:schemas-upnp-org:service:ContentDirectory:1"))}
	send := func(dest string) {
		if addr, err := net.ResolveUDPAddr("udp4", dest); err == nil {
			for _, m := range msgs {
				pc.WriteTo(m, addr)
			}
		}
	}
	send("239.255.255.250:1900")
	for _, t := range targets {
		send(net.JoinHostPort(t, "1900"))
	}
	var locs []string
	seen := map[string]bool{}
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
				if !seen[loc] && (strings.HasPrefix(loc, "http://") || strings.HasPrefix(loc, "https://")) {
					seen[loc] = true
					locs = append(locs, loc)
				}
			}
		}
	}
	return locs
}

// behindNAT: Steht zwischen diesem Programm und dem Verstärker eine Adressübersetzung (Docker-Bridge-Netz)?
// Dann liegt die eigene Adresse zum Verstärker nicht in dessen /24. Viele Medienserver antworten auf die Suche von
// einem anderen Port als 1900, solche Antworten verwirft das NAT (2.17.4).
func behindNAT(ampHost string) bool {
	if ampHost == "" || net.ParseIP(ampHost) == nil || net.ParseIP(ampHost).IsLoopback() {
		return false
	}
	ip, err := localIPFor(ampHost)
	n := cidr24(ampHost)
	return err == nil && n != nil && !n.Contains(net.ParseIP(ip))
}

// dlnaTargets: Unicast-Ziele aus den Hinweisen (Verstärker, Browser): jede Adresse im privaten /24, dazu die
// Hinweise selbst (auch Loopback, für Tests).
func dlnaTargets(hints []string) []string {
	var out []string
	seenNet := map[string]bool{}
	for _, h := range hints {
		ip := net.ParseIP(strings.TrimSpace(h))
		if ip == nil || ip.To4() == nil {
			continue
		}
		out = append(out, ip.String())
		if !ip.IsPrivate() {
			continue
		}
		n := cidr24(ip.String())
		if n == nil || seenNet[n.String()] || len(seenNet) >= 4 {
			continue
		}
		seenNet[n.String()] = true
		out = append(out, hostsOf(n)...)
	}
	return out
}

func dlnaDiscover(ctx context.Context, hints []string) []ServerInfo {
	targets := dlnaTargets(hints)
	locs := ssdpMediaServers(targets, 3*time.Second)
	if len(locs) == 0 {
		// Keine SSDP-Antwort: im Docker-Bridge-Netz (NAT) kommen Antworten von einem anderen Quellport als 1900
		// nicht durch. Dann die bekannten Adressen der Gerätebeschreibung per HTTP abklopfen (TCP geht durch NAT).
		locs = dlnaHTTPScan(ctx, targets)
	}
	res := make([]*ServerInfo, len(locs))
	var wg sync.WaitGroup
	for i, loc := range locs {
		wg.Add(1)
		go func(i int, loc string) {
			defer wg.Done()
			if desc, err := fetchDesc(ctx, loc); err == nil {
				in := infoOf(loc, desc)
				res[i] = &in
			}
		}(i, loc)
	}
	wg.Wait()
	out := []ServerInfo{}
	seen := map[string]bool{}
	for _, r := range res {
		if r != nil && !seen[r.Name+r.URL] {
			seen[r.Name+r.URL] = true
			out = append(out, *r)
		}
	}
	return out
}

// dlnaProbe: Adresse der Gerätebeschreibung (http://…/description.xml) oder IP/Hostname (dann SSDP per Unicast).
func dlnaProbe(ctx context.Context, raw string) (ServerInfo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 500 {
		return ServerInfo{}, ampError{Code: "music_bad_url", Msg: "Ungültige Adresse"}
	}
	if !strings.Contains(raw, "://") && strings.Contains(raw, "/") {
		raw = "http://" + raw // 192.168.1.5:9365/MediaServer/DeviceDescription.xml
	}
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Path != "" && u.Path != "/" {
		desc, err := fetchDesc(ctx, raw)
		if err != nil {
			var ae ampError
			if errors.As(err, &ae) {
				return ServerInfo{}, err
			}
			return ServerInfo{}, classifyNetErr("Medienserver", raw, err)
		}
		return infoOf(raw, desc), nil
	}
	host, port := raw, 0
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		host = u.Hostname()
		port, _ = strconv.Atoi(u.Port())
	} else if h, p, err := net.SplitHostPort(raw); err == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return ServerInfo{}, classifyNetErr("Medienserver", "http://"+host, &url.Error{Op: "lookup", URL: host, Err: err})
	}
	for _, loc := range ssdpMediaServers(ips, 2500*time.Millisecond) {
		if lu, err := url.Parse(loc); err == nil && contains(ips, lu.Hostname()) {
			if desc, err := fetchDesc(ctx, loc); err == nil {
				return infoOf(loc, desc), nil
			}
		}
	}
	// SSDP ohne Antwort (z. B. Docker-Bridge-Netz): bekannte Beschreibungsadressen per HTTP probieren.
	// Antwortet ein Port nicht per HTTP (anderer Dienst), werden seine übrigen Pfade übersprungen.
	for _, ip := range ips {
		dead := map[string]bool{}
		for _, loc := range dlnaHTTPProbe(ctx, ip, port) {
			lu, err := url.Parse(loc)
			if err != nil || dead[lu.Host] {
				continue
			}
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			desc, err := fetchDesc(c, loc)
			cancel()
			if err == nil {
				return infoOf(loc, desc), nil
			}
			var ue *url.Error
			if errors.As(err, &ue) {
				dead[lu.Host] = true
			}
		}
	}
	return ServerInfo{}, ampError{Code: "music_not_dlna", Msg: fmt.Sprintf("Unter %s meldet sich kein UPnP-Medienserver", host), Detail: host}
}

// dlnaKnownDescs: feste Adressen der Gerätebeschreibung verbreiteter Medienserver. Server mit UUID im Pfad
// (MinimServer, Serviio) lassen sich so nicht finden, dort hilft nur die Beschreibungsadresse von Hand.
var dlnaKnownDescs = []struct {
	port int
	path string
}{
	{8200, "/rootDesc.xml"},            // MiniDLNA/ReadyMedia
	{49152, "/description.xml"},        // Gerbera/MediaTomb
	{32469, "/DeviceDescription.xml"},  // Plex
	{5001, "/description/fetch"},       // Universal Media Server
	{9000, "/dev0/desc.xml"},           // Twonky
	{50001, "/desc/device.xml"},        // Synology Media Server
	{26125, "/DeviceDescription.xml"},  // Asset UPnP
	{49000, "/MediaServerDevDesc.xml"}, // FRITZ!Box Mediaserver
}

// dlnaCommonPaths: weitere übliche Pfade, probiert bei von Hand eingegebener Adresse (IP oder IP:Port).
var dlnaCommonPaths = []string{"/description.xml", "/DeviceDescription.xml", "/MediaServer/DeviceDescription.xml",
	"/desc.xml", "/device.xml", "/rootDesc.xml", "/MediaServerDevDesc.xml"}

// jellyfinPort: Jellyfin/Emby mit DLNA-Erweiterung, Beschreibung unter /dlna/<Server-ID>/description.xml.
const jellyfinPort = 8096

// dlnaOpen: ist der TCP-Port erreichbar? (schnell, bevor HTTP mit längerem Timeout gefragt wird)
func dlnaOpen(ctx context.Context, ip string, port int, timeout time.Duration) bool {
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// dlnaCandidates: mögliche Beschreibungsadressen für einen offenen Port. Zuerst der Pfad des Servers, der
// üblicherweise auf diesem Port läuft; mit any (Adresse von Hand eingegeben) danach alle bekannten Pfade.
func dlnaCandidates(ctx context.Context, ip string, port int, any bool) []string {
	base := "http://" + net.JoinHostPort(ip, strconv.Itoa(port))
	var out []string
	add := func(p string) {
		if !contains(out, base+p) {
			out = append(out, base+p)
		}
	}
	for _, k := range dlnaKnownDescs {
		if k.port == port {
			add(k.path)
		}
	}
	if any {
		for _, k := range dlnaKnownDescs {
			add(k.path)
		}
		for _, p := range dlnaCommonPaths {
			add(p)
		}
	}
	if any || port == jellyfinPort {
		if id := jellyfinServerID(ctx, base); id != "" {
			out = append(out, base+"/dlna/"+id+"/description.xml")
		}
	}
	return out
}

var jellyfinIDRe = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)

func jellyfinServerID(ctx context.Context, base string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/System/Info/Public", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", ua)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var v struct{ Id string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v) != nil {
		return ""
	}
	if !jellyfinIDRe.MatchString(v.Id) {
		return ""
	}
	return v.Id
}

// dlnaHTTPProbe: Beschreibungsadressen auf einem von Hand eingegebenen Rechner. port > 0: nur dieser Port;
// sonst alle bekannten Ports. Auf jedem offenen Port werden alle bekannten Pfade probiert.
func dlnaHTTPProbe(ctx context.Context, ip string, port int) []string {
	if port > 0 {
		if !dlnaOpen(ctx, ip, port, 2*time.Second) {
			return nil
		}
		return dlnaCandidates(ctx, ip, port, true)
	}
	ports := []int{jellyfinPort}
	for _, k := range dlnaKnownDescs {
		ports = append(ports, k.port)
	}
	res := make([][]string, len(ports))
	var wg sync.WaitGroup
	for i, p := range ports {
		wg.Add(1)
		go func(i, p int) {
			defer wg.Done()
			if dlnaOpen(ctx, ip, p, 1500*time.Millisecond) {
				res[i] = dlnaCandidates(ctx, ip, p, true)
			}
		}(i, p)
	}
	wg.Wait()
	var out []string
	for _, r := range res {
		out = append(out, r...)
	}
	return out
}

// dlnaHTTPScan: alle Ziele (bis vier /24) auf den bekannten Ports abklopfen; liefert Adressen, deren Beschreibung
// einen ContentDirectory-Dienst hat (geprüft später in dlnaDiscover über fetchDesc).
func dlnaHTTPScan(ctx context.Context, targets []string) []string {
	ports := []int{jellyfinPort}
	for _, k := range dlnaKnownDescs {
		ports = append(ports, k.port)
	}
	type hp struct {
		ip   string
		port int
	}
	var open []hp
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 256)
	seen := map[string]bool{}
	for _, ip := range targets {
		if seen[ip] {
			continue
		}
		seen[ip] = true
		for _, p := range ports {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(ip string, p int) {
				defer func() { <-sem; wg.Done() }()
				if dlnaOpen(ctx, ip, p, 500*time.Millisecond) {
					mu.Lock()
					open = append(open, hp{ip, p})
					mu.Unlock()
				}
			}(ip, p)
		}
	}
	wg.Wait()
	var locs []string
	for _, o := range open {
		locs = append(locs, dlnaCandidates(ctx, o.ip, o.port, false)...)
	}
	return locs
}

func dlnaLogin(_ context.Context, u string, _ SetupInput, _ string) (MusicConfig, error) {
	return MusicConfig{Kind: "dlna", URL: u, Auth: "none"}, nil
}

// ---- ContentDirectory ----

func (d *DLNA) control(ctx context.Context) (string, string, error) {
	d.mu.Lock()
	if d.ctrl != "" {
		c, s := d.ctrl, d.svc
		d.mu.Unlock()
		return c, s, nil
	}
	d.mu.Unlock()
	desc, err := fetchDesc(ctx, d.desc)
	if err != nil {
		var ae ampError
		if !errors.As(err, &ae) {
			err = classifyNetErr("Medienserver", d.desc, err)
		}
		d.setErr(err.Error())
		return "", "", err
	}
	d.mu.Lock()
	d.ctrl, d.svc = desc.ctrl, desc.svc
	if d.name == "" {
		d.name = desc.friendly
	}
	d.model = strings.TrimSpace(desc.manufacturer + " " + desc.model)
	d.mu.Unlock()
	return desc.ctrl, desc.svc, nil
}

func (d *DLNA) soap(ctx context.Context, action, args string) (string, error) {
	ctrl, svc, err := d.control(ctx)
	if err != nil {
		return "", err
	}
	if svc == "" {
		svc = cdDefault
	}
	body := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>` +
		fmt.Sprintf(`<u:%s xmlns:u="%s">%s</u:%s></s:Body></s:Envelope>`, action, svc, args, action)
	req, err := http.NewRequestWithContext(ctx, "POST", ctrl, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", fmt.Sprintf(`"%s#%s"`, svc, action))
	req.Header.Set("User-Agent", ua)
	resp, err := d.client.Do(req)
	if err != nil {
		e := classifyNetErr("Medienserver", ctrl, err)
		d.setErr(e.Error())
		d.mu.Lock()
		d.ctrl = "" // beim nächsten Mal neu lesen (Port kann sich ändern)
		d.mu.Unlock()
		return "", e
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 400 {
		code := fmt.Sprint(resp.StatusCode)
		if m := errorCodeRe.FindSubmatch(data); m != nil {
			code = string(m[1])
		}
		e := ampError{Code: "music_error", Msg: fmt.Sprintf("Medienserver lehnt %s ab (Fehler %s)", action, code), Detail: action + " " + code}
		if code == "701" {
			e = ampError{Code: "music_not_found", Msg: "Nicht gefunden", Detail: code}
		}
		d.setErr(e.Msg)
		return "", e
	}
	return string(data), nil
}

type didlRes struct {
	URL      string `xml:",chardata"`
	Protocol string `xml:"protocolInfo,attr"`
	Duration string `xml:"duration,attr"`
	Size     int64  `xml:"size,attr"`
	Rate     int    `xml:"sampleFrequency,attr"`
	Bits     int    `xml:"bitsPerSample,attr"`
	Channels int    `xml:"nrAudioChannels,attr"`
	Bitrate  int    `xml:"bitrate,attr"` // Bytes pro Sekunde (UPnP)
}

type didlObj struct {
	ID         string    `xml:"id,attr"`
	ParentID   string    `xml:"parentID,attr"`
	ChildCount int       `xml:"childCount,attr"`
	Title      string    `xml:"title"`
	Class      string    `xml:"class"`
	Artist     []string  `xml:"artist"`
	Creator    string    `xml:"creator"`
	Album      string    `xml:"album"`
	Art        []string  `xml:"albumArtURI"`
	Date       string    `xml:"date"`
	TrackNo    int       `xml:"originalTrackNumber"`
	Res        []didlRes `xml:"res"`
	container  bool
}

type didlDoc struct {
	Containers []didlObj `xml:"container"`
	Items      []didlObj `xml:"item"`
}

func parseDIDL(s string) ([]didlObj, error) {
	var doc didlDoc
	if err := xml.Unmarshal([]byte(s), &doc); err != nil {
		return nil, err
	}
	out := make([]didlObj, 0, len(doc.Containers)+len(doc.Items))
	for _, c := range doc.Containers {
		c.container = true
		out = append(out, c)
	}
	return append(out, doc.Items...), nil
}

// browse: eine Seite eines Ordners (BrowseDirectChildren) oder ein Objekt selbst (BrowseMetadata).
func (d *DLNA) browse(ctx context.Context, id string, meta bool, start, count int) ([]didlObj, int, error) {
	flag := "BrowseDirectChildren"
	if meta {
		flag = "BrowseMetadata"
	}
	body, err := d.soap(ctx, "Browse", "<ObjectID>"+xesc(id)+"</ObjectID><BrowseFlag>"+flag+"</BrowseFlag><Filter>*</Filter>"+
		fmt.Sprintf("<StartingIndex>%d</StartingIndex><RequestedCount>%d</RequestedCount><SortCriteria></SortCriteria>", start, count))
	if err != nil {
		return nil, 0, err
	}
	objs, err := parseDIDL(soapTag(body, "Result"))
	if err != nil {
		return nil, 0, ampError{Code: "music_error", Msg: "Antwort des Medienservers nicht lesbar: " + err.Error()}
	}
	total, _ := strconv.Atoi(soapTag(body, "TotalMatches"))
	if total < len(objs)+start {
		total = start + len(objs)
	}
	return objs, total, nil
}

// browseAll: alle Kinder eines Ordners (in Seiten zu 500, höchstens max).
func (d *DLNA) browseAll(ctx context.Context, id string, max int) ([]didlObj, error) {
	var all []didlObj
	for len(all) < max {
		objs, total, err := d.browse(ctx, id, false, len(all), 500)
		if err != nil {
			return nil, err
		}
		all = append(all, objs...)
		if len(objs) == 0 || len(all) >= total {
			break
		}
	}
	if len(all) > max {
		all = all[:max]
	}
	return all, nil
}

var tabNames = map[string][]string{
	"albums":    {"album", "albums", "alben", "all albums", "alle alben", "[all albums]"},
	"artists":   {"artist", "artists", "albumartist", "album artist", "album artists", "interpret", "interpreten", "künstler", "all artists", "alle interpreten"},
	"playlists": {"playlists", "playlist", "wiedergabelisten", "wiedergabeliste"},
}

func (d *DLNA) loadTabs(ctx context.Context) {
	d.mu.Lock()
	ok := d.tabsOK
	d.mu.Unlock()
	if ok {
		return
	}
	root, _, err := d.browse(ctx, "0", false, 0, 200)
	if err != nil {
		return
	}
	tabs := map[string]string{}
	match := func(list []didlObj) {
		for _, o := range list {
			if !o.container {
				continue
			}
			t := strings.ToLower(strings.TrimSpace(o.Title))
			for tab, names := range tabNames {
				if tabs[tab] == "" && contains(names, t) {
					tabs[tab] = o.ID
				}
			}
		}
	}
	match(root)
	if len(tabs) < 2 { // z. B. Synology/Twonky: erst „Music“/„Musik“
		for _, o := range root {
			t := strings.ToLower(o.Title)
			if o.container && (t == "music" || t == "musik" || t == "audio") {
				if sub, _, err := d.browse(ctx, o.ID, false, 0, 200); err == nil {
					match(sub)
				}
				break
			}
		}
	}
	search := false
	if body, err := d.soap(ctx, "GetSearchCapabilities", ""); err == nil {
		caps := soapTag(body, "SearchCaps")
		search = caps == "*" || strings.Contains(caps, "dc:title")
	}
	d.mu.Lock()
	d.tabs, d.tabsOK, d.searchOK = tabs, true, search
	d.mu.Unlock()
}

// ---- Umwandlung ----

func mimeOf(protocolInfo string) string {
	parts := strings.Split(protocolInfo, ":")
	if len(parts) >= 3 {
		return strings.ToLower(strings.TrimSpace(parts[2]))
	}
	return ""
}

// mediaOfMime: Container/Codec aus dem MIME-Typ der Ressource.
func mediaOfMime(mime string) (container, codec string) {
	switch {
	case strings.Contains(mime, "eac3") || strings.Contains(mime, "ec-3"):
		return "eac3", "eac3"
	case strings.Contains(mime, "ac3") || strings.Contains(mime, "dd-raw"):
		return "ac3", "ac3"
	case strings.Contains(mime, "truehd") || strings.Contains(mime, "mlp"):
		return "truehd", "truehd"
	case strings.Contains(mime, "dts"):
		return "dts", "dts"
	case strings.Contains(mime, "flac"):
		return "flac", "flac"
	case strings.Contains(mime, "mpeg") || strings.Contains(mime, "mp3"):
		return "mp3", "mp3"
	case strings.Contains(mime, "mp4") || strings.Contains(mime, "m4a") || strings.Contains(mime, "aac"):
		return "m4a", "aac"
	case strings.Contains(mime, "wav") || strings.Contains(mime, "audio/l16") || strings.Contains(mime, "audio/l24"):
		return "wav", "pcm_s16le"
	case strings.Contains(mime, "aif"):
		return "aiff", "pcm_s16be"
	case strings.Contains(mime, "ogg"):
		return "ogg", "vorbis"
	case strings.Contains(mime, "opus"):
		return "opus", "opus"
	case strings.Contains(mime, "dsf") || strings.Contains(mime, "dsd") || strings.Contains(mime, "dff"):
		return "dsf", "dsd"
	case strings.Contains(mime, "wma") || strings.Contains(mime, "asf"):
		return "wma", "wmav2"
	}
	return "", ""
}

func resMedia(r didlRes) *MediaInfo {
	cont, codec := mediaOfMime(mimeOf(r.Protocol))
	return &MediaInfo{Container: cont, Codec: codec, Rate: r.Rate, Bits: r.Bits, Channels: r.Channels, Size: r.Size, Bitrate: r.Bitrate * 8}
}

// bestRes: unter den Fassungen, die der SA30 direkt abspielt, die beste (verlustfrei vor verlustbehaftet, dann
// höchste Abtastrate/Bittiefe); gibt es keine, die erste. Beispiel: Server bietet MP3 und FLAC an -> FLAC.
func (d *DLNA) bestRes(o didlObj) (didlRes, bool) {
	var first, best *didlRes
	bestScore := int64(-1)
	for i := range o.Res {
		r := o.Res[i]
		if !strings.HasPrefix(strings.ToLower(r.Protocol), "http-get") || strings.TrimSpace(r.URL) == "" {
			continue
		}
		if first == nil {
			first = &o.Res[i]
		}
		m := resMedia(r)
		if tr, _ := d.caps.needsTranscode(m); !tr {
			if sc := resScore(m); sc > bestScore {
				best, bestScore = &o.Res[i], sc
			}
		}
	}
	if best != nil {
		return *best, true
	}
	if first != nil {
		return *first, true
	}
	return didlRes{}, false
}

// blockedRes: verlustfreies PCM über der Grenze (Abtastrate über SA30_MUSIC_MAX_RATE, mehr als 24 Bit), Mehrkanal
// (mehr als 2 Kanäle) und Dolby/DTS sind am SA30 ungetestet und gehen nicht an ihn. Andere fremde Formate (DSD, WMA)
// lehnt der SA30 nachweislich selbst ab. Unbekannte Kanalzahl (Server meldet nichts) gilt als Stereo.
func (d *DLNA) blockedRes(r didlRes) bool {
	m := resMedia(r)
	tr, _ := d.caps.needsTranscode(m)
	return tr && (pcmFamily(m) || m.Channels > 2 || surroundFamily(m))
}

var hmsRe = regexp.MustCompile(`^\d+:\d{1,2}:\d{1,2}(\.\d+)?$`)

func (d *DLNA) item(o didlObj) (MusicItem, bool) {
	cls := strings.ToLower(o.Class)
	m := MusicItem{ID: b64id(o.ID), Title: html.UnescapeString(o.Title), Count: o.ChildCount}
	if len(o.Art) > 0 && strings.TrimSpace(o.Art[0]) != "" {
		m.Cover = b64id(strings.TrimSpace(o.Art[0]))
	}
	if len(o.Date) >= 4 {
		m.Year, _ = strconv.Atoi(o.Date[:4])
	}
	artist := o.Creator
	if len(o.Artist) > 0 {
		artist = o.Artist[0]
	}
	m.Artist = artist
	if o.container {
		switch {
		case strings.Contains(cls, "album.musicalbum"):
			m.Type = "album"
		case strings.Contains(cls, "playlistcontainer"):
			m.Type = "playlist"
		default:
			m.Type = "folder"
		}
		return m, true
	}
	if !strings.HasPrefix(cls, "object.item.audioitem") {
		return m, false // Bilder, Videos
	}
	r, ok := d.bestRes(o)
	if !ok {
		return m, false
	}
	m.Type, m.Album, m.AlbumID, m.No = "track", o.Album, b64id(o.ParentID), o.TrackNo
	if hmsRe.MatchString(r.Duration) {
		m.Duration, _ = parseHMS(r.Duration)
	}
	m.Media = resMedia(r)
	m.Format = formatName(m.Media)
	return m, true
}

func (d *DLNA) items(objs []didlObj) []MusicItem {
	out := make([]MusicItem, 0, len(objs))
	for _, o := range objs {
		if it, ok := d.item(o); ok {
			out = append(out, it)
		}
	}
	return out
}

func (d *DLNA) decode(id string) (string, error) {
	if id == "" {
		return "0", nil
	}
	raw, ok := unb64id(id)
	if !ok {
		return "", badRequest("id")
	}
	return raw, nil
}

func (d *DLNA) Browse(ctx context.Context, req BrowseReq) (*MusicPage, error) {
	if req.Limit <= 0 || req.Limit > 200 {
		req.Limit = 60
	}
	p := &MusicPage{}
	page := func(objID string) error {
		objs, total, err := d.browse(ctx, objID, false, req.Start, req.Limit)
		if err != nil {
			return err
		}
		p.Items, p.Total = d.items(objs), total
		return nil
	}
	switch req.View {
	case "home":
		d.loadTabs(ctx)
		f := d.features()
		p.Features = &f
		return p, page("0")
	case "albums", "artists", "playlists":
		d.loadTabs(ctx)
		d.mu.Lock()
		id := d.tabs[req.View]
		d.mu.Unlock()
		if id == "" {
			return nil, badRequest("view")
		}
		return p, page(id)
	case "folder":
		id, err := d.decode(req.ID)
		if err != nil {
			return nil, err
		}
		return p, page(id)
	case "album", "playlist", "artist":
		id, err := d.decode(req.ID)
		if err != nil {
			return nil, err
		}
		meta, _, err := d.browse(ctx, id, true, 0, 1)
		if err != nil {
			return nil, err
		}
		if len(meta) > 0 {
			if h, ok := d.item(meta[0]); ok {
				h.Type = req.View
				p.Head = &h
			}
		}
		objs, err := d.browseAll(ctx, id, 2000)
		if err != nil {
			return nil, err
		}
		p.Items = d.items(objs)
		if p.Head == nil {
			p.Head = &MusicItem{ID: req.ID, Type: req.View}
		}
		if p.Head.Cover == "" { // viele Server geben das Cover nur bei den Titeln an
			for _, t := range p.Items {
				if t.Cover != "" {
					p.Head.Cover = t.Cover
					break
				}
			}
		}
		if p.Head.Artist == "" && len(p.Items) > 0 {
			p.Head.Artist = p.Items[0].Artist
		}
		if len(p.Items) > 0 {
			p.Head.Format = commonFormat(p.Items)
		}
		p.Total = len(p.Items)
		return p, nil
	case "search":
		q := strings.TrimSpace(req.Q)
		if q == "" {
			return p, nil
		}
		esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(q)
		crit := map[string]string{
			"albums": `upnp:class derivedfrom "object.container.album.musicAlbum" and dc:title contains "` + esc + `"`,
			"tracks": `upnp:class derivedfrom "object.item.audioItem" and dc:title contains "` + esc + `"`,
		}
		for _, key := range []string{"albums", "tracks"} {
			n := map[string]int{"albums": 24, "tracks": 50}[key]
			body, err := d.soap(ctx, "Search", "<ContainerID>0</ContainerID><SearchCriteria>"+xesc(crit[key])+"</SearchCriteria><Filter>*</Filter>"+
				fmt.Sprintf("<StartingIndex>0</StartingIndex><RequestedCount>%d</RequestedCount><SortCriteria></SortCriteria>", n))
			if err != nil {
				return nil, err
			}
			objs, err := parseDIDL(soapTag(body, "Result"))
			if err != nil {
				continue
			}
			if items := d.items(objs); len(items) > 0 {
				p.Sections = append(p.Sections, MusicSection{Key: key, Items: items})
				p.Total += len(items)
			}
		}
		return p, nil
	}
	return nil, badRequest("view")
}

// Tracks: Titel eines Ordners (bei Ordnern mit Unterordnern bis zwei Ebenen tief, z. B. Interpret → Alben).
func (d *DLNA) Tracks(ctx context.Context, kind, id string) ([]MusicItem, error) {
	switch kind {
	case "album", "playlist", "folder", "artist":
		raw, err := d.decode(id)
		if err != nil {
			return nil, err
		}
		var out []MusicItem
		var walk func(objID string, depth int) error
		walk = func(objID string, depth int) error {
			objs, err := d.browseAll(ctx, objID, 2000)
			if err != nil {
				return err
			}
			for _, o := range objs {
				if len(out) >= maxQueue {
					return nil
				}
				if o.container {
					if depth < 2 {
						if err := walk(o.ID, depth+1); err != nil {
							return err
						}
					}
					continue
				}
				if it, ok := d.item(o); ok && it.Type == "track" {
					out = append(out, it)
				}
			}
			return nil
		}
		if err := walk(raw, 0); err != nil {
			return nil, err
		}
		return out, nil
	case "track":
		var out []MusicItem
		for _, x := range strings.Split(id, ",") {
			raw, err := d.decode(x)
			if err != nil {
				return nil, err
			}
			objs, _, err := d.browse(ctx, raw, true, 0, 1)
			if err != nil {
				return nil, err
			}
			for _, it := range d.items(objs) {
				if it.Type == "track" {
					out = append(out, it)
				}
			}
		}
		return out, nil
	}
	return nil, badRequest("kind")
}

// rewrite: Adresse für den SA30 (falls der Server eine Adresse meldet, die der SA30 nicht erreicht).
func (d *DLNA) rewrite(u string) string {
	if d.streamOvr == nil {
		return u
	}
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	p.Scheme, p.Host = d.streamOvr.Scheme, d.streamOvr.Host
	return p.String()
}

// Stream: Die Ressource des Servers geht unverändert an den SA30. Die Adresse steckt nicht in MusicItem,
// deshalb wird das Objekt kurz neu gelesen (einmal pro Titel).
func (d *DLNA) Stream(t MusicItem) Stream {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st := Stream{Mime: "audio/flac"}
	raw, err := d.decode(t.ID)
	if err != nil {
		return st
	}
	objs, _, err := d.browse(ctx, raw, true, 0, 1)
	if err != nil || len(objs) == 0 {
		return st
	}
	r, ok := d.bestRes(objs[0])
	if !ok {
		return st
	}
	if d.blockedRes(r) {
		// Keine Adresse: der Player meldet den Fehler, der SA30 bekommt nichts.
		st.Note = "über der Grenze des SA30, nicht gesendet: " + formatName(resMedia(r))
		if ch := resMedia(r).Channels; ch > 2 {
			st.Note += ", " + strconv.Itoa(ch) + " Kanäle"
		}
		return st
	}
	st.URL = d.rewrite(strings.TrimSpace(r.URL))
	if m := mimeOf(r.Protocol); m != "" {
		st.Mime = m
	}
	if tr, _ := d.caps.needsTranscode(resMedia(r)); tr {
		st.Note = "nicht SA30-Format" // der Server bietet nichts Passenderes an; der SA30 lehnt es ggf. ab (DSD, WMA)
	}
	if len(objs[0].Art) > 0 {
		st.ArtURL = d.rewrite(strings.TrimSpace(objs[0].Art[0]))
	}
	return st
}

// Cover: nur Bilder vom Medienserver selbst (kein Abruf beliebiger Adressen über SA30 Remote).
func (d *DLNA) Cover(ctx context.Context, id string, size int) (*http.Response, error) {
	raw, ok := unb64id(id)
	if !ok {
		return nil, badRequest("id")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() != d.host {
		return nil, badRequest("id")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (d *DLNA) Diag(ctx context.Context) string {
	ctrl, svc, err := d.control(ctx)
	status := "erreichbar"
	if err != nil {
		status = "Fehler: " + err.Error()
	}
	d.loadTabs(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	var tabs []string
	for _, k := range []string{"albums", "artists", "playlists"} {
		if d.tabs[k] != "" {
			tabs = append(tabs, k+"="+d.tabs[k])
		}
	}
	ovr := "wie vom Server gemeldet"
	if d.streamOvr != nil {
		ovr = d.streamOvr.Scheme + "://" + d.streamOvr.Host
	}
	last := d.lastErr
	if last == "" {
		last = "–"
	}
	return fmt.Sprintf("%s „%s“ (%s, %s)\n  Beschreibung: %s\n  ContentDirectory: %s (%s)\n  Reiter: %s, Suche: %s\n  Adresse für den SA30: %s\n  Letzter Fehler: %s",
		d.product, d.name, d.model, status, d.desc, ctrl, svc, strings.Join(tabs, ", "), pyBool(d.searchOK), ovr, last)
}
