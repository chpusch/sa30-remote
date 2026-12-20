package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testDesc = `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<friendlyName>NAS Musik</friendlyName><modelName>MiniDLNA</modelName><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:ContentDirectory:1</serviceType><controlURL>/ctl/ContentDir</controlURL>
</service></serviceList></device></root>`

// Ohne SSDP-Antwort (Docker-Bridge-Netz) findet die Eingabe IP:Port den Server über die bekannten Pfade.
func TestDLNAProbeHTTPFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rootDesc.xml" {
			w.Write([]byte(testDesc))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	in, err := dlnaProbe(ctx, strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "NAS Musik" || !strings.HasSuffix(in.URL, "/rootDesc.xml") {
		t.Errorf("gefunden: %+v", in)
	}
}

// Jellyfin/Emby: Beschreibung unter /dlna/<Server-ID>/description.xml.
func TestDLNAJellyfinCandidate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			w.Write([]byte(`{"Id":"0123456789abcdef0123456789abcdef","ServerName":"x"}`))
		case "/dlna/0123456789abcdef0123456789abcdef/description.xml":
			w.Write([]byte(testDesc))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	got := dlnaCandidates(context.Background(), host, p, true)
	found := false
	for _, loc := range got {
		if strings.Contains(loc, "/dlna/0123456789abcdef0123456789abcdef/description.xml") {
			if _, err := fetchDesc(context.Background(), loc); err != nil {
				t.Fatal(err)
			}
			found = true
		}
	}
	if !found {
		t.Errorf("Jellyfin-Adresse fehlt: %v", got)
	}
}

// Beschreibungsadresse ohne http:// (so tippt man sie ab).
func TestDLNAProbeNoScheme(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/MediaServer/DeviceDescription.xml" {
			w.Write([]byte(testDesc))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	hp := strings.TrimPrefix(srv.URL, "http://")
	for _, in := range []string{hp + "/MediaServer/DeviceDescription.xml", hp} {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		info, err := dlnaProbe(ctx, in)
		cancel()
		if err != nil || !strings.HasSuffix(info.URL, "/MediaServer/DeviceDescription.xml") {
			t.Errorf("%s: %+v %v", in, info, err)
		}
	}
}

// Eingabe nur mit IP und Port: auch ein Pfad, der zu einem anderen Port gehört (FRITZ!Box), wird probiert,
// der zum Port passende Pfad kommt zuerst.
func TestDLNACandidatesAnyPath(t *testing.T) {
	got := dlnaCandidates(context.Background(), "127.0.0.1", 1, true)
	if !contains(got, "http://127.0.0.1:1/MediaServerDevDesc.xml") || !contains(got, "http://127.0.0.1:1/MediaServer/DeviceDescription.xml") {
		t.Errorf("Pfade fehlen: %v", got)
	}
	got = dlnaCandidates(context.Background(), "127.0.0.1", 8200, true)
	if len(got) == 0 || got[0] != "http://127.0.0.1:8200/rootDesc.xml" {
		t.Errorf("Pfad des Ports nicht zuerst: %v", got)
	}
	for i, a := range got {
		for _, b := range got[i+1:] {
			if a == b {
				t.Errorf("doppelt: %s", a)
			}
		}
	}
}

// Ein Port, der kein HTTP spricht, hält die Suche nicht für jeden Pfad auf.
func TestDLNAProbeSkipsDeadPort(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { time.Sleep(10 * time.Second); c.Close() }()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	t0 := time.Now()
	if _, err := dlnaProbe(ctx, ln.Addr().String()); err == nil {
		t.Fatal("kein Fehler")
	}
	if d := time.Since(t0); d > 9*time.Second {
		t.Errorf("zu langsam: %v", d)
	}
}
