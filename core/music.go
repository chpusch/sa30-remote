package core

// Musikserver (eigene Bibliothek) über den UPnP-Renderer des SA30.
//
// Aufbau: Eine Quelle (MusicSource) liefert Bibliothek, Cover und Stream-Adressen. Der Player (player.go) führt die
// Warteschlange und steuert den SA30 per UPnP; der SA30 holt jeden Titel selbst direkt vom Musikserver.
// Der Server und das Handy streamen nie.
//
// Neue Quelle anbinden (z. B. Subsonic/Navidrome, Emby, Plex): MusicSource implementieren, in newMusicSource eintragen.
// Siehe docs/music-sources.md.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// MusicItem ist ein Eintrag der Bibliothek, unabhängig vom Server. Type: artist, album, track, playlist.
type MusicItem struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist,omitempty"`
	ArtistID string  `json:"artist_id,omitempty"`
	Album    string  `json:"album,omitempty"`
	AlbumID  string  `json:"album_id,omitempty"`
	Year     int     `json:"year,omitempty"`
	No       int     `json:"no,omitempty"`   // Titelnummer
	Disc     int     `json:"disc,omitempty"` // CD-Nummer
	Duration float64 `json:"dur,omitempty"`  // Sekunden
	Count    int     `json:"count,omitempty"`
	Cover    string  `json:"cover,omitempty"`  // ID für /api/music/cover/<id>, leer = kein Bild
	Format   string  `json:"format,omitempty"` // z. B. "FLAC 24/96"
	Fav      bool    `json:"fav,omitempty"`

	Media *MediaInfo `json:"-"` // nur Titel: was der SA30 bekommt
}

// MediaInfo beschreibt die Datei eines Titels (für die Entscheidung direkt abspielen oder umwandeln).
type MediaInfo struct {
	Container string // flac, mp3, m4a, ogg, ...
	Codec     string // flac, mp3, aac, alac, vorbis, opus, pcm_s16le, ...
	Rate      int    // Hz
	Bits      int
	Channels  int
	Size      int64
	Bitrate   int // bit/s
}

// MusicSection ist eine Gruppe auf einer Seite. Key wird von der Oberfläche übersetzt (latest, random, ...).
type MusicSection struct {
	Key   string      `json:"key"`
	Items []MusicItem `json:"items"`
	More  string      `json:"more,omitempty"` // Ansicht mit allen Einträgen
}

// MusicPage ist das Ergebnis von Browse. Head: Kopf einer Detailseite (Album, Interpret, Playlist).
type MusicPage struct {
	Head     *MusicItem     `json:"head,omitempty"`
	Sections []MusicSection `json:"sections,omitempty"`
	Items    []MusicItem    `json:"items,omitempty"`
	Total    int            `json:"total"`              // -1 = unbekannt (weiterladen, bis eine Seite kürzer als Limit ist)
	Features *MusicFeatures `json:"features,omitempty"` // nur „home“: aktuelle Reiter/Suche der Quelle
}

// MusicFeatures: was die Oberfläche für diese Quelle anbietet (Reiter der Bibliothek, Suche).
type MusicFeatures struct {
	Tabs   []string `json:"tabs"` // home, albums, artists, playlists
	Search bool     `json:"search"`
}

// Stream ist das, was der SA30 abholt.
type Stream struct {
	URL        string
	Mime       string
	Transcoded bool   // vom Musikserver umgewandelt (dann kein Spulen)
	Note       string // z. B. "OGG → FLAC"
	ArtURL     string // Cover für die UPnP-Metadaten (optional)
}

// BrowseReq: View ist eine der Ansichten unten, ID die Detailseite, Q der Suchbegriff, Sort die Sortierung
// der Albenliste (name, added, artist, year).
type BrowseReq struct {
	View, ID, Q, Sort string
	Start, Limit      int
}

