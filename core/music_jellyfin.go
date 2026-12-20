package core

// Jellyfin als Musikquelle (REST-API ab Jellyfin 10.9). Zwei Zugangsarten:
//   - user: Anmeldung in der App mit Benutzername und Passwort (AuthenticateByName). Gespeichert wird nur das Token,
//     es hat die Rechte dieses Benutzers und ist an die Geräte-ID dieser Installation gebunden.
//   - apikey: API-Schlüssel (Dashboard → API-Schlüssel, Administratorrechte). Er gehört zu keinem Benutzer: die
//     Bibliothek wird aus Sicht von UserName gelesen (sonst des ersten Administrators).

import (
	"context"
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

type Jellyfin struct {
	base     string // für die API (Server)
	stream   string // für den SA30 (Standard = base)
	key      string // Token oder API-Schlüssel
	auth     string // user | apikey
	userName string
	device   string
	caps     musicCaps
	client   *http.Client

	mu       sync.Mutex
	userID   string
	userShow string
	server   string // Name + Version
	lastErr  string
	albumWay string // welche Abfrage zuletzt Albumtitel geliefert hat (Diagnose)
}

func newJellyfin(c MusicConfig, caps musicCaps, device string) *Jellyfin {
	base := strings.TrimRight(c.URL, "/")
	stream := strings.TrimRight(c.StreamURL, "/")
	if stream == "" {
		stream = base
	}
	return &Jellyfin{base: base, stream: stream, key: c.Token, auth: c.Auth, userName: c.UserName, device: device, caps: caps,
		userID: c.UserID, userShow: c.UserName, client: &http.Client{Timeout: 12 * time.Second}}
}

func jfAuthHeader(device, token string) string {
	h := fmt.Sprintf(`MediaBrowser Client="SA30 Remote", Device="SA30 Remote", DeviceId="%s", Version="%s"`, device, Version)
	if token != "" {
		h += fmt.Sprintf(`, Token="%s"`, token)
	}
	return h
}

var jfClient = &http.Client{Timeout: 10 * time.Second}

// jellyfinProbe prüft ohne Anmeldung, ob unter der Adresse ein Jellyfin-Server antwortet. Ohne Schema werden
// https und http probiert. Fehler „Name nicht gefunden“ enthalten den Hinweis auf SA30_DNS.
func jellyfinProbe(ctx context.Context, raw string) (ServerInfo, error) {
	cands, err := normalizeServerURL(raw)
	if err != nil {
		return ServerInfo{}, err
	}
	var first error
	for _, u := range cands {
		info, err := jellyfinProbeOne(ctx, u)
		if err == nil {
			return info, nil
		}
		if first == nil {
			first = err
		}
	}
	return ServerInfo{}, first
}

func jellyfinProbeOne(ctx context.Context, u string) (ServerInfo, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u+"/System/Info/Public", nil)
	if err != nil {
		return ServerInfo{}, ampError{Code: "music_bad_url", Msg: "Ungültige Adresse", Detail: u}
	}
	req.Header.Set("User-Agent", ua)
	resp, err := jfClient.Do(req)
	if err != nil {
		return ServerInfo{}, classifyNetErr("Jellyfin", u, err)
	}
	defer resp.Body.Close()
	var info struct{ ServerName, Version, LocalAddress, ProductName, Id string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info) != nil || info.Version == "" || info.Id == "" {
		return ServerInfo{}, ampError{Code: "music_not_jellyfin", Msg: fmt.Sprintf("Unter %s antwortet kein Jellyfin-Server", u), Detail: u}
	}
	return ServerInfo{Kind: "jellyfin", KindName: "Jellyfin", Name: info.ServerName, Version: info.Version, LocalAddress: strings.TrimRight(info.LocalAddress, "/"),
		URL: u, Auth: []string{"user", "apikey"}}, nil
}

