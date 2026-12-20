package core

import (
	"net/http"
	"strings"
)

// App: der ganze Kern (Steuerung, Webradio, Musik, HTTP-Schnittstelle) für das Hauptprogramm und die iOS-App.
// Beide benutzen dieselbe HTTP-Schnittstelle wie die Weboberfläche (/api/…, /events).
type App struct {
	Cfg     *Config
	amp     *Amp
	player  *Player
	handler http.Handler
}

// LoadConfigFromEnv: Einstellungen aus den Umgebungsvariablen (SA30_…).
func LoadConfigFromEnv() *Config { return loadConfigFromEnv() }

// New baut den Kern. host = IP des Verstärkers (leer = gespeicherte bzw. Suche in der App).
// Build muss vorher gesetzt sein.
func New(cfg *Config) *App {
	a := newAmp(cfg)
	r := newRadio(a)
	h := strings.TrimSpace(cfg.Host)
	if h == "" {
		h = cfg.savedHost()
	}
	if h != "" {
		a.state.Set("host", h)
		a.setHost(h)
	}
	// Musikserver: Umgebungsvariablen haben Vorrang, sonst die Einrichtung aus der App
	dev := cfg.deviceID()
	mc, fromEnv := envMusicConfig(), true
	if mc == nil {
		mc, fromEnv = cfg.musicConfig(), false
	}
	player := newPlayer(a, r, buildMusic(mc, dev))
	player.ev = newUPnPEvents(a, r, cfg)
	player.plMode = cfg.Playlist
	ms := &MusicSetup{cfg: cfg, player: player, device: dev, locked: fromEnv}
	return &App{Cfg: cfg, amp: a, player: player, handler: newServer(cfg, a, r, ms, player)}
}

// Start: Verbindungsschleife zum Verstärker starten (verbindet erst bei Nutzung, siehe Ruhemodus).
func (a *App) Start() {
	a.amp.start()
	if a.Cfg.Playlist {
		go a.player.resumeWatch() // laufende Playlist im SA30 übernehmen (nach Neustart der App, von einem anderen Gerät)
	}
}

// Handler: die HTTP-Schnittstelle samt Weboberfläche.
func (a *App) Handler() http.Handler { return a.handler }

// LocalIPv4s: eigene IPv4-Adressen im Heimnetz (für die Startausgabe).
func LocalIPv4s() []string { return localIPv4s() }
