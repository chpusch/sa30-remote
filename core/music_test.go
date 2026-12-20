package core

import (
	"crypto/x509"
	"net"
	"net/url"
	"strings"
	"testing"
)

func testCaps() musicCaps {
	return loadMusicCaps() // Standard (ohne SA30_MUSIC_DIRECT/SA30_MUSIC_MAX_RATE)
}

func TestNeedsTranscode(t *testing.T) {
	c := testCaps()
	cases := []struct {
		m    MediaInfo
		tr   bool
		rate int
	}{
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 96000, Bits: 24}, false, 0},
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 192000, Bits: 24}, false, 0},
		// seit 2.17.11 bis 384 kHz direkt (am SA30 getestet), darüber auf das höchste Vielfache derselben Familie
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 352800, Bits: 24}, false, 0},
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 384000, Bits: 24}, false, 0},
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 705600, Bits: 24}, true, 352800},
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 768000, Bits: 24}, true, 384000},
		// DSD im Original lehnt der SA30 ab -> umwandeln (DSD64 meldet Jellyfin als 352,8 kHz)
		{MediaInfo{Container: "dsf", Codec: "dsd_lsbf_planar", Rate: 352800, Bits: 1}, true, 0},
		// Mehrkanal und Dolby/DTS (Atmos steckt in E-AC-3/TrueHD) -> umwandeln in Stereo
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 96000, Bits: 24, Channels: 6}, true, 0},
		{MediaInfo{Container: "flac", Codec: "flac", Rate: 96000, Bits: 24, Channels: 2}, false, 0},
		{MediaInfo{Container: "m4a", Codec: "eac3", Rate: 48000, Channels: 6}, true, 0},
		{MediaInfo{Container: "mkv", Codec: "truehd", Rate: 48000, Bits: 24, Channels: 8}, true, 0},
		{MediaInfo{Container: "dts", Codec: "dts", Rate: 48000, Channels: 6}, true, 0},
		{MediaInfo{Container: "ogg", Codec: "vorbis", Rate: 44100}, false, 0},
		{MediaInfo{Container: "opus", Codec: "opus", Rate: 48000}, false, 0},
		{MediaInfo{Container: "asf", Codec: "wmav2", Rate: 44100}, true, 0},
		{MediaInfo{Container: "mov,mp4,m4a,3gp,3g2,mj2", Codec: "aac", Rate: 44100}, false, 0},
		{MediaInfo{Container: "m4a", Codec: "alac", Rate: 96000, Bits: 24}, false, 0},
		{MediaInfo{Container: "wav", Codec: "pcm_s24le", Rate: 96000, Bits: 24}, false, 0},
		{MediaInfo{Container: "wav", Codec: "pcm_f32le", Rate: 96000, Bits: 32}, true, 0},
		{MediaInfo{Container: "mp3", Codec: "mp3", Rate: 44100}, false, 0},
	}
	for _, tc := range cases {
		tr, rate := c.needsTranscode(&tc.m)
		if tr != tc.tr || rate != tc.rate {
			t.Errorf("%+v: got %v/%d, want %v/%d", tc.m, tr, rate, tc.tr, tc.rate)
		}
	}
}

func TestFormatName(t *testing.T) {
	cases := map[string]MediaInfo{
		"FLAC 24/96":     {Codec: "flac", Rate: 96000, Bits: 24},
		"FLAC 24/352.8":  {Codec: "flac", Rate: 352800, Bits: 24},
		"MP3 320 kbit/s": {Codec: "mp3", Bitrate: 320000},
		"OGG 256 kbit/s": {Codec: "vorbis", Bitrate: 256000},
		"WAV 16/44.1":    {Codec: "pcm_s16le", Container: "wav", Rate: 44100, Bits: 16},
		"AIFF 24/48":     {Codec: "pcm_s24be", Container: "aiff", Rate: 48000, Bits: 24},
	}
	for want, m := range cases {
		if got := formatName(&m); got != want {
			t.Errorf("formatName(%+v) = %q, want %q", m, got, want)
		}
	}
}

func TestStreamExt(t *testing.T) {
	cases := map[string]MediaInfo{
		"m4a":  {Container: "mov,mp4,m4a,3gp,3g2,mj2", Codec: "aac"},
		"flac": {Container: "flac", Codec: "flac"},
		"aac":  {Container: "aac", Codec: "aac"},
		"ogg":  {Container: "ogg", Codec: "vorbis"},
		"wav":  {Container: "wav", Codec: "pcm_s16le"},
	}
	for want, m := range cases {
		if got := streamExt(&m); got != want {
			t.Errorf("streamExt(%+v) = %q, want %q", m, got, want)
		}
	}
}