// Ansichten: home, albums, artists, playlists, search, artist, album, playlist, folder (Ordner eines UPnP-Servers).
var musicViews = map[string]bool{"home": true, "albums": true, "artists": true, "playlists": true, "search": true,
	"artist": true, "album": true, "playlist": true, "folder": true}

// MusicSource ist die Schnittstelle für einen Musikserver.
type MusicSource interface {
	Kind() string // "jellyfin", "subsonic", "dlna"
	Name() string // Anzeigename (z. B. "Navidrome", "MinimServer")
	Features() MusicFeatures
	Browse(ctx context.Context, req BrowseReq) (*MusicPage, error)
	// Tracks liefert die Titel zum Abspielen: kind album, playlist, artist (alle Titel) oder track (ids kommagetrennt).
	Tracks(ctx context.Context, kind, id string) ([]MusicItem, error)
	Stream(t MusicItem) Stream
	Cover(ctx context.Context, id string, size int) (*http.Response, error)
	// Diag: Klartext für die Diagnose, ohne Zugangsschlüssel.
	Diag(ctx context.Context) string
	// Redact entfernt Zugangsdaten aus Adressen (Diagnose, Log).
	Redact(s string) string
}

// Alle Reiter und Suche (Jellyfin, Subsonic).
var fullFeatures = MusicFeatures{Tabs: []string{"home", "albums", "artists", "playlists"}, Search: true}

// Einstellungen, die für alle Quellen gelten: Was der SA30 direkt abspielt und bis zu welcher Abtastrate.
// Alles andere wandelt der Musikserver in FLAC um.
type musicCaps struct {
	direct  map[string]bool
	maxRate int
}

func loadMusicCaps() musicCaps {
	// 384 kHz: am SA30 getestet (2.17.11, Nutzer): FLAC 24/352,8 und 24/384 laufen direkt, Anzeige stimmt.
	// DSD im Original lehnt der SA30 ab (kein Ton) -> bleibt umgewandelt (nicht in der Liste).
	c := musicCaps{direct: map[string]bool{}, maxRate: 384000}
	for _, s := range strings.Split(envOr("SA30_MUSIC_DIRECT", "flac,mp3,aac,alac,wav,aiff,ogg,opus"), ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			c.direct[s] = true
		}
	}
	if n, err := strconv.Atoi(os.Getenv("SA30_MUSIC_MAX_RATE")); err == nil && n >= 44100 {
		c.maxRate = n
	}
	return c
}

// pcmFamily: verlustfreie PCM-Formate. Liegen sie über der Grenze (Abtastrate, > 24 Bit), sind sie am SA30
// ungetestet und werden nicht gesendet (DLNA, wo der Server nicht umwandeln kann).
func pcmFamily(m *MediaInfo) bool {
	switch codecFamily(m) {
	case "flac", "alac", "wav", "aiff":
		return true
	}
	return false
}

// resScore bewertet eine direkt abspielbare Fassung: verlustfrei vor verlustbehaftet, dann Abtastrate, Bittiefe, Bitrate.
// int64, damit es auch auf 32-Bit-Systemen (Raspberry Pi ARMv6/v7) passt.
func resScore(m *MediaInfo) int64 {
	var s int64
	if pcmFamily(m) {
		s = 1 << 40
	}
	return s + int64(m.Rate)<<8 + int64(m.Bits)<<2 + int64(m.Bitrate/1_000_000)
}

// codecFamily fasst Codec-Namen zusammen (pcm_s24le -> wav usw.), so wie SA30_MUSIC_DIRECT sie nennt.
func codecFamily(m *MediaInfo) string {
	c := strings.ToLower(m.Codec)
	switch {
	case strings.HasPrefix(c, "pcm"):
		if strings.Contains(strings.ToLower(m.Container), "aif") {
			return "aiff"
		}
		return "wav"
	case c == "vorbis":
		return "ogg"
	case strings.HasPrefix(c, "wma"): // wmav1, wmav2, wmapro, wmalossless
		return "wma"
	case c == "":
		return strings.ToLower(m.Container)
	}
	return c
}

