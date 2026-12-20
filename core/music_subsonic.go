package core

// Subsonic/OpenSubsonic als Musikquelle: Navidrome, Gonic, Airsonic(-Advanced), Ampache, LMS, Funkwhale …
//
// Anmeldung (der SA30 kann keine Kopfzeilen schicken, Zugang steht in der Adresse):
//   - apikey: OpenSubsonic-Erweiterung apiKeyAuthentication (Navidrome ab 0.65: Spieler → API-Schlüssel erzeugen).
//     Ein Parameter apiKey=…, widerrufbar, nicht aus dem Passwort abgeleitet. Darf nicht mit u/t/s kombiniert werden.
//   - user: klassisch u + t=md5(Passwort+Salz) + s. Gespeichert werden t und s; das wirkt wie ein Passwort.
//
// Formate: Kennt der Server die OpenSubsonic-Erweiterung transcoding (Navidrome), entscheidet er anhand des
// SA30-Profils (getTranscodeDecision), sonst gilt die eigene Regel (direkt bzw. MP3 320).

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ssVersion = "1.16.1"

type Subsonic struct {
	base, stream string
	auth         string // apikey | user
	key          string // API-Schlüssel bzw. Token t
	salt         string
	user         string
	product      string
	caps         musicCaps
	client       *http.Client

	mu        sync.Mutex
	lastErr   string
	ext       map[string]bool
	extLoaded bool
	artists   []MusicItem
	artistsAt time.Time
	lastNote  string // letzte Formatentscheidung (Diagnose)
}

func newSubsonic(c MusicConfig, caps musicCaps) *Subsonic {
	base := strings.TrimRight(c.URL, "/")
	stream := strings.TrimRight(c.StreamURL, "/")
	if stream == "" {
		stream = base
	}
	p := c.Product
	if p == "" {
		p = "Subsonic"
	}
	return &Subsonic{base: base, stream: stream, auth: c.Auth, key: c.Token, salt: c.Salt, user: c.UserName, product: p,
		caps: caps, client: &http.Client{Timeout: 15 * time.Second}}
}

func (s *Subsonic) Kind() string            { return "subsonic" }
func (s *Subsonic) Name() string            { return s.product }
func (s *Subsonic) Features() MusicFeatures { return fullFeatures }

func (s *Subsonic) Redact(x string) string {
	for _, v := range []string{s.key, s.salt} {
		if len(v) >= 4 {
			x = strings.ReplaceAll(x, v, "***")
		}
	}
	return x
}

// authValues: Pflichtparameter jeder Anfrage.
func ssAuth(auth, key, salt, user string) url.Values {
	q := url.Values{"v": {ssVersion}, "c": {"SA30Remote"}}
	if auth == "apikey" {
		q.Set("apiKey", key)
	} else if user != "" {
		q.Set("u", user)
		q.Set("t", key)
		q.Set("s", salt)
	}
	return q
}

func (s *Subsonic) params(kv ...string) url.Values {
	q := ssAuth(s.auth, s.key, s.salt, s.user)
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return q
}

// ssID: IDs kommen je nach Server als Zahl oder Zeichenkette.
type ssID string

func (i *ssID) UnmarshalJSON(b []byte) error {
	var x string
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
	} else {
		x = string(b)
	}
	*i = ssID(x)
	return nil
}

// encID: IDs, die nicht URL-sicher sind, werden kodiert (selten, z. B. Pfade als IDs).
func encID(id string) string {
	if id == "" {
		return ""
	}
	if validMusicID(id) && !strings.HasPrefix(id, "B64-") {
		return id
	}
	return "B64-" + b64id(id)
}

func decID(id string) (string, bool) {
	if strings.HasPrefix(id, "B64-") {
		return unb64id(id[4:])
	}
	return id, validMusicID(id)
}

type ssAlbum struct {
	ID        ssID `json:"id"`
	Name      string
	Title     string
	Artist    string
	ArtistID  ssID `json:"artistId"`
	CoverArt  ssID `json:"coverArt"`
	SongCount int
	Year      int
	Starred   string
	Song      []ssSong
}