// jellyfinLogin: Anmeldung mit Benutzername und Passwort (Token) oder Prüfung eines API-Schlüssels.
func jellyfinLogin(ctx context.Context, u string, in SetupInput, device string) (MusicConfig, error) {
	c := MusicConfig{Kind: "jellyfin", URL: u, Auth: in.Auth}
	if in.Auth == "apikey" {
		c.Token, c.UserName = strings.TrimSpace(in.APIKey), strings.TrimSpace(in.User)
		if c.Token == "" {
			return c, ampError{Code: "music_login_needed", Msg: "API-Schlüssel fehlt"}
		}
		j := newJellyfin(c, musicCaps{}, device)
		id, err := j.user(ctx)
		if err != nil {
			return c, err
		}
		j.mu.Lock()
		c.UserID, c.UserName = id, j.userShow
		j.mu.Unlock()
		return c, nil
	}
	if strings.TrimSpace(in.Username) == "" {
		return c, ampError{Code: "music_login_needed", Msg: "Benutzername fehlt"}
	}
	body, _ := json.Marshal(map[string]string{"Username": strings.TrimSpace(in.Username), "Pw": in.Password})
	req, err := http.NewRequestWithContext(ctx, "POST", u+"/Users/AuthenticateByName", strings.NewReader(string(body)))
	if err != nil {
		return c, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", jfAuthHeader(device, ""))
	req.Header.Set("User-Agent", ua)
	resp, err := jfClient.Do(req)
	if err != nil {
		return c, classifyNetErr("Jellyfin", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return c, ampError{Code: "music_login", Msg: "Benutzername oder Passwort falsch"}
	}
	var r struct {
		AccessToken string
		User        struct{ Id, Name string }
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r) != nil || r.AccessToken == "" {
		return c, ampError{Code: "music_error", Msg: fmt.Sprintf("Anmeldung bei Jellyfin fehlgeschlagen (HTTP %d)", resp.StatusCode), Detail: fmt.Sprint(resp.StatusCode)}
	}
	c.Token, c.UserID, c.UserName = r.AccessToken, r.User.Id, r.User.Name
	return c, nil
}

// jellyfinLogout zieht ein Benutzer-Token zurück (API-Schlüssel bleiben, die verwaltet man im Dashboard).
func jellyfinLogout(ctx context.Context, c MusicConfig, device string) {
	if c.Auth != "user" || c.Token == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.URL, "/")+"/Sessions/Logout", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", jfAuthHeader(device, c.Token))
	req.Header.Set("User-Agent", ua)
	if resp, err := jfClient.Do(req); err == nil {
		resp.Body.Close()
	}
}

func (j *Jellyfin) Kind() string            { return "jellyfin" }
func (j *Jellyfin) Features() MusicFeatures { return fullFeatures }
func (j *Jellyfin) Name() string            { return "Jellyfin" }

func (j *Jellyfin) Redact(s string) string {
	if j.key == "" {
		return s
	}
	return strings.ReplaceAll(s, j.key, "***")
}

func (j *Jellyfin) request(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	u := j.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", jfAuthHeader(j.device, j.key))
	req.Header.Set("X-Emby-Token", j.key) // ältere Server
	req.Header.Set("User-Agent", ua)
	resp, err := j.client.Do(req)
	if err != nil {
		e := classifyNetErr("Jellyfin", j.base, err)
		e.Msg, e.Detail = j.Redact(e.Msg), j.Redact(e.Detail)
		j.setErr(e.Msg)
		return nil, e
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		resp.Body.Close()
		msg := "Jellyfin lehnt den Zugang ab. Unter Einstellungen → Musikserver neu anmelden."
		if j.auth == "apikey" {
			msg = "Jellyfin lehnt den API-Schlüssel ab"
		}
		e := ampError{Code: "music_auth", Msg: msg, Detail: fmt.Sprint(resp.StatusCode)}
		j.setErr(e.Msg)
		return nil, e
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		e := ampError{Code: "music_error", Msg: fmt.Sprintf("Jellyfin-Fehler %d bei %s", resp.StatusCode, path), Detail: fmt.Sprintf("%d %s", resp.StatusCode, path)}
		j.setErr(e.Msg)
		return nil, e
	}
	return resp, nil
}

func (j *Jellyfin) setErr(s string) {
	j.mu.Lock()
	j.lastErr = time.Now().Format("15:04:05") + " " + s
	j.mu.Unlock()
}

func (j *Jellyfin) getJSON(ctx context.Context, path string, q url.Values, v any) error {
	resp, err := j.request(ctx, path, q)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(v); err != nil {
		return ampError{Code: "music_error", Msg: "Antwort von Jellyfin nicht lesbar: " + err.Error(), Detail: err.Error()}
	}
	return nil
}

// user ermittelt (einmal) den Benutzer, aus dessen Sicht die Bibliothek gelesen wird.
func (j *Jellyfin) user(ctx context.Context) (string, error) {
	j.mu.Lock()
	id := j.userID
	j.mu.Unlock()
	if id != "" {
		return id, nil
	}
	var users []struct {
		Id, Name string
		Policy   struct{ IsAdministrator, IsDisabled bool }
	}
	if err := j.getJSON(ctx, "/Users", nil, &users); err != nil {
		return "", err
	}
	pick := -1
	for i, u := range users {
		if u.Policy.IsDisabled {
			continue
		}
		if j.userName != "" {
			if strings.EqualFold(u.Name, j.userName) {
				pick = i
				break
			}
			continue
		}
		if pick < 0 || (u.Policy.IsAdministrator && !users[pick].Policy.IsAdministrator) {
			pick = i
		}
	}
	if pick < 0 {
		msg := "Kein Jellyfin-Benutzer gefunden"
		if j.userName != "" {
			msg = fmt.Sprintf("Jellyfin-Benutzer „%s“ nicht gefunden (SA30_JELLYFIN_USER)", j.userName)
		}
		j.setErr(msg)
		return "", ampError{Code: "music_user", Msg: msg, Detail: j.userName}
	}
	j.mu.Lock()
	j.userID, j.userShow = users[pick].Id, users[pick].Name
	j.mu.Unlock()
	return users[pick].Id, nil
}

type jfRef struct{ Id, Name string }

type jfItem struct {
	Id, Name, Type, Album, AlbumId, AlbumArtist string
	AlbumArtists, ArtistItems                   []jfRef
	ProductionYear                              int
	IndexNumber, ParentIndexNumber              int
	RunTimeTicks                                int64
	ChildCount, SongCount, AlbumCount           int
	ImageTags                                   map[string]string
	AlbumPrimaryImageTag                        string
	UserData                                    *struct{ IsFavorite bool }
	Container                                   string
	MediaSources                                []struct {
		Container    string
		Size         int64
		Bitrate      int
		MediaStreams []struct {
			Type, Codec                    string
			SampleRate, BitDepth, Channels int
			BitRate                        int
		}
	}
}

type jfResult struct {
	Items            []jfItem
	TotalRecordCount int
}

const jfFields = "ChildCount,ItemCounts,MediaSources,ParentId"

func (j *Jellyfin) convert(it jfItem) MusicItem {
	m := MusicItem{ID: it.Id, Title: it.Name, Year: it.ProductionYear, Album: it.Album, AlbumID: it.AlbumId}
	if it.UserData != nil {
		m.Fav = it.UserData.IsFavorite
	}
	if it.ImageTags["Primary"] != "" {
		m.Cover = it.Id
	}
	artist := func() {
		switch {
		case len(it.AlbumArtists) > 0:
			m.Artist, m.ArtistID = it.AlbumArtists[0].Name, it.AlbumArtists[0].Id
		case it.AlbumArtist != "":
			m.Artist = it.AlbumArtist
		case len(it.ArtistItems) > 0:
			m.Artist, m.ArtistID = it.ArtistItems[0].Name, it.ArtistItems[0].Id
		}
	}
	switch it.Type {
	case "MusicAlbum":
		m.Type = "album"
		artist()
		m.Count = it.ChildCount
		if m.Count == 0 {
			m.Count = it.SongCount
		}
	case "MusicArtist":
		m.Type = "artist"
		m.Count = it.AlbumCount
	case "Playlist":
		m.Type = "playlist"
		m.Count = it.ChildCount
	default:
		m.Type = "track"
		// beim Titel zählt der Interpret des Titels (Sampler), nicht der des Albums
		if len(it.ArtistItems) > 0 {
			names := make([]string, 0, len(it.ArtistItems))
			for _, a := range it.ArtistItems {
				names = append(names, a.Name)
			}
			m.Artist, m.ArtistID = strings.Join(names, ", "), it.ArtistItems[0].Id
		} else {
			artist()
		}
		m.No, m.Disc = it.IndexNumber, it.ParentIndexNumber
		if m.Cover == "" && it.AlbumPrimaryImageTag != "" && it.AlbumId != "" {
			m.Cover = it.AlbumId
		}
		m.Duration = float64(it.RunTimeTicks) / 1e7
		mi := &MediaInfo{Container: strings.ToLower(it.Container)}
		if len(it.MediaSources) > 0 {
			src := it.MediaSources[0]
			if src.Container != "" {
				mi.Container = strings.ToLower(src.Container)
			}
			mi.Size, mi.Bitrate = src.Size, src.Bitrate
			for _, s := range src.MediaStreams {
				if s.Type == "Audio" {
					mi.Codec, mi.Rate, mi.Bits, mi.Channels = strings.ToLower(s.Codec), s.SampleRate, s.BitDepth, s.Channels
					if s.BitRate > 0 {
						mi.Bitrate = s.BitRate
					}
					break
				}
			}
		}
		m.Media = mi
		m.Format = formatName(mi)
	}
	return m
}

func (j *Jellyfin) items(ctx context.Context, path string, q url.Values) ([]MusicItem, int, error) {
	var r jfResult
	if err := j.getJSON(ctx, path, q, &r); err != nil {
		return nil, 0, err
	}
	out := make([]MusicItem, 0, len(r.Items))
	for _, it := range r.Items {
		out = append(out, j.convert(it))
	}
	total := r.TotalRecordCount
	if total < len(out) {
		total = len(out)
	}
	return out, total, nil
}

func (j *Jellyfin) query(uid string, kv ...string) url.Values {
	q := url.Values{"userId": {uid}, "Recursive": {"true"}, "Fields": {jfFields}, "EnableImageTypes": {"Primary"},
		"ImageTypeLimit": {"1"}, "EnableTotalRecordCount": {"true"}}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			q.Del(kv[i])
		} else {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q
}

var albumSorts = map[string][2]string{
	"name":   {"SortName", "Ascending"},
	"added":  {"DateCreated,SortName", "Descending"},
	"artist": {"AlbumArtist,ProductionYear,SortName", "Ascending"},
	"year":   {"ProductionYear,SortName", "Descending"},
	"random": {"Random", "Ascending"},
}

func (j *Jellyfin) albums(ctx context.Context, uid, sort string, start, limit int, kv ...string) ([]MusicItem, int, error) {
	s, ok := albumSorts[sort]
	if !ok {
		s = albumSorts["name"]
	}
	q := j.query(uid, append([]string{"IncludeItemTypes", "MusicAlbum", "SortBy", s[0], "SortOrder", s[1],
		"StartIndex", strconv.Itoa(start), "Limit", strconv.Itoa(limit)}, kv...)...)
	return j.items(ctx, "/Items", q)
}

func (j *Jellyfin) Browse(ctx context.Context, r BrowseReq) (*MusicPage, error) {
	uid, err := j.user(ctx)
	if err != nil {
		return nil, err
	}
	if r.Limit <= 0 || r.Limit > 200 {
		r.Limit = 60
	}
	p := &MusicPage{}
	switch r.View {
	case "home":
		type sec struct {
			key, sort, more string
			kv              []string
		}
		secs := []sec{{"latest", "added", "albums:added", nil}, {"favorites", "name", "", []string{"Filters", "IsFavorite"}},
			{"random", "random", "", nil}}
		res := make([][]MusicItem, len(secs)+1)
		errs := make([]error, len(secs)+1)
		var wg sync.WaitGroup
		for i, s := range secs {
			wg.Add(1)
			go func(i int, s sec) {
				defer wg.Done()
				res[i], _, errs[i] = j.albums(ctx, uid, s.sort, 0, 18, s.kv...)
			}(i, s)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[len(secs)], _, errs[len(secs)] = j.playlists(ctx, uid, 0, 18)
		}()
		wg.Wait()
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		for i, s := range secs {
			if len(res[i]) > 0 {
				p.Sections = append(p.Sections, MusicSection{Key: s.key, Items: res[i], More: s.more})
			}
		}
		if pl := res[len(secs)]; len(pl) > 0 {
			p.Sections = append(p.Sections, MusicSection{Key: "playlists", Items: pl, More: "playlists"})
		}
	case "albums":
		p.Items, p.Total, err = j.albums(ctx, uid, r.Sort, r.Start, r.Limit)
	case "artists":
		q := j.query(uid, "SortBy", "SortName", "SortOrder", "Ascending", "StartIndex", strconv.Itoa(r.Start), "Limit", strconv.Itoa(r.Limit))
		p.Items, p.Total, err = j.items(ctx, "/Artists/AlbumArtists", q)
	case "playlists":
		p.Items, p.Total, err = j.playlists(ctx, uid, r.Start, r.Limit)
	case "search":
		if strings.TrimSpace(r.Q) == "" {
			return p, nil
		}
		keys := []string{"artists", "albums", "tracks"}
		res := make([][]MusicItem, 3)
		errs := make([]error, 3)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			res[0], _, errs[0] = j.items(ctx, "/Artists", j.query(uid, "searchTerm", r.Q, "Limit", "12"))
		}()
		go func() {
			defer wg.Done()
			res[1], _, errs[1] = j.items(ctx, "/Items", j.query(uid, "searchTerm", r.Q, "IncludeItemTypes", "MusicAlbum", "Limit", "24"))
		}()
		go func() {
			defer wg.Done()
			res[2], _, errs[2] = j.items(ctx, "/Items", j.query(uid, "searchTerm", r.Q, "IncludeItemTypes", "Audio", "Limit", "50"))
		}()
		wg.Wait()
		for i, k := range keys {
			if errs[i] != nil {
				return nil, errs[i]
			}
			if len(res[i]) > 0 {
				p.Sections = append(p.Sections, MusicSection{Key: k, Items: res[i]})
				p.Total += len(res[i])
			}
		}
	case "album", "playlist", "artist":
		if !validMusicID(r.ID) {
			return nil, badRequest("id")
		}
		head, err := j.item(ctx, uid, r.ID)
		if err != nil {
			return nil, err
		}
		p.Head = &head
		switch r.View {
		case "artist":
			own, _, err := j.albums(ctx, uid, "year", 0, 200, "AlbumArtistIds", r.ID)
			if err != nil {
				return nil, err
			}
			if len(own) > 0 {
				p.Sections = append(p.Sections, MusicSection{Key: "albums", Items: own})
			}
			// Alben, auf denen der Interpret nur mitwirkt (Sampler, Gastauftritte)
			if more, _, err := j.albums(ctx, uid, "year", 0, 100, "ArtistIds", r.ID); err == nil {
				seen := map[string]bool{}
				for _, a := range own {
					seen[a.ID] = true
				}
				var extra []MusicItem
				for _, a := range more {
					if !seen[a.ID] {
						extra = append(extra, a)
					}
				}
				if len(extra) > 0 {
					p.Sections = append(p.Sections, MusicSection{Key: "appears", Items: extra})
				}
			}
			p.Head.Count = len(own)
		default:
			p.Items, err = j.Tracks(ctx, r.View, r.ID)
			if err != nil {
				return nil, err
			}
			p.Total = len(p.Items)
			if p.Head.Type == "album" && len(p.Items) > 0 {
				p.Head.Format = commonFormat(p.Items)
			}
		}
	default:
		return nil, badRequest("view")
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// commonFormat: Format des Albums, wenn alle Titel gleich sind (sonst leer).
func commonFormat(ts []MusicItem) string {
	f := ts[0].Format
	for _, t := range ts {
		if t.Format != f {
			return ""
		}
	}
	return f
}

func (j *Jellyfin) playlists(ctx context.Context, uid string, start, limit int) ([]MusicItem, int, error) {
	q := j.query(uid, "IncludeItemTypes", "Playlist", "MediaTypes", "Audio", "SortBy", "SortName", "SortOrder", "Ascending",
		"StartIndex", strconv.Itoa(start), "Limit", strconv.Itoa(limit))
	return j.items(ctx, "/Items", q)
}

func (j *Jellyfin) item(ctx context.Context, uid, id string) (MusicItem, error) {
	list, _, err := j.items(ctx, "/Items", j.query(uid, "Ids", id, "Recursive", ""))
	if err != nil {
		return MusicItem{}, err
	}
	if len(list) == 0 {
		return MusicItem{}, ampError{Code: "music_not_found", Msg: "Nicht gefunden", Detail: id}
	}
	return list[0], nil
}

func (j *Jellyfin) Tracks(ctx context.Context, kind, id string) ([]MusicItem, error) {
	uid, err := j.user(ctx)
	if err != nil {
		return nil, err
	}
	ids := strings.Split(id, ",")
	for _, x := range ids {
		if !validMusicID(x) {
			return nil, badRequest("id")
		}
	}
	var list []MusicItem
	switch kind {
	case "album":
		list, err = j.albumTracks(ctx, uid, id)
	case "playlist":
		// Reihenfolge der Playlist, keine Sortierung
		list, _, err = j.items(ctx, "/Playlists/"+id+"/Items", j.query(uid, "Recursive", "", "Limit", "2000"))
	case "artist":
		list, _, err = j.items(ctx, "/Items", j.query(uid, "ArtistIds", id, "IncludeItemTypes", "Audio",
			"SortBy", "ProductionYear,Album,ParentIndexNumber,IndexNumber", "SortOrder", "Ascending", "Limit", "2000"))
	case "track":
		var got []MusicItem
		got, _, err = j.items(ctx, "/Items", j.query(uid, "Ids", id, "Recursive", ""))
		byID := map[string]MusicItem{}
		for _, t := range got {
			byID[t.ID] = t
		}
		for _, x := range ids { // Reihenfolge wie angefragt
			if t, ok := byID[x]; ok {
				list = append(list, t)
			}
		}
	default:
		return nil, badRequest("kind")
	}
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, t := range list {
		if t.Type == "track" { // Playlists können auch Videos enthalten
			out = append(out, t)
		}
	}
	return out, nil
}

// albumTracks: Titel eines Albums. Zuerst wie die Jellyfin-Weboberfläche (direkte Kinder, ohne Recursive),
// dann rekursiv, dann über AlbumIds. Grund: Beim Nutzer kamen Alben mit 0 Titeln (rekursive Abfrage über die
// Ahnen-Tabelle liefert je nach Version/Datenbankstand nichts). Der erfolgreiche Weg steht in der Diagnose.
func (j *Jellyfin) albumTracks(ctx context.Context, uid, id string) ([]MusicItem, error) {
	sort := []string{"SortBy", "ParentIndexNumber,IndexNumber,SortName", "SortOrder", "Ascending"}
	ways := []struct {
		name string
		kv   []string
	}{
		{"ParentId", []string{"ParentId", id, "Recursive", ""}},
		{"ParentId+Recursive", []string{"ParentId", id, "IncludeItemTypes", "Audio"}},
		{"AlbumIds", []string{"AlbumIds", id, "IncludeItemTypes", "Audio"}},
	}
	tried := []string{}
	for _, w := range ways {
		list, _, err := j.items(ctx, "/Items", j.query(uid, append(w.kv, sort...)...))
		if err != nil {
			return nil, err
		}
		n := 0
		for _, t := range list {
			if t.Type == "track" {
				n++
			}
		}
		tried = append(tried, fmt.Sprintf("%s=%d", w.name, n))
		if n > 0 {
			j.mu.Lock()
			j.albumWay = strings.Join(tried, ", ")
			j.mu.Unlock()
			return list, nil
		}
	}
	j.mu.Lock()
	j.albumWay = strings.Join(tried, ", ") + " (keine Titel gefunden)"
	j.mu.Unlock()
	return nil, nil
}

func (j *Jellyfin) Stream(t MusicItem) Stream {
	// Der SA30 kann keine Kopfzeilen schicken: Schlüssel in der Adresse (ApiKey ab 10.10, api_key für ältere Versionen)
	q := url.Values{"ApiKey": {j.key}, "api_key": {j.key}, "deviceId": {"sa30remote"}}
	s := Stream{}
	ext := streamExt(t.Media)
	if tr, rate := j.caps.needsTranscode(t.Media); tr {
		q.Set("static", "false")
		q.Set("audioCodec", "flac")
		q.Set("container", "flac")
		q.Set("maxAudioBitDepth", "24")
		q.Set("audioChannels", "2") // Mehrkanal/Surround auf Stereo heruntermischen (SA30 = Stereo)
		q.Set("maxAudioChannels", "2")
		if rate > 0 {
			q.Set("audioSampleRate", strconv.Itoa(rate))
		}
		s.URL = j.stream + "/Audio/" + t.ID + "/stream.flac?" + q.Encode()
		s.Mime, s.Transcoded = "audio/flac", true
		from := strings.ToUpper(codecFamily(t.Media))
		if rate > 0 {
			from += " " + khz(t.Media.Rate)
		}
		if t.Media != nil && t.Media.Channels > 2 {
			from += " " + strconv.Itoa(t.Media.Channels) + " Kanäle"
		}
		s.Note = from + " → FLAC"
		if rate > 0 {
			s.Note += " " + khz(rate)
		}
		if t.Media != nil && t.Media.Channels > 2 {
			s.Note += " Stereo"
		}
	} else {
		q.Set("static", "true")
		s.URL = j.stream + "/Audio/" + t.ID + "/stream." + url.PathEscape(ext) + "?" + q.Encode()
		s.Mime = mimeByContainer[ext]
		if s.Mime == "" {
			s.Mime = "audio/flac"
		}
	}
	if t.Cover != "" {
		s.ArtURL = j.stream + "/Items/" + t.Cover + "/Images/Primary?" + url.Values{"maxWidth": {"600"}, "format": {"Jpg"}}.Encode()
	}
	return s
}

func (j *Jellyfin) Cover(ctx context.Context, id string, size int) (*http.Response, error) {
	if !validMusicID(id) {
		return nil, badRequest("id")
	}
	return j.request(ctx, "/Items/"+id+"/Images/Primary", url.Values{"maxWidth": {strconv.Itoa(size)}, "maxHeight": {strconv.Itoa(size)}, "quality": {"88"}})
}

func (j *Jellyfin) Diag(ctx context.Context) string {
	var info struct{ ServerName, Version string }
	way := ""
	status := ""
	if err := j.getJSON(ctx, "/System/Info/Public", nil, &info); err != nil {
		status = "nicht erreichbar: " + err.Error()
	} else {
		status = fmt.Sprintf("%s, Version %s", info.ServerName, info.Version)
		if _, err := j.user(ctx); err != nil {
			status += " | " + err.Error()
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	way = j.albumWay
	if way == "" {
		way = "noch kein Album geöffnet"
	}
	user := j.userShow
	if user == "" {
		user = "–"
	}
	last := j.lastErr
	if last == "" {
		last = "–"
	}
	stream := j.stream
	if stream == j.base {
		stream = "wie Server"
	}
	key := "fehlt!"
	if j.key != "" {
		key = map[string]string{"user": "Benutzer-Token", "apikey": "API-Schlüssel"}[j.auth]
	}
	direct := make([]string, 0, len(j.caps.direct))
	for k := range j.caps.direct {
		direct = append(direct, k)
	}
	sort.Strings(direct)
	return j.Redact(fmt.Sprintf("Jellyfin %s (%s)\n  Zugang: %s, Benutzer: %s\n  Adresse für den SA30: %s\n  Direkt: %s, bis %d Hz, sonst FLAC\n  Albumtitel: %s\n  Letzter Fehler: %s",
		j.base, status, key, user, stream, strings.Join(direct, ","), j.caps.maxRate, way, last))
}
