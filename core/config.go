package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config sammelt die Einstellungen aus Umgebungsvariablen und Kommandozeile.
type Config struct {
	Port           int
	Host           string
	ConfigPath     string
	IdleDisconnect time.Duration // ohne offene Oberfläche nach dieser Zeit trennen (0 = nie)
	Local          bool          // nur auf 127.0.0.1 lauschen (nicht im Heimnetz erreichbar)
	AuthUser       string
	AuthPass       string
	AuthCookie     string // Name eines Cookies, das statt Basic Auth das Passwort tragen darf (App: WebView, siehe mobile)
	Playlist       bool   // eigene Musik als Playlist im SA30 abspielen (App, ADR 0002), sonst Warteschlange im Kern

	mu sync.Mutex
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func loadConfigFromEnv() *Config {
	c := &Config{
		Host:       strings.TrimSpace(os.Getenv("SA30_HOST")),
		ConfigPath: os.Getenv("SA30_CONFIG"),
		AuthUser:   envOr("SA30_USER", "sa30"),
		AuthPass:   os.Getenv("SA30_PASSWORD"),
	}
	c.Port, _ = strconv.Atoi(envOr("SA30_PORT", "8030"))
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SA30_LOCAL"))) {
	case "1", "true", "yes", "ja", "on":
		c.Local = true
	}
	idle, err := strconv.Atoi(envOr("SA30_IDLE_DISCONNECT", "60"))
	if err != nil {
		idle = 60
	}
	c.IdleDisconnect = time.Duration(idle) * time.Second
	if c.ConfigPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		c.ConfigPath = filepath.Join(home, ".sa30remote.json")
	}
	return c
}

// Gespeichert werden die IP des Verstärkers, die Geräte-ID für Musikserver und der in der App eingerichtete
// Musikserver (mit Zugangs-Token, nie mit Passwort). Keine Sender auf dem Server (die liegen im Browser).
// Die Datei ist nur für den Programm-Benutzer lesbar (0600).
func (c *Config) load() map[string]any {
	data := map[string]any{}
	b, err := os.ReadFile(c.ConfigPath)
	if err == nil {
		_ = json.Unmarshal(b, &data)
	}
	return data
}

func (c *Config) savedHost() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := c.load()
	if _, old := data["presets"]; old { // alte Versionen haben Sender auf dem Server gespeichert -> entfernen
		delete(data, "presets")
		c.write(data)
	}
	h, _ := data["host"].(string)
	return h
}

func (c *Config) save(host string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := c.load()
	data["host"] = host
	c.write(data)
}

// musicConfig: in der App eingerichteter Musikserver, nil = keiner.
func (c *Config) musicConfig() *MusicConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, ok := c.load()["music"]
	if !ok || raw == nil {
		return nil
	}
	b, _ := json.Marshal(raw)
	var m MusicConfig
	if json.Unmarshal(b, &m) != nil || m.Kind == "" || m.URL == "" || (m.Token == "" && m.Auth != "none") {
		return nil
	}
	return &m
}

func (c *Config) saveMusic(m *MusicConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := c.load()
	if m == nil {
		delete(data, "music")
	} else {
		data["music"] = m
	}
	c.write(data)
}

// deviceID: zufällige, feste Kennung dieser Installation (Musikserver binden ihr Token daran).
func (c *Config) deviceID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := c.load()
	if id, _ := data["device_id"].(string); len(id) >= 8 {
		return id
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := "sa30remote-" + hex.EncodeToString(b)
	data["device_id"] = id
	c.write(data)
	return id
}

func (c *Config) write(data map[string]any) {
	_ = os.MkdirAll(filepath.Dir(c.ConfigPath), 0o755)
	b, _ := json.MarshalIndent(data, "", " ")
	tmp := c.ConfigPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		err = os.Rename(tmp, c.ConfigPath)
		if err == nil {
			return
		}
		fmt.Printf("[SA30] Konnte Einstellungen nicht speichern: %v\n", err)
		return
	} else {
		fmt.Printf("[SA30] Konnte Einstellungen nicht speichern: %v\n", err)
	}
}