func TestJellyfinStream(t *testing.T) {
	j := newJellyfin(MusicConfig{Kind: "jellyfin", URL: "https://jf.example/", Token: "secret123", Auth: "user", StreamURL: "http://192.168.1.10:8096"}, testCaps(), "dev1")
	tr := MusicItem{ID: "abc", Type: "track", Title: "A & B", Cover: "alb",
		Media: &MediaInfo{Container: "flac", Codec: "flac", Rate: 96000, Bits: 24}}
	s := j.Stream(tr)
	if s.Transcoded || s.Mime != "audio/flac" || !strings.HasPrefix(s.URL, "http://192.168.1.10:8096/Audio/abc/stream.flac?") ||
		!strings.Contains(s.URL, "static=true") || !strings.Contains(s.URL, "ApiKey=secret123") {
		t.Errorf("direkt: %+v", s)
	}
	if strings.Contains(s.ArtURL, "secret123") {
		t.Errorf("Cover-Adresse enthält den Schlüssel: %s", s.ArtURL)
	}
	tr.Media = &MediaInfo{Container: "asf", Codec: "wmav2", Rate: 44100}
	s = j.Stream(tr)
	if !s.Transcoded || !strings.Contains(s.URL, "stream.flac?") || !strings.Contains(s.URL, "audioCodec=flac") || s.Note != "WMA → FLAC" {
		t.Errorf("umgewandelt: %+v", s)
	}
	if !strings.Contains(s.URL, "audioChannels=2") {
		t.Errorf("Stereo fehlt: %s", s.URL)
	}
	// Dolby Atmos (E-AC-3 5.1) -> FLAC Stereo
	s51 := j.Stream(MusicItem{ID: "atm", Type: "track", Media: &MediaInfo{Container: "m4a", Codec: "eac3", Rate: 48000, Channels: 6}})
	if !s51.Transcoded || !strings.Contains(s51.URL, "audioChannels=2") || s51.Note != "EAC3 6 Kanäle → FLAC Stereo" {
		t.Errorf("Mehrkanal: %+v", s51)
	}
	if r := j.Redact(s.URL); strings.Contains(r, "secret123") {
		t.Errorf("Redact: %s", r)
	}
	d := trackDIDL(tr, s)
	if !strings.Contains(d, "A &amp; B") || !strings.Contains(d, "musicTrack") || strings.Contains(d, "&api_key") {
		t.Errorf("DIDL nicht escaped: %s", d)
	}
}

func TestParseHMS(t *testing.T) {
	for in, want := range map[string]float64{"0:03:12": 192, "1:00:00.500": 3600.5, "00:00:07": 7} {
		if got, ok := parseHMS(in); !ok || got != want {
			t.Errorf("parseHMS(%q) = %v, %v", in, got, ok)
		}
	}
	if _, ok := parseHMS("NOT_IMPLEMENTED"); ok {
		t.Error("NOT_IMPLEMENTED muss ungültig sein")
	}
	if hms(3725.9) != "1:02:05" {
		t.Errorf("hms = %s", hms(3725.9))
	}
	if soapTag(`<u:R><TrackURI>http://x/a?b=1&amp;c=2</TrackURI></u:R>`, "TrackURI") != "http://x/a?b=1&c=2" {
		t.Error("soapTag unescape")
	}
}

func TestValidMusicID(t *testing.T) {
	for _, id := range []string{"../x", "a/b", "", "a?b", strings.Repeat("a", 601)} {
		if validMusicID(id) {
			t.Errorf("%q dürfte nicht gültig sein", id)
		}
	}
	if !validMusicID("9df47ec477b09820583cb778cf65aff8") {
		t.Error("Jellyfin-ID ungültig")
	}
}

func TestNormalizeServerURL(t *testing.T) {
	cases := map[string]string{
		"https://jf.home.example/web/#/home": "https://jf.home.example",
		"jf.home.example":                    "https://jf.home.example",
		"192.168.20.10:8096":                 "http://192.168.20.10:8096",
		"http://192.168.20.10:8096/":         "http://192.168.20.10:8096",
		"https://example.de/jellyfin/web/":   "https://example.de/jellyfin",
	}
	for in, want := range cases {
		got, err := normalizeServerURL(in)
		if err != nil || got[0] != want {
			t.Errorf("normalizeServerURL(%q) = %v, %v; want %s", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://user:pw@host"} {
		if _, err := normalizeServerURL(bad); err == nil {
			t.Errorf("%q müsste ungültig sein", bad)
		}
	}
}

func TestClassifyNetErr(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://jf.home.example/System/Info/Public",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "jf.home.example", IsNotFound: true}}}
	e := classifyNetErr("Jellyfin", "https://jf.home.example", err)
	if e.Code != "music_dns" || e.Detail != "jf.home.example" || !strings.Contains(e.Msg, "IP-Adresse") {
		t.Errorf("DNS: %+v", e)
	}
	e = classifyNetErr("Jellyfin", "https://x", &url.Error{Op: "Get", URL: "https://x", Err: x509.UnknownAuthorityError{}})
	if e.Code != "music_tls" {
		t.Errorf("TLS: %+v", e)
	}
}

func TestScanNets(t *testing.T) {
	for in, want := range map[string]string{"192.168.20.x": "192.168.20.0/24", "192.168.20": "192.168.20.0/24", "10.0.5.57": "10.0.5.0/24",
		"192.168.0.0/22": "192.168.0.0/22"} {
		if n := parseScanNet(in); n == nil || n.String() != want {
			t.Errorf("parseScanNet(%q) = %v, want %s", in, n, want)
		}
	}
	for _, bad := range []string{"8.8.8.8", "192.168.0.0/16", "abc", ""} {
		if n := parseScanNet(bad); n != nil {
			t.Errorf("parseScanNet(%q) = %v, müsste abgelehnt werden", bad, n)
		}
	}
	got := clientNets("172.18.0.1:5555", "192.168.20.57, 172.18.0.5", "")
	if len(got) != 3 || got[1] != "192.168.20.57" {
		t.Errorf("clientNets = %v", got)
	}
	if n := clientNets("8.8.8.8:1", "1.2.3.4"); len(n) != 0 {
		t.Errorf("öffentliche Adressen dürfen nicht durchsucht werden: %v", n)
	}
}
