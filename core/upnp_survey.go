package core

// Bestandsaufnahme der UPnP-Dienste des SA30 für die Diagnose (nur lesend): Was meldet das Gerät per SSDP
// (ssdp:all, Unicast an seine IP), welche Geräte und Dienste stehen in den Gerätebeschreibungen? Damit lässt sich
// klären, ob der SA30 eine Warteschlange im Gerät anbietet (OpenHome „Playlist“) oder nur AVTransport.
// Seit 2.11.4 zusätzlich: Formatliste des Renderers (ConnectionManager GetProtocolInfo, Sink) und die Befehle
// von AVTransport (aus der Dienstbeschreibung). Gesucht: DIDL_S-Playlists (Rygel spielt sie selbst ab).

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

func upnpSurvey(host string) string {
	if net.ParseIP(host) == nil {
		return "–"
	}
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return "Fehler: " + err.Error()
	}
	defer pc.Close()
	addr, _ := net.ResolveUDPAddr("udp4", net.JoinHostPort(host, "1900"))
	for _, st := range []string{"ssdp:all", "upnp:rootdevice"} {
		msg := fmt.Sprintf("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n", st)
		pc.WriteTo([]byte(msg), addr)
	}
	sts, locs, servers := map[string]bool{}, map[string]bool{}, map[string]bool{}
	end := time.Now().Add(3 * time.Second)
	buf := make([]byte, 65535)
	for time.Now().Before(end) {
		pc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			break
		}
		if ua, ok := from.(*net.UDPAddr); !ok || ua.IP.String() != host {
			continue
		}
		for _, line := range strings.Split(string(buf[:n]), "\r\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "st":
				sts[v] = true
			case "location":
				locs[v] = true
			case "server":
				servers[v] = true
			}
		}
	}
	var b strings.Builder
	keys := func(m map[string]bool) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	fmt.Fprintf(&b, "  SSDP-Antworten (ST): %s\n", strings.Join(keys(sts), ", "))
	fmt.Fprintf(&b, "  SERVER: %s\n", strings.Join(keys(servers), " | "))
	for _, loc := range keys(locs) {
		fmt.Fprintf(&b, "  Beschreibung %s\n", loc)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", loc, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			fmt.Fprintf(&b, "    Fehler: %v\n", err)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
		cancel()
		var root xnode
		if err := xml.Unmarshal(body, &root); err != nil {
			fmt.Fprintf(&b, "    nicht lesbar: %v\n", err)
			continue
		}
		base := loc
		root.walk(func(n *xnode) {
			if n.XMLName.Local == "URLBase" && strings.TrimSpace(n.Content) != "" {
				base = strings.TrimSpace(n.Content)
			}
		})
		root.walk(func(n *xnode) {
			f := map[string]string{}
			for _, c := range n.Nodes {
				f[c.XMLName.Local] = strings.TrimSpace(c.Content)
			}
			switch n.XMLName.Local {
			case "device":
				fmt.Fprintf(&b, "    Gerät: %s „%s“ (%s %s %s)\n", f["deviceType"], f["friendlyName"], f["manufacturer"], f["modelName"], f["modelNumber"])
			case "service":
				fmt.Fprintf(&b, "      Dienst: %s  (control %s)\n", f["serviceType"], f["controlURL"])
			}
		})
		root.walk(func(n *xnode) {
			if n.XMLName.Local == "serviceList" {
				rendererDetails(&b, base, n)
			}
		})
	}
	if len(locs) == 0 {
		b.WriteString("  keine Antwort (Unicast an die IP des SA30)\n")
	}
	all := b.String()
	if strings.Contains(all, "av-openhome-org") {
		all += "  → OpenHome vorhanden (Warteschlange im Gerät möglich)\n"
	} else if len(locs) > 0 {
		all += "  → kein OpenHome gemeldet\n"
	}
	return strings.TrimRight(all, "\n")
}