type ssSong struct {
	ID           ssID `json:"id"`
	Title        string
	Album        string
	AlbumID      ssID `json:"albumId"`
	Artist       string
	ArtistID     ssID `json:"artistId"`
	Track        int
	DiscNumber   int
	Year         int
	Duration     int
	CoverArt     ssID `json:"coverArt"`
	Suffix       string
	ContentType  string
	BitRate      int
	SamplingRate int
	BitDepth     int
	ChannelCount int
	Size         int64
	IsDir        bool
	Type         string
	Starred      string
}

type ssArtist struct {
	ID         ssID `json:"id"`
	Name       string
	CoverArt   ssID `json:"coverArt"`
	AlbumCount int
	Album      []ssAlbum
}

type ssPlaylist struct {
	ID        ssID `json:"id"`
	Name      string
	SongCount int
	CoverArt  ssID `json:"coverArt"`
	Entry     []ssSong
}

type ssStreamDetails struct {
	Container, Codec               string
	AudioSamplerate, AudioBitdepth int
	AudioBitrate, AudioChannels    int
}

type ssDecision struct {
	CanDirectPlay, CanTranscode bool
	TranscodeParams             string
	ErrorReason                 string
	SourceStream                *ssStreamDetails
	TranscodeStream             *ssStreamDetails
}

type ssResp struct {
	R struct {
		Status        string
		Version       string
		Type          string
		ServerVersion string
		OpenSubsonic  bool
		Error         *struct {
			Code    int
			Message string
		}
		AlbumList2    *struct{ Album []ssAlbum }
		Starred2      *struct{ Album []ssAlbum }
		Playlists     *struct{ Playlist []ssPlaylist }
		Playlist      *ssPlaylist
		Artists       *struct{ Index []struct{ Artist []ssArtist } }
		Artist        *ssArtist
		Album         *ssAlbum
		Song          *ssSong
		SearchResult3 *struct {
			Artist []ssArtist
			Album  []ssAlbum
			Song   []ssSong
		}
		OpenSubsonicExtensions []struct{ Name string }
		TokenInfo              *struct{ Username string }
		TranscodeDecision      *ssDecision
	} `json:"subsonic-response"`
}

func (s *Subsonic) setErr(m string) {
	s.mu.Lock()
	s.lastErr = time.Now().Format("15:04:05") + " " + s.Redact(m)
	s.mu.Unlock()
}

// ssCall: eine Anfrage an die Subsonic-API (JSON). body != nil → POST.
func ssCall(ctx context.Context, client *http.Client, base, endpoint string, q url.Values, body []byte) (*ssResp, error) {
	q.Set("f", "json")
	u := base + "/rest/" + endpoint + ".view?" + q.Encode()
	method := "GET"
	var rd io.Reader
	if body != nil {
		method, rd = "POST", bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, ampError{Code: "music_bad_url", Msg: "Ungültige Adresse", Detail: base}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return nil, classifyNetErr("Subsonic-Server", base, err)
	}
	defer resp.Body.Close()
	var r ssResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&r); err != nil || r.R.Status == "" {
		return nil, ampError{Code: "music_not_subsonic", Msg: fmt.Sprintf("Unter %s antwortet kein Subsonic-Server (HTTP %d)", base, resp.StatusCode), Detail: base}
	}
	if r.R.Status != "ok" && r.R.Error != nil {
		e := r.R.Error
		switch e.Code {
		case 40, 44:
			return &r, ampError{Code: "music_login", Msg: "Anmeldung abgelehnt: " + e.Message, Detail: strconv.Itoa(e.Code)}
		case 41, 42:
			return &r, ampError{Code: "music_login_method", Msg: "Diese Anmeldeart unterstützt der Server nicht: " + e.Message, Detail: strconv.Itoa(e.Code)}
		case 70:
			return &r, ampError{Code: "music_not_found", Msg: "Nicht gefunden", Detail: e.Message}
		}
		return &r, ampError{Code: "music_error", Msg: fmt.Sprintf("Fehler vom Subsonic-Server (%d): %s", e.Code, e.Message), Detail: strconv.Itoa(e.Code)}
	}
	return &r, nil
}