// targetRate: höchste erlaubte Abtastrate derselben Familie (44,1 bzw. 48 kHz).
func targetRate(rate, max int) int {
	base := 48000
	if rate%44100 == 0 {
		base = 44100
	}
	n := max / base
	if n < 1 {
		n = 1
	}
	return base * n
}

// surroundFamily: Dolby- und DTS-Formate (auch Atmos, das in E-AC-3/TrueHD steckt). Der SA30 ist ein Stereo-Verstärker,
// diese Formate sind an ihm ungetestet.
func surroundFamily(m *MediaInfo) bool {
	switch codecFamily(m) {
	case "ac3", "eac3", "truehd", "mlp", "dts", "dca":
		return true
	}
	return false
}

// needsTranscode: Codec unbekannt für den SA30, Abtastrate oder Bittiefe zu hoch, mehr als zwei Kanäle.
func (c musicCaps) needsTranscode(m *MediaInfo) (bool, int) {
	if m == nil {
		return false, 0
	}
	rate := 0
	if m.Rate > c.maxRate {
		rate = targetRate(m.Rate, c.maxRate)
	}
	return !c.direct[codecFamily(m)] || rate > 0 || m.Bits > 24 || m.Channels > 2, rate
}

func formatName(m *MediaInfo) string {
	if m == nil {
		return ""
	}
	f := strings.ToUpper(codecFamily(m))
	switch f {
	case "":
		return ""
	case "FLAC", "ALAC", "WAV", "AIFF":
		if m.Bits > 0 && m.Rate > 0 {
			return f + " " + strconv.Itoa(m.Bits) + "/" + khz(m.Rate)
		}
	default:
		if m.Bitrate > 0 {
			return f + " " + strconv.Itoa(m.Bitrate/1000) + " kbit/s"
		}
	}
	return f
}

func khz(rate int) string {
	if rate%1000 == 0 {
		return strconv.Itoa(rate / 1000)
	}
	return strconv.FormatFloat(float64(rate)/1000, 'f', 1, 64)
}

var mimeByContainer = map[string]string{"flac": "audio/flac", "mp3": "audio/mpeg", "m4a": "audio/mp4", "mp4": "audio/mp4",
	"aac": "audio/aac", "wav": "audio/wav", "aiff": "audio/aiff", "aif": "audio/aiff", "ogg": "audio/ogg", "oga": "audio/ogg",
	"opus": "audio/ogg", "wma": "audio/x-ms-wma", "dsf": "audio/x-dsf", "dff": "audio/x-dff", "ape": "audio/x-ape", "wv": "audio/x-wavpack"}

