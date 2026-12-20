// SA30 Remote – schlanke Web-Fernbedienung für den Arcam SA30.
//
// Start:    ./sa30remote                 (danach http://localhost:8030 öffnen)
// Optionen: --port 8030  --host 192.168.1.50  (IP des Verstärkers, sonst Suche in der App)
//
//	--local (nur auf diesem Rechner erreichbar)  --no-browser (Browser beim Start nicht öffnen)
//
// Umgebungsvariablen (z. B. für Docker):
//
//	SA30_HOST            IP des Verstärkers
//	SA30_PORT            Port der Web-Oberfläche (Standard 8030)
//	SA30_CONFIG          Pfad der Einstellungsdatei (Standard ~/.sa30remote.json)
//	SA30_SCAN_SUBNETS    Netze für die Gerätesuche, z. B. 192.168.1.0/24
//	SA30_IDLE_DISCONNECT Sekunden ohne offene Oberfläche, nach denen die Verbindung zum SA30 getrennt wird,
//	                     damit er in den Standby gehen kann (Standard 60, 0 = immer verbunden bleiben)
//	SA30_USER / SA30_PASSWORD  optionaler Passwortschutz (HTTP Basic Auth)
//	SA30_LOCAL           1 = nur auf diesem Rechner erreichbar (wie --local)
//	SA30_JELLYFIN_URL    eigene Musik: Adresse des Jellyfin-Servers, z. B. https://jellyfin.example.de
//	SA30_JELLYFIN_KEY    API-Schlüssel (Jellyfin: Dashboard → API-Schlüssel)
//	SA30_JELLYFIN_USER   Benutzer, dessen Bibliothek gezeigt wird (Standard: erster Administrator)
//	SA30_JELLYFIN_STREAM_URL  optional: andere Adresse, unter der der SA30 Jellyfin erreicht (z. B. http://192.168.1.10:8096)
//	SA30_MUSIC_DIRECT    Formate, die der SA30 direkt bekommt (Standard flac,mp3,aac,alac,wav,aiff,ogg,opus), der Rest als FLAC
//	SA30_MUSIC_MAX_RATE  höchste Abtastrate, die der SA30 direkt bekommt (Standard 192000)
//	SA30_UID             nur wenn als root gestartet (Docker): Rechte auf den Einstellungsordner geben und
//	                     zu diesem Benutzer wechseln
//
// Keine Abhängigkeiten, nur die Go-Standardbibliothek.
// Protokoll: Arcam „SH306E – IP/Serial programming interface for the SA30“, TCP-Port 50000.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/chpusch/sa30-remote/core" // Zeitzone per TZ, auch im minimalen Docker-Image
)

// Version steht in core/version.go. Build ändert sich automatisch mit jeder neuen Programmdatei:
// offene Browser vergleichen ihn mit dem Server und laden nach einem Deployment neu.
const Version = core.Version

var Build = buildID()

func buildID() string {
	h := sha256.New()
	if exe, err := os.Executable(); err == nil {
		if b, err := os.ReadFile(exe); err == nil {
			h.Write(b)
			return hex.EncodeToString(h.Sum(nil))[:8]
		}
	}
	h.Write([]byte(Version))
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// serverZone: Ist TZ gesetzt, aber leer (die Compose-Dateien reichen ${TZ:-} immer durch), nimmt Go UTC.
// Dann gilt die Zeitzone aus /etc/localtime, im Docker-Container die des Servers (per Compose eingebunden).
func serverZone(path string) {
	if v, ok := os.LookupEnv("TZ"); !ok || v != "" {
		return // ohne TZ liest Go /etc/localtime selbst, mit TZ gilt die angegebene Zone
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if loc, err := time.LoadLocationFromTZData("Local", b); err == nil {
		time.Local = loc
	}
}

func main() {
	serverZone("/etc/localtime")
	cfg := core.LoadConfigFromEnv()
	port := flag.Int("port", cfg.Port, "Port der Web-Oberfläche")
	host := flag.String("host", cfg.Host, "IP-Adresse des SA30 (sonst gespeicherte bzw. Suche in der App)")
	health := flag.Bool("healthcheck", false, "prüft, ob der Server antwortet (für Docker), und beendet sich")
	version := flag.Bool("version", false, "Version anzeigen")
	local := flag.Bool("local", cfg.Local, "nur auf diesem Rechner erreichbar (nicht im Heimnetz)")
	noBrowser := flag.Bool("no-browser", false, "Browser beim Start nicht öffnen")
	flag.Parse()
	cfg.Port = *port
	cfg.Host = strings.TrimSpace(*host)
	cfg.Local = *local

	if *version {
		fmt.Printf("SA30 Remote %s (%s)\n", Version, Build)
		return
	}
	if *health {
		c := &http.Client{Timeout: 4 * time.Second}
		resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.Port))
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}

	dropPrivileges(cfg.ConfigPath)

	core.Build = Build
	app := core.New(cfg)
	app.Start()

	tty := interactive()
	addr := fmt.Sprintf(":%d", cfg.Port)
	if cfg.Local {
		addr = fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if alreadyRunning(cfg.Port) {
			fmt.Printf("SA30 Remote läuft schon / is already running: http://localhost:%d\n", cfg.Port)
			if tty && !*noBrowser {
				openBrowser(fmt.Sprintf("http://localhost:%d", cfg.Port))
			}
			return
		}
		fmt.Fprintf(os.Stderr, "[SA30] Port %d ist belegt oder nicht nutzbar / port in use or not available: %v\n", cfg.Port, err)
		fmt.Fprintln(os.Stderr, "       Anderen Port wählen / choose another port: --port 8031")
		if tty {
			waitEnter()
		}
		os.Exit(1)
	}
	srv := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second}
	printStart(cfg, tty)
	if tty && !*noBrowser && !core.InContainer() {
		openBrowser(fmt.Sprintf("http://localhost:%d", cfg.Port))
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt) // sauber beenden bei "docker stop"
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "[SA30]", err)
		os.Exit(1)
	}
}