func (s *Subsonic) call(ctx context.Context, endpoint string, kv ...string) (*ssResp, error) {
	r, err := ssCall(ctx, s.client, s.base, endpoint, s.params(kv...), nil)
	if err != nil {
		s.setErr(err.Error())
	}
	return r, err
}

func productName(typ string) string {
	switch strings.ToLower(typ) {
	case "":
		return "Subsonic"
	case "navidrome":
		return "Navidrome"
	case "gonic":
		return "gonic"
	case "airsonic", "airsonic-advanced":
		return "Airsonic"
	case "ampache":
		return "Ampache"
	case "lms":
		return "LMS"
	case "funkwhale":
		return "Funkwhale"
	}
	return strings.ToUpper(typ[:1]) + typ[1:]
}

func ssExtensions(ctx context.Context, client *http.Client, base string) map[string]bool {
	ext := map[string]bool{}
	if r, err := ssCall(ctx, client, base, "getOpenSubsonicExtensions", url.Values{"v": {ssVersion}, "c": {"SA30Remote"}}, nil); err == nil {
		for _, e := range r.R.OpenSubsonicExtensions {
			ext[e.Name] = true
		}
	}
	return ext
}

// subsonicProbe: ping ohne Anmeldung. Auch die Fehlerantwort („Parameter fehlt“) verrät einen Subsonic-Server.
func subsonicProbe(ctx context.Context, raw string) (ServerInfo, error) {
	cands, err := normalizeServerURL(raw)
	if err != nil {
		return ServerInfo{}, err
	}
	var first error
	client := &http.Client{Timeout: 10 * time.Second}
	for _, u := range cands {
		r, err := ssCall(ctx, client, u, "ping", url.Values{"v": {ssVersion}, "c": {"SA30Remote"}}, nil)
		if r == nil {
			if first == nil {
				first = err
			}
			continue
		}
		p := productName(r.R.Type)
		ver := r.R.ServerVersion
		if ver == "" {
			ver = "API " + r.R.Version
		}
		info := ServerInfo{Kind: "subsonic", KindName: p, Name: p, Version: ver, URL: u, Auth: []string{"user"}}
		if ssExtensions(ctx, client, u)["apiKeyAuthentication"] {
			info.Auth = []string{"apikey", "user"}
		}
		return info, nil
	}
	return ServerInfo{}, first
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// subsonicLogin: API-Schlüssel prüfen bzw. aus Benutzer und Passwort Token und Salz bilden (Passwort wird verworfen).
func subsonicLogin(ctx context.Context, u string, in SetupInput, _ string) (MusicConfig, error) {
	c := MusicConfig{Kind: "subsonic", URL: u, Auth: in.Auth}
	client := &http.Client{Timeout: 10 * time.Second}
	if in.Auth == "apikey" {
		c.Token = strings.TrimSpace(in.APIKey)
		if c.Token == "" {
			return c, ampError{Code: "music_login_needed", Msg: "API-Schlüssel fehlt"}
		}
		if _, err := ssCall(ctx, client, u, "ping", ssAuth("apikey", c.Token, "", ""), nil); err != nil {
			return c, err
		}
		c.UserName = strings.TrimSpace(in.User)
		if r, err := ssCall(ctx, client, u, "tokenInfo", ssAuth("apikey", c.Token, "", ""), nil); err == nil && r.R.TokenInfo != nil {
			c.UserName = r.R.TokenInfo.Username
		}
		return c, nil
	}
	c.UserName = strings.TrimSpace(in.Username)
	if c.UserName == "" {
		return c, ampError{Code: "music_login_needed", Msg: "Benutzername fehlt"}
	}
	c.Auth, c.Salt = "user", randomHex(8)
	c.Token = md5hex(in.Password + c.Salt)
	if _, err := ssCall(ctx, client, u, "ping", ssAuth("user", c.Token, c.Salt, c.UserName), nil); err != nil {
		return c, err
	}
	return c, nil
}

// ---- Umwandlung in MusicItem ----

func ssCodec(suffix, contentType string) (container, codec string) {
	s := strings.ToLower(strings.TrimPrefix(suffix, "."))
	switch s {
	case "flac", "mp3", "opus", "wav", "dsf", "dff", "ape", "wv":
		codec = map[string]string{"flac": "flac", "mp3": "mp3", "opus": "opus", "wav": "pcm_s16le", "dsf": "dsd", "dff": "dsd",
			"ape": "ape", "wv": "wavpack"}[s]
	case "m4a", "mp4", "m4b", "aac":
		codec = "aac"
		if strings.Contains(strings.ToLower(contentType), "alac") {
			codec = "alac"
		}
	case "ogg", "oga":
		codec = "vorbis"
	case "aif", "aiff", "aifc":
		codec, s = "pcm_s16be", "aiff"
	}
	return s, codec
}

func (s *Subsonic) song(x ssSong) MusicItem {
	cont, codec := ssCodec(x.Suffix, x.ContentType)
	m := &MediaInfo{Container: cont, Codec: codec, Rate: x.SamplingRate, Bits: x.BitDepth, Channels: x.ChannelCount,
		Size: x.Size, Bitrate: x.BitRate * 1000}
	return MusicItem{ID: encID(string(x.ID)), Type: "track", Title: x.Title, Artist: x.Artist, ArtistID: encID(string(x.ArtistID)),
		Album: x.Album, AlbumID: encID(string(x.AlbumID)), Year: x.Year, No: x.Track, Disc: x.DiscNumber, Duration: float64(x.Duration),
		Cover: encID(string(x.CoverArt)), Format: formatName(m), Fav: x.Starred != "", Media: m}
}

func (s *Subsonic) album(a ssAlbum) MusicItem {
	name := a.Name
	if name == "" {
		name = a.Title
	}
	return MusicItem{ID: encID(string(a.ID)), Type: "album", Title: name, Artist: a.Artist, ArtistID: encID(string(a.ArtistID)),
		Year: a.Year, Count: a.SongCount, Cover: encID(string(a.CoverArt)), Fav: a.Starred != ""}
}

func (s *Subsonic) artist(a ssArtist) MusicItem {
	return MusicItem{ID: encID(string(a.ID)), Type: "artist", Title: a.Name, Count: a.AlbumCount, Cover: encID(string(a.CoverArt))}
}

func (s *Subsonic) playlist(p ssPlaylist) MusicItem {
	return MusicItem{ID: encID(string(p.ID)), Type: "playlist", Title: p.Name, Count: p.SongCount, Cover: encID(string(p.CoverArt))}
}

func (s *Subsonic) albums(list []ssAlbum) []MusicItem {
	out := make([]MusicItem, 0, len(list))
	for _, a := range list {
		out = append(out, s.album(a))
	}
	return out
}

func (s *Subsonic) songs(list []ssSong) []MusicItem {
	out := make([]MusicItem, 0, len(list))
	for _, x := range list {
		if x.IsDir || (x.Type != "" && x.Type != "music") {
			continue
		}
		out = append(out, s.song(x))
	}
	return out
}

var ssAlbumSort = map[string][]string{
	"name":   {"type", "alphabeticalByName"},
	"added":  {"type", "newest"},
	"artist": {"type", "alphabeticalByArtist"},
	"year":   {"type", "byYear", "fromYear", "9999", "toYear", "0"},
	"random": {"type", "random"},
}

func (s *Subsonic) albumList(ctx context.Context, sort string, start, limit int) ([]MusicItem, error) {
	kv, ok := ssAlbumSort[sort]
	if !ok {
		kv = ssAlbumSort["name"]
	}
	r, err := s.call(ctx, "getAlbumList2", append(kv, "offset", strconv.Itoa(start), "size", strconv.Itoa(limit))...)
	if err != nil {
		return nil, err
	}
	if r.R.AlbumList2 == nil {
		return []MusicItem{}, nil
	}
	return s.albums(r.R.AlbumList2.Album), nil
}

func (s *Subsonic) allArtists(ctx context.Context) ([]MusicItem, error) {
	s.mu.Lock()
	if s.artists != nil && time.Since(s.artistsAt) < 5*time.Minute {
		a := s.artists
		s.mu.Unlock()
		return a, nil
	}
	s.mu.Unlock()
	r, err := s.call(ctx, "getArtists")
	if err != nil {
		return nil, err
	}
	out := []MusicItem{}
	if r.R.Artists != nil {
		for _, idx := range r.R.Artists.Index {
			for _, a := range idx.Artist {
				out = append(out, s.artist(a))
			}
		}
	}
	s.mu.Lock()
	s.artists, s.artistsAt = out, time.Now()
	s.mu.Unlock()
	return out, nil
}

func (s *Subsonic) playlists(ctx context.Context) ([]MusicItem, error) {
	r, err := s.call(ctx, "getPlaylists")
	if err != nil {
		return nil, err
	}
	out := []MusicItem{}
	if r.R.Playlists != nil {
		for _, p := range r.R.Playlists.Playlist {
			out = append(out, s.playlist(p))
		}
	}
	return out, nil
}

func pageOf(list []MusicItem, start, limit int) []MusicItem {
	if start >= len(list) {
		return []MusicItem{}
	}
	return list[start:min(len(list), start+limit)]
}

func (s *Subsonic) Browse(ctx context.Context, req BrowseReq) (*MusicPage, error) {
	if req.Limit <= 0 || req.Limit > 200 {
		req.Limit = 60
	}
	p := &MusicPage{}
	var err error
	switch req.View {
	case "home":
		res := make([][]MusicItem, 4)
		errs := make([]error, 4)
		var wg sync.WaitGroup
		wg.Add(4)
		go func() { defer wg.Done(); res[0], errs[0] = s.albumList(ctx, "added", 0, 18) }()
		go func() {
			defer wg.Done()
			r, err := s.call(ctx, "getStarred2")
			if err == nil && r.R.Starred2 != nil {
				res[1] = pageOf(s.albums(r.R.Starred2.Album), 0, 18)
			}
		}()
		go func() { defer wg.Done(); res[2], errs[2] = s.albumList(ctx, "random", 0, 18) }()
		go func() { defer wg.Done(); res[3], errs[3] = s.playlists(ctx) }()
		wg.Wait()
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		for i, k := range []string{"latest", "favorites", "random", "playlists"} {
			if len(res[i]) > 0 {
				sec := MusicSection{Key: k, Items: pageOf(res[i], 0, 18)}
				sec.More = map[string]string{"latest": "albums:added", "playlists": "playlists"}[k]
				p.Sections = append(p.Sections, sec)
			}
		}
	case "albums":
		p.Items, err = s.albumList(ctx, req.Sort, req.Start, req.Limit)
		p.Total = req.Start + len(p.Items)
		if len(p.Items) == req.Limit {
			p.Total = -1 // Subsonic nennt keine Gesamtzahl
		}
	case "artists", "playlists":
		var all []MusicItem
		if req.View == "artists" {
			all, err = s.allArtists(ctx)
		} else {
			all, err = s.playlists(ctx)
		}
		p.Items, p.Total = pageOf(all, req.Start, req.Limit), len(all)
	case "search":
		if strings.TrimSpace(req.Q) == "" {
			return p, nil
		}
		r, err := s.call(ctx, "search3", "query", req.Q, "artistCount", "12", "albumCount", "24", "songCount", "50")
		if err != nil {
			return nil, err
		}
		if sr := r.R.SearchResult3; sr != nil {
			var ar []MusicItem
			for _, a := range sr.Artist {
				ar = append(ar, s.artist(a))
			}
			for _, sec := range []MusicSection{{Key: "artists", Items: ar}, {Key: "albums", Items: s.albums(sr.Album)}, {Key: "tracks", Items: s.songs(sr.Song)}} {
				if len(sec.Items) > 0 {
					p.Sections = append(p.Sections, sec)
					p.Total += len(sec.Items)
				}
			}
		}
	case "album", "playlist", "artist":
		id, ok := decID(req.ID)
		if !ok {
			return nil, badRequest("id")
		}
		switch req.View {
		case "album":
			r, err := s.call(ctx, "getAlbum", "id", id)
			if err != nil {
				return nil, err
			}
			if r.R.Album == nil {
				return nil, ampError{Code: "music_not_found", Msg: "Nicht gefunden"}
			}
			h := s.album(*r.R.Album)
			p.Head, p.Items = &h, s.songs(r.R.Album.Song)
			if len(p.Items) > 0 {
				p.Head.Format = commonFormat(p.Items)
			}
		case "playlist":
			r, err := s.call(ctx, "getPlaylist", "id", id)
			if err != nil {
				return nil, err
			}
			if r.R.Playlist == nil {
				return nil, ampError{Code: "music_not_found", Msg: "Nicht gefunden"}
			}
			h := s.playlist(*r.R.Playlist)
			p.Head, p.Items = &h, s.songs(r.R.Playlist.Entry)
		case "artist":
			r, err := s.call(ctx, "getArtist", "id", id)
			if err != nil {
				return nil, err
			}
			if r.R.Artist == nil {
				return nil, ampError{Code: "music_not_found", Msg: "Nicht gefunden"}
			}
			h := s.artist(*r.R.Artist)
			al := s.albums(r.R.Artist.Album)
			sort.SliceStable(al, func(i, j int) bool { return al[i].Year > al[j].Year })
			h.Count = len(al)
			p.Head = &h
			if len(al) > 0 {
				p.Sections = []MusicSection{{Key: "albums", Items: al}}
			}
		}
		p.Total = len(p.Items)
	case "folder":
		return nil, badRequest("view")
	default:
		return nil, badRequest("view")
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Subsonic) Tracks(ctx context.Context, kind, id string) ([]MusicItem, error) {
	switch kind {
	case "album", "playlist":
		pg, err := s.Browse(ctx, BrowseReq{View: kind, ID: id})
		if err != nil {
			return nil, err
		}
		return pg.Items, nil
	case "artist":
		pg, err := s.Browse(ctx, BrowseReq{View: "artist", ID: id})
		if err != nil {
			return nil, err
		}
		var albums []MusicItem
		for _, sec := range pg.Sections {
			albums = append(albums, sec.Items...)
		}
		sort.SliceStable(albums, func(i, j int) bool { return albums[i].Year < albums[j].Year })
		if len(albums) > 60 {
			albums = albums[:60]
		}
		res := make([][]MusicItem, len(albums))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for i, a := range albums {
			wg.Add(1)
			go func(i int, aid string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if p, err := s.Browse(ctx, BrowseReq{View: "album", ID: aid}); err == nil {
					res[i] = p.Items
				}
			}(i, a.ID)
		}
		wg.Wait()
		var out []MusicItem
		for _, r := range res {
			out = append(out, r...)
		}
		return out, nil
	case "track":
		ids := strings.Split(id, ",")
		if len(ids) > 200 {
			ids = ids[:200]
		}
		res := make([]*MusicItem, len(ids))
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, x := range ids {
			raw, ok := decID(x)
			if !ok {
				return nil, badRequest("id")
			}
			wg.Add(1)
			go func(i int, raw string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if r, err := s.call(ctx, "getSong", "id", raw); err == nil && r.R.Song != nil {
					t := s.song(*r.R.Song)
					res[i] = &t
				}
			}(i, raw)
		}
		wg.Wait()
		var out []MusicItem
		for _, t := range res {
			if t != nil {
				out = append(out, *t)
			}
		}
		return out, nil
	}
	return nil, badRequest("kind")
}

// ---- Stream ----

func (s *Subsonic) extensions(ctx context.Context) map[string]bool {
	s.mu.Lock()
	if s.extLoaded {
		e := s.ext
		s.mu.Unlock()
		return e
	}
	s.mu.Unlock()
	e := ssExtensions(ctx, s.client, s.base)
	s.mu.Lock()
	s.ext, s.extLoaded = e, true
	s.mu.Unlock()
	return e
}

// sa30Profile: was der SA30 direkt abspielt (OpenSubsonic transcoding, Werte wie in SA30_MUSIC_DIRECT/MAX_RATE).
func (s *Subsonic) sa30Profile() []byte {
	type lim struct {
		Name       string   `json:"name"`
		Comparison string   `json:"comparison"`
		Values     []string `json:"values"`
		Required   bool     `json:"required"`
	}
	type cp struct {
		Type        string `json:"type"`
		Name        string `json:"name"`
		Limitations []lim  `json:"limitations"`
	}
	type dp struct {
		Containers       []string `json:"containers"`
		AudioCodecs      []string `json:"audioCodecs"`
		Protocols        []string `json:"protocols"`
		MaxAudioChannels int      `json:"maxAudioChannels"`
	}
	type tp struct {
		Container        string `json:"container"`
		AudioCodec       string `json:"audioCodec"`
		Protocol         string `json:"protocol"`
		MaxAudioChannels int    `json:"maxAudioChannels"`
	}
	var direct []dp
	add := func(fam string, containers, codecs []string) {
		if s.caps.direct[fam] {
			direct = append(direct, dp{containers, codecs, []string{"http"}, 2})
		}
	}
	add("flac", []string{"flac"}, []string{"flac"})
	add("mp3", []string{"mp3"}, []string{"mp3"})
	add("aac", []string{"m4a", "mp4", "aac"}, []string{"aac"})
	add("alac", []string{"m4a", "mp4"}, []string{"alac"})
	add("wav", []string{"wav"}, []string{"pcm", "wav"})
	add("aiff", []string{"aiff", "aif"}, []string{"pcm"})
	for f := range s.caps.direct { // weitere Formate aus SA30_MUSIC_DIRECT (z. B. ogg)
		switch f {
		case "ogg":
			direct = append(direct, dp{[]string{"ogg", "oga"}, []string{"vorbis"}, []string{"http"}, 2})
		case "opus":
			direct = append(direct, dp{[]string{"opus", "ogg"}, []string{"opus"}, []string{"http"}, 2})
		}
	}
	rate, bits := strconv.Itoa(s.caps.maxRate), "24"
	hires := []lim{{"audioSamplerate", "LessThanEqual", []string{rate}, true}, {"audioBitdepth", "LessThanEqual", []string{bits}, true}}
	var codec []cp
	for _, c := range []string{"flac", "alac", "pcm"} {
		codec = append(codec, cp{"AudioCodec", c, hires})
	}
	body, _ := json.Marshal(map[string]any{
		"name": "SA30 Remote", "platform": "Arcam SA30 (UPnP)",
		"directPlayProfiles":  direct,
		"transcodingProfiles": []tp{{"flac", "flac", "http", 2}, {"mp3", "mp3", "http", 2}},
		"codecProfiles":       codec,
	})
	return body
}

var mimeByCodec2 = map[string]string{"flac": "audio/flac", "mp3": "audio/mpeg", "aac": "audio/mp4", "alac": "audio/mp4",
	"pcm": "audio/wav", "wav": "audio/wav", "vorbis": "audio/ogg", "opus": "audio/ogg"}

func (s *Subsonic) url(endpoint string, kv ...string) string {
	return s.stream + "/rest/" + endpoint + ".view?" + s.params(kv...).Encode()
}

func (s *Subsonic) Stream(t MusicItem) Stream {
	id, _ := decID(t.ID)
	st := s.fallbackStream(t, id)
	if t.Cover != "" {
		if cid, ok := decID(t.Cover); ok {
			st.ArtURL = s.url("getCoverArt", "id", cid, "size", "600")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if !s.extensions(ctx)["transcoding"] {
		return st
	}
	r, err := ssCall(ctx, s.client, s.base, "getTranscodeDecision", s.params("mediaId", id, "mediaType", "song"), s.sa30Profile())
	if err != nil || r.R.TranscodeDecision == nil {
		if err != nil {
			s.setErr("Formatentscheidung: " + err.Error())
		}
		return st
	}
	d := r.R.TranscodeDecision
	switch {
	case d.CanDirectPlay:
		st.URL, st.Transcoded, st.Note = s.url("stream", "id", id, "format", "raw"), false, ""
		if t.Media != nil {
			if m := mimeByContainer[streamExt(t.Media)]; m != "" {
				st.Mime = m
			}
		}
	case d.CanTranscode && d.TranscodeParams != "" && d.TranscodeStream != nil:
		ts := d.TranscodeStream
		st.URL = s.url("getTranscodeStream", "mediaId", id, "mediaType", "song", "transcodeParams", d.TranscodeParams)
		st.Transcoded = true
		st.Mime = mimeByCodec2[strings.ToLower(ts.Codec)]
		if st.Mime == "" {
			st.Mime = mimeByContainer[strings.ToLower(ts.Container)]
		}
		if st.Mime == "" {
			st.Mime = "audio/flac"
		}
		from := ""
		if src := d.SourceStream; src != nil {
			from = strings.ToUpper(src.Codec)
			if src.AudioSamplerate > 0 && (ts.AudioSamplerate != src.AudioSamplerate) {
				from += " " + khz(src.AudioSamplerate)
			}
		}
		st.Note = strings.TrimSpace(from + " → " + strings.ToUpper(ts.Codec))
		if ts.AudioSamplerate > 0 && d.SourceStream != nil && ts.AudioSamplerate != d.SourceStream.AudioSamplerate {
			st.Note += " " + khz(ts.AudioSamplerate)
		} else if ts.AudioBitrate > 0 && !strings.EqualFold(ts.Codec, "flac") {
			st.Note += fmt.Sprintf(" %d", ts.AudioBitrate/1000)
		}
	default:
		if d.ErrorReason != "" {
			s.setErr("Formatentscheidung: " + d.ErrorReason)
		}
		return st
	}
	s.mu.Lock()
	s.lastNote = map[bool]string{true: "umgewandelt: " + st.Note, false: "direkt"}[st.Transcoded]
	s.mu.Unlock()
	return st
}

// fallbackStream: eigene Regel ohne Formatentscheidung des Servers. Umwandeln nach MP3 320 (gibt es auf jedem
// Subsonic-Server, FLAC als Ziel nur, wenn der Server es eingerichtet hat).
func (s *Subsonic) fallbackStream(t MusicItem, id string) Stream {
	st := Stream{URL: s.url("stream", "id", id, "format", "raw"), Mime: "audio/flac"}
	if t.Media != nil {
		if m := mimeByContainer[streamExt(t.Media)]; m != "" {
			st.Mime = m
		}
	}
	if tr, _ := s.caps.needsTranscode(t.Media); tr {
		st.URL = s.url("stream", "id", id, "format", "mp3", "maxBitRate", "320")
		st.Mime, st.Transcoded = "audio/mpeg", true
		st.Note = strings.TrimSpace(strings.ToUpper(codecFamily(t.Media)) + " → MP3 320")
	}
	return st
}

func (s *Subsonic) Cover(ctx context.Context, id string, size int) (*http.Response, error) {
	raw, ok := decID(id)
	if !ok {
		return nil, badRequest("id")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+"/rest/getCoverArt.view?"+s.params("id", raw, "size", strconv.Itoa(size)).Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (s *Subsonic) Diag(ctx context.Context) string {
	status := "erreichbar"
	if r, err := s.call(ctx, "ping"); err != nil {
		status = "Fehler: " + err.Error()
	} else if r.R.ServerVersion != "" {
		status = fmt.Sprintf("%s %s, API %s", productName(r.R.Type), r.R.ServerVersion, r.R.Version)
	}
	ext := s.extensions(ctx)
	var names []string
	for _, k := range []string{"apiKeyAuthentication", "transcoding", "transcodeOffset"} {
		if ext[k] {
			names = append(names, k)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := s.stream
	if stream == s.base {
		stream = "wie Server"
	}
	last, note := s.lastErr, s.lastNote
	if last == "" {
		last = "–"
	}
	if note == "" {
		note = "–"
	}
	auth := map[string]string{"apikey": "API-Schlüssel", "user": "Token + Salz (aus Passwort)"}[s.auth]
	return s.Redact(fmt.Sprintf("%s %s (%s)\n  Zugang: %s, Benutzer: %s\n  OpenSubsonic: %s\n  Adresse für den SA30: %s\n  Letzte Formatentscheidung: %s\n  Letzter Fehler: %s",
		s.product, s.base, status, auth, s.user, strings.Join(names, ", "), stream, note, last))
}