// Sicher für URL-Pfade und Abfragen: IDs der Musikserver bestehen aus Buchstaben, Ziffern und Bindestrichen.
// UPnP-Objekt-IDs sind beliebige Zeichenketten und werden base64url-kodiert (deshalb bis 600 Zeichen).
var musicIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,600}$`)

func validMusicID(id string) bool { return musicIDRe.MatchString(id) }

// ---- Einrichtung (in der App oder per Umgebungsvariablen) ----

// MusicConfig: Zugang zu einem Musikserver, so wie er in der Einstellungsdatei steht. Das Token geht nie an den Browser.
type MusicConfig struct {
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	StreamURL string `json:"stream_url,omitempty"` // Adresse für den SA30, leer = URL
	Auth      string `json:"auth"`                 // user (Token aus Anmeldung), apikey oder none (UPnP)
	Token     string `json:"token"`
	Salt      string `json:"salt,omitempty"` // Subsonic-Anmeldung ohne API-Schlüssel: t = md5(Passwort + salt)
	UserID    string `json:"user_id,omitempty"`
	UserName  string `json:"user_name,omitempty"`
	Server    string `json:"server,omitempty"`  // Name des Servers (Anzeige)
	Product   string `json:"product,omitempty"` // Art des Servers (Anzeige), z. B. "Navidrome", "MinimServer"
}

// ServerInfo: Antwort der öffentlichen Serverabfrage (ohne Anmeldung).
type ServerInfo struct {
	Kind         string   `json:"kind"`      // jellyfin, subsonic, dlna
	KindName     string   `json:"kind_name"` // Anzeige, z. B. "Navidrome"
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	LocalAddress string   `json:"local_address,omitempty"` // vom Server gemeldete Adresse im Heimnetz
	URL          string   `json:"url"`                     // geprüfte, bereinigte Adresse
	Auth         []string `json:"auth"`                    // mögliche Anmeldungen: user, apikey, none
	Model        string   `json:"model,omitempty"`
}

// SetupInput: Eingaben aus dem Einrichtungsdialog. Das Passwort wird nur für die Anmeldung verwendet, nie gespeichert.
type SetupInput struct {
	Auth, Username, Password, APIKey, User string
}

// musicKind beschreibt eine Art von Musikserver. Neue Server: Eintrag in musicKinds (siehe docs/music-sources.md).
type musicKind struct {
	Name  string
	Probe func(ctx context.Context, u string) (ServerInfo, error)
	Login func(ctx context.Context, u string, in SetupInput, deviceID string) (MusicConfig, error)
	// Logout zieht ein Token zurück (beim Trennen oder neu Anmelden), Fehler sind egal. Optional.
	Logout func(ctx context.Context, c MusicConfig, deviceID string)
	Build  func(c MusicConfig, caps musicCaps, deviceID string) MusicSource
	// Discover sucht Server im Heimnetz (nur UPnP), hints = IP-Adressen, deren /24 per Unicast gefragt wird. Optional.
	Discover func(ctx context.Context, hints []string) []ServerInfo
}

var musicKinds = map[string]musicKind{
	"jellyfin": {Name: "Jellyfin", Probe: jellyfinProbe, Login: jellyfinLogin, Logout: jellyfinLogout,
		Build: func(c MusicConfig, caps musicCaps, dev string) MusicSource { return newJellyfin(c, caps, dev) }},
	"subsonic": {Name: "Subsonic", Probe: subsonicProbe, Login: subsonicLogin,
		Build: func(c MusicConfig, caps musicCaps, dev string) MusicSource { return newSubsonic(c, caps) }},
	"dlna": {Name: "UPnP/DLNA", Probe: dlnaProbe, Login: dlnaLogin, Discover: dlnaDiscover,
		Build: func(c MusicConfig, caps musicCaps, dev string) MusicSource { return newDLNA(c, caps) }},
}

// urlKinds: Reihenfolge der automatischen Erkennung, wenn in der App eine Adresse eingegeben wird.
var urlKinds = []string{"jellyfin", "subsonic"}

// b64id/unb64id: beliebige IDs (UPnP-Objekt-IDs, Adressen) in URL-sichere IDs umwandeln.
func b64id(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func unb64id(s string) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return string(b), err == nil && validMusicID(s)
}

// envMusicConfig: Musikserver aus Umgebungsvariablen (haben Vorrang vor der App), nil = keiner.
func envMusicConfig() *MusicConfig {
	u := strings.TrimSpace(os.Getenv("SA30_JELLYFIN_URL"))
	if u == "" {
		return nil
	}
	return &MusicConfig{Kind: "jellyfin", URL: u, StreamURL: strings.TrimSpace(os.Getenv("SA30_JELLYFIN_STREAM_URL")),
		Auth: "apikey", Token: strings.TrimSpace(os.Getenv("SA30_JELLYFIN_KEY")), UserName: strings.TrimSpace(os.Getenv("SA30_JELLYFIN_USER"))}
	// weitere Quellen hier, z. B. SA30_SUBSONIC_URL
}

func buildMusic(c *MusicConfig, dev string) MusicSource {
	if c == nil {
		return nil
	}
	k, ok := musicKinds[c.Kind]
	if !ok {
		return nil
	}
	return k.Build(*c, loadMusicCaps(), dev)
}

// normalizeServerURL: aus dem Browser kopierte Adressen bereinigen (…/web/#/home), ohne Schema → Kandidaten https und http.
func normalizeServerURL(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 300 {
		return nil, ampError{Code: "music_bad_url", Msg: "Ungültige Adresse"}
	}
	cands := []string{raw}
	if !strings.Contains(raw, "://") {
		cands = []string{"https://" + raw, "http://" + raw}
		if strings.HasSuffix(strings.Split(raw, "/")[0], ":8096") { // Standard-Port von Jellyfin ist http
			cands = []string{"http://" + raw, "https://" + raw}
		}
	}
	out := []string{}
	for _, c := range cands {
		u, err := url.Parse(c)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return nil, ampError{Code: "music_bad_url", Msg: "Ungültige Adresse", Detail: raw}
		}
		path := u.Path
		if i := strings.Index(path, "/web"); i >= 0 {
			path = path[:i]
		}
		out = append(out, u.Scheme+"://"+u.Host+strings.TrimRight(path, "/"))
	}
	return out, nil
}

// classifyNetErr: verständliche Fehler für die häufigsten Ursachen. Name nicht gefunden → Hinweis auf SA30_DNS
// (meist eine Domain aus dem Heimnetz, die der Docker-DNS nicht kennt).
func classifyNetErr(name, rawURL string, err error) ampError {
	host := rawURL
	if u, e := url.Parse(rawURL); e == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	var dnsErr *net.DNSError
	var unknownCA x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certErr x509.CertificateInvalidError
	var tlsErr *tls.CertificateVerificationError
	var ne net.Error
	switch {
	case errors.As(err, &dnsErr) && !dnsErr.IsTimeout:
		hint := " Ist es eine Domain aus dem Heimnetz, die IP-Adresse des Servers eintragen."
		if inContainer() {
			hint = " Ist es eine Domain aus dem Heimnetz: In der .env SA30_DNS auf den DNS-Server im Heimnetz setzen " +
				"(z. B. die IP des Routers oder Pi-hole) und den Container neu starten, oder die IP-Adresse des Servers eintragen."
		}
		return ampError{Code: "music_dns", Msg: fmt.Sprintf("%s: Der Name „%s“ wurde nicht gefunden (DNS).%s", name, host, hint), Detail: host}
	case errors.As(err, &unknownCA) || errors.As(err, &hostErr) || errors.As(err, &certErr) || errors.As(err, &tlsErr):
		return ampError{Code: "music_tls", Msg: fmt.Sprintf("%s: Das https-Zertifikat von „%s“ wird nicht akzeptiert (selbst signiert?). Die http-Adresse im Heimnetz verwenden, z. B. http://<IP>:8096.", name, host), Detail: host}
	case errors.As(err, &ne) && ne.Timeout():
		return ampError{Code: "music_timeout", Msg: fmt.Sprintf("%s antwortet nicht (%s)", name, host), Detail: host}
	}
	return ampError{Code: "music_unreachable", Msg: fmt.Sprintf("%s nicht erreichbar (%v)", name, err), Detail: err.Error()}
}

// streamExt: Dateiendung für die Stream-Adresse (manche Renderer richten sich danach). Nach Codec, weil Jellyfin
// als Container auch Listen wie "mov,mp4,m4a,3gp,3g2,mj2" meldet.
func streamExt(m *MediaInfo) string {
	if m == nil {
		return "flac"
	}
	switch f := codecFamily(m); f {
	case "flac", "mp3", "wav", "aiff":
		return f
	case "aac", "alac":
		if strings.ToLower(m.Container) == "aac" {
			return "aac"
		}
		return "m4a"
	}
	if c := strings.Split(strings.ToLower(m.Container), ",")[0]; musicIDRe.MatchString(c) && c != "" {
		return c
	}
	return "flac"
}
