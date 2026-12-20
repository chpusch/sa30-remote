// Package mobile: Einstieg für die iOS-App (gomobile bind). Die App startet hier den gemeinsamen Kern (Paket core)
// und spricht danach mit ihm über dieselbe HTTP-Schnittstelle wie die Weboberfläche (/api/…, /events), nur auf
// 127.0.0.1 und mit einem zufälligen Zugangsschlüssel (andere Apps auf dem Gerät können den Port sonst erreichen).
//
// Swift: let url = try MobileStart(dir, build) … Anfragen mit Header "Authorization: <MobileAuthHeader()>".
// Seit 2.17.0 zeigt die App die Weboberfläche des Kerns in einem WKWebView: Der Zugang kommt dort als Cookie
// (CookieName/CookieValue), weil EventSource keinen eigenen Header schicken kann.
package mobile

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/chpusch/sa30-remote/core"
)

var (
	mu      sync.Mutex
	srv     *http.Server
	handler http.Handler
	port    int
	stopC   chan struct{}
	base    string
	user    = "sa30"
	pass    string
)

// AppPort: fester Port, damit die Weboberfläche bei jedem Start dieselbe Adresse (Origin) hat. Sonst wären
// localStorage (Sender, Eingangsnamen, Sprache, Haftungshinweis) nach jedem Start leer. Belegt → Zufallsport.
const AppPort = 38030

const cookieName = "sa30app"

// Start startet den Kern einmal je Prozess. dataDir = Ordner für die Einstellungsdatei (z. B. Application Support),
// build = Kennung der App (z. B. "ios-1.3.0 (12)"). Gibt die Basisadresse zurück, z. B. http://127.0.0.1:53124.
func Start(dataDir, build string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if srv != nil {
		return base, nil
	}
	if dataDir == "" {
		return "", errors.New("dataDir fehlt")
	}
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	pass = hex.EncodeToString(b)
	cfg := &core.Config{
		ConfigPath:     filepath.Join(dataDir, "sa30remote.json"),
		Local:          true,
		IdleDisconnect: 3 * time.Second, // ohne offene Ereignisverbindung schnell trennen (App im Hintergrund), Ruhemodus des SA30
		AuthUser:       user,
		AuthPass:       pass,
		AuthCookie:     cookieName,
		Playlist:       true, // Musik läuft im SA30 weiter, wenn die App schläft (ADR 0002)
	}
	if build != "" {
		core.Build = build
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", AppPort))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return "", err
		}
	}
	cfg.Port = ln.Addr().(*net.TCPAddr).Port
	app := core.New(cfg)
	app.Start()
	handler, port = app.Handler(), cfg.Port
	serveLocked(ln)
	stopC = make(chan struct{})
	go watch(stopC)
	base = fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	return base, nil
}

func serveLocked(ln net.Listener) {
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go s.Serve(ln)
	srv = s
}

// Wache: macOS/iOS schließen den lauschenden Socket, wenn die App im Hintergrund ist oder schläft
// (in CI beobachtet: Port im Zustand CLOSED, Verbindungen abgelehnt). Dann auf demselben Port neu lauschen,
// damit Adresse (Origin, localStorage) und Zugangsschlüssel gleich bleiben.
func watch(stop chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			Revive()
		}
	}
}

func alive(p int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Revive prüft, ob der Kern noch erreichbar ist, und lauscht sonst neu (die App ruft es beim Zurückkehren in
// den Vordergrund, die Wache alle 2 s). Gibt true zurück, wenn der Kern danach erreichbar ist.
func Revive() bool {
	mu.Lock()
	p := port
	mu.Unlock()
	if p == 0 {
		return false
	}
	if alive(p) {
		return true
	}
	mu.Lock()
	defer mu.Unlock()
	if srv == nil || port != p {
		return false
	}
	srv.Close() // alten Socket freigeben
	var ln net.Listener
	var err error
	for i := 0; i < 10; i++ {
		if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return false
	}
	serveLocked(ln)
	return true
}

// AuthHeader: Wert für den Header "Authorization" (Basic, Zufallspasswort dieses Starts).
func AuthHeader() string {
	mu.Lock()
	defer mu.Unlock()
	if pass == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

// CookieName/CookieValue: Cookie für den WKWebView (Domain 127.0.0.1, Pfad /), gilt nur für diesen Start.
func CookieName() string { return cookieName }

func CookieValue() string {
	mu.Lock()
	defer mu.Unlock()
	return pass
}

// BaseURL: Adresse des laufenden Kerns, leer vor Start.
func BaseURL() string {
	mu.Lock()
	defer mu.Unlock()
	return base
}

// Version des Kerns (= Version der Server-Version, z. B. 2.15.0).
func Version() string { return core.Version }

// Stop beendet die HTTP-Schnittstelle (für Tests; die App lässt den Kern bis zum Prozessende laufen).
func Stop() {
	mu.Lock()
	s := srv
	srv, base, port = nil, "", 0
	if stopC != nil {
		close(stopC)
		stopC = nil
	}
	mu.Unlock()
	if s != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.Shutdown(ctx)
	}
}