// rendererDetails: nur für die Dienstliste mit AVTransport (der Renderer): Formatliste und Befehle.
func rendererDetails(b *strings.Builder, base string, list *xnode) {
	svc := map[string]map[string]string{}
	for _, n := range list.Nodes {
		if n.XMLName.Local != "service" {
			continue
		}
		f := map[string]string{}
		for _, c := range n.Nodes {
			f[c.XMLName.Local] = strings.TrimSpace(c.Content)
		}
		for _, name := range []string{"AVTransport", "ConnectionManager"} {
			if strings.Contains(f["serviceType"], ":service:"+name+":") {
				svc[name] = f
			}
		}
	}
	avt, ok := svc["AVTransport"]
	if !ok {
		return
	}
	resolve := func(ref string) string {
		bu, err1 := url.Parse(base)
		r, err2 := url.Parse(ref)
		if err1 != nil || err2 != nil || ref == "" {
			return ""
		}
		return bu.ResolveReference(r).String()
	}
	if u := resolve(avt["SCPDURL"]); u != "" {
		if acts, err := scpdActions(u); err != nil {
			fmt.Fprintf(b, "    AVTransport-Befehle: Fehler: %v\n", err)
		} else {
			fmt.Fprintf(b, "    AVTransport-Befehle: %s\n", strings.Join(acts, ", "))
		}
	}
	cm, ok := svc["ConnectionManager"]
	if !ok {
		b.WriteString("    Formatliste: kein ConnectionManager\n")
		return
	}
	resp, err := soapCall(resolve(cm["controlURL"]), cm["serviceType"], "GetProtocolInfo", "")
	if err != nil {
		fmt.Fprintf(b, "    Formatliste (GetProtocolInfo): Fehler: %v\n", err)
		return
	}
	b.WriteString(summarizeSink(soapTag(resp, "Sink")))
}

// summarizeSink fasst die Formatliste zusammen: MIME-Typen, DLNA-Profile, Playlist-Formate vollständig.
func summarizeSink(sink string) string {
	var b strings.Builder
	mimes, profiles, lists := map[string]bool{}, map[string]bool{}, []string{}
	n := 0
	for _, e := range strings.Split(sink, ",") {
		e = strings.TrimSpace(e)
		parts := strings.SplitN(e, ":", 4)
		if len(parts) < 4 {
			continue
		}
		n++
		mime := strings.ToLower(parts[2])
		mimes[mime] = true
		for _, kv := range strings.Split(parts[3], ";") {
			if pn, ok := strings.CutPrefix(kv, "DLNA.ORG_PN="); ok {
				profiles[pn] = true
			}
		}
		if isPlaylistFormat(mime, parts[3]) {
			lists = append(lists, e)
		}
	}
	keys := func(m map[string]bool) string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return strings.Join(out, ", ")
	}
	fmt.Fprintf(&b, "    Formatliste (GetProtocolInfo, Sink): %d Einträge\n", n)
	fmt.Fprintf(&b, "      MIME: %s\n", keys(mimes))
	if len(profiles) > 0 {
		fmt.Fprintf(&b, "      DLNA-Profile: %s\n", keys(profiles))
	}
	for _, l := range lists {
		fmt.Fprintf(&b, "      Playlist-Format: %s\n", l)
	}
	switch {
	case strings.Contains(sink, "DIDL_S"):
		b.WriteString("    → DIDL_S-Playlists gemeldet (der SA30 könnte eine Warteschlange selbst abspielen)\n")
	case len(lists) > 0:
		b.WriteString("    → Playlist-Formate gemeldet, aber kein DIDL_S\n")
	case n > 0:
		b.WriteString("    → keine Playlist-Formate gemeldet\n")
	}
	return b.String()
}

func isPlaylistFormat(mime, extra string) bool {
	if strings.Contains(extra, "DIDL_S") || strings.Contains(extra, "PLS") || strings.Contains(extra, "M3U") {
		return true
	}
	switch mime {
	case "text/xml", "application/xml", "audio/x-mpegurl", "audio/mpegurl", "application/vnd.apple.mpegurl",
		"audio/x-scpls", "application/x-mpegurl", "video/x-ms-asf", "audio/x-ms-wax":
		return true
	}
	return false
}

// scpdActions: Namen der Befehle aus einer Dienstbeschreibung (SCPD).
func scpdActions(u string) ([]string, error) {
	body, _, _, err := httpGet(u, 4*time.Second, 512<<10)
	if err != nil {
		return nil, err
	}
	var root xnode
	if err := xml.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	var acts []string
	root.walk(func(n *xnode) {
		if n.XMLName.Local != "action" {
			return
		}
		for _, c := range n.Nodes {
			if c.XMLName.Local == "name" {
				acts = append(acts, strings.TrimSpace(c.Content))
			}
		}
	})
	sort.Strings(acts)
	return acts, nil
}

// soapCall: SOAP-Aufruf an einen beliebigen Dienst (ohne InstanceID), nur lesend genutzt.
func soapCall(ctrl, svcType, action, args string) (string, error) {
	if ctrl == "" {
		return "", fmt.Errorf("keine controlURL")
	}
	body := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>` +
		fmt.Sprintf(`<u:%s xmlns:u="%s">%s</u:%s></s:Body></s:Envelope>`, action, svcType, args, action)
	req, err := http.NewRequest("POST", ctrl, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", fmt.Sprintf(`"%s#%s"`, svcType, action))
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return string(data), nil
}
