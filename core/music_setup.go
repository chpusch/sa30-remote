package core

// Einrichtung des Musikservers in der App (Einstellungen → Musikserver). Gespeichert in der Einstellungsdatei
// (0600): Adresse, Adresse für den SA30, Zugangs-Token bzw. API-Schlüssel, Benutzer. Nie das Passwort.
// Das Token geht nie zurück an den Browser. Wird die Adresse geändert, ist eine neue Anmeldung nötig (sonst
// könnte jemand im Heimnetz die Adresse auf einen eigenen Server umbiegen und das Token abgreifen).
// Sind Umgebungsvariablen gesetzt, haben sie Vorrang und die Einrichtung in der App ist gesperrt.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

type MusicSetup struct {
	cfg    *Config
	player *Player
	device string
	locked bool // per Umgebungsvariablen eingerichtet

	mu sync.Mutex // nur eine Einrichtung gleichzeitig
}

// current: aktive Konfiguration (Umgebung oder Datei).
func (m *MusicSetup) current() *MusicConfig {
	if m.locked {
		return envMusicConfig()
	}
	return m.cfg.musicConfig()
}

// info für die Oberfläche, ohne Token.
func (m *MusicSetup) info() map[string]any {
	res := map[string]any{"locked": m.locked, "configured": false, "docker": inContainer()}
	if c := m.current(); c != nil {
		res["configured"] = true
		res["kind"], res["url"], res["stream_url"], res["auth"] = c.Kind, c.URL, c.StreamURL, c.Auth
		res["user"], res["server"] = c.UserName, c.Server
		name := c.Product
		if k, ok := musicKinds[c.Kind]; ok && name == "" {
			name = k.Name
		}
		res["name"] = name
	}
	return res
}

func strField(body map[string]any, k string) string {
	s, _ := body[k].(string)
	return s
}

// probeServer prüft eine Adresse. kind "auto" (oder leer): Jellyfin, dann Subsonic.
func probeServer(ctx context.Context, kindName, u string) (ServerInfo, error) {
	if kindName != "" && kindName != "auto" {
		k, ok := musicKinds[kindName]
		if !ok {
			return ServerInfo{}, badRequest("kind")
		}
		return k.Probe(ctx, u)
	}
	var netErr error
	for _, name := range urlKinds {
		info, err := musicKinds[name].Probe(ctx, u)
		if err == nil {
			return info, nil
		}
		var ae ampError
		if !(errorsAs(err, &ae) && strings.HasPrefix(ae.Code, "music_not_")) && netErr == nil {
			netErr = err // Netzwerkfehler sagen mehr als „kein Jellyfin“
		}
	}
	if netErr != nil {
		return ServerInfo{}, netErr
	}
	return ServerInfo{}, ampError{Code: "music_not_supported", Msg: fmt.Sprintf("Unter %s antwortet kein unterstützter Musikserver (Jellyfin, Navidrome/Subsonic)", u), Detail: u}
}

// discover: UPnP/DLNA-Medienserver im Heimnetz suchen.
func (m *MusicSetup) discover(ctx context.Context, hints []string) (any, error) {
	if m.locked {
		return nil, ampError{Code: "music_env_locked", Msg: "Der Musikserver ist über Umgebungsvariablen eingerichtet"}
	}
	list := []ServerInfo{}
	for _, k := range musicKinds {
		if k.Discover != nil {
			list = append(list, k.Discover(ctx, hints)...)
		}
	}
	return list, nil
}

func (m *MusicSetup) handle(ctx context.Context, path string, body map[string]any) (any, error) {
	if m.locked {
		return nil, ampError{Code: "music_env_locked", Msg: "Der Musikserver ist über Umgebungsvariablen eingerichtet"}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch path {
	case "/api/music/setup/check":
		return probeServer(ctx, strField(body, "kind"), strField(body, "url"))
	case "/api/music/setup/remove":
		if old := m.cfg.musicConfig(); old != nil {
			if k, ok := musicKinds[old.Kind]; ok && k.Logout != nil {
				k.Logout(ctx, *old, m.device)
			}
		}
		m.cfg.saveMusic(nil)
		m.player.SetSource(nil)
		m.player.amp.addEvent("Musikserver getrennt")
		return map[string]bool{"ok": true}, nil
	}
	info, err := probeServer(ctx, strField(body, "kind"), strField(body, "url"))
	if err != nil {
		return nil, err
	}
	kindName := info.Kind
	kind := musicKinds[kindName]
	stream := strings.TrimSpace(strField(body, "stream_url"))
	if stream != "" {
		cands, err := normalizeServerURL(stream)
		if err != nil || !strings.Contains(stream, "://") {
			return nil, ampError{Code: "music_bad_stream_url", Msg: "Ungültige Adresse für den SA30 (mit http:// oder https://)", Detail: stream}
		}
		stream = cands[0]
	}
	in := SetupInput{Auth: strField(body, "auth"), Username: strField(body, "username"), Password: strField(body, "password"),
		APIKey: strField(body, "api_key"), User: strField(body, "user")}
	if in.Auth != "apikey" && in.Auth != "none" {
		in.Auth = "user"
	}
	old := m.cfg.musicConfig()
	var c MusicConfig
	newLogin := in.Username != "" || in.APIKey != "" || in.Auth == "none"
	switch {
	case newLogin:
		if c, err = kind.Login(ctx, info.URL, in, m.device); err != nil {
			return nil, err
		}
	case old != nil && old.Kind == kindName && old.URL == info.URL:
		c = *old // nur die Adresse für den SA30 geändert: Anmeldung bleibt
	default:
		return nil, ampError{Code: "music_login_needed", Msg: "Bitte anmelden"}
	}
	c.Kind, c.URL, c.StreamURL, c.Server, c.Product = kindName, info.URL, stream, info.Name, info.KindName
	src := kind.Build(c, loadMusicCaps(), m.device)
	// Zugang prüfen: eine Seite der Bibliothek lesen
	if _, err := src.Browse(ctx, BrowseReq{View: "home", Limit: 1}); err != nil {
		return nil, err
	}
	if newLogin && old != nil && (old.Token != c.Token || old.URL != c.URL) {
		if k, ok := musicKinds[old.Kind]; ok && k.Logout != nil {
			k.Logout(ctx, *old, m.device) // altes Token zurückziehen
		}
	}
	m.cfg.saveMusic(&c)
	m.player.SetSource(src)
	ev := fmt.Sprintf("Musikserver eingerichtet: %s %s", info.KindName, c.URL)
	if c.UserName != "" {
		ev += ", Benutzer " + c.UserName
	}
	m.player.amp.addEvent(ev)
	return map[string]any{"ok": true, "server": c.Server, "user": c.UserName}, nil
}

var errorsAs = errors.As
