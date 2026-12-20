package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSubsonicAuth(t *testing.T) {
	q := ssAuth("apikey", "KEY123", "", "")
	if q.Get("apiKey") != "KEY123" || q.Has("u") || q.Has("t") || q.Has("s") {
		t.Errorf("API-Schlüssel darf nicht mit u/t/s kommen: %v", q)
	}
	// Beispiel aus der Subsonic-Doku: Passwort "sesame", Salz "c19b2d" → t = 26719a1196d2a940705a59634eb18eab
	if got := md5hex("sesame" + "c19b2d"); got != "26719a1196d2a940705a59634eb18eab" {
		t.Errorf("md5 = %s", got)
	}
	q = ssAuth("user", "tok", "salt", "musik")
	if q.Get("u") != "musik" || q.Get("t") != "tok" || q.Get("s") != "salt" || q.Has("apiKey") || q.Has("p") {
		t.Errorf("Token-Anmeldung: %v", q)
	}
}

func TestSubsonicIDs(t *testing.T) {
	for _, id := range []string{"al-12", "4f3a9c", "123"} {
		if encID(id) != id {
			t.Errorf("encID(%q) = %q, sollte unverändert bleiben", id, encID(id))
		}
	}
	for _, id := range []string{"/music/a b.flac", "B64-x", "ä"} {
		e := encID(id)
		if !validMusicID(e) {
			t.Errorf("encID(%q) = %q ungültig", id, e)
		}
		if back, ok := decID(e); !ok || back != id {
			t.Errorf("decID(encID(%q)) = %q, %v", id, back, ok)
		}
	}
	var x struct{ ID ssID }
	json.Unmarshal([]byte(`{"ID": 42}`), &x)
	if x.ID != "42" {
		t.Errorf("Zahl als ID: %q", x.ID)
	}
}

func TestSubsonicCodec(t *testing.T) {
	cases := map[string][2]string{"flac": {"flac", "flac"}, "m4a": {"m4a", "aac"}, "ogg": {"ogg", "vorbis"}, "aif": {"aiff", "pcm_s16be"},
		"dsf": {"dsf", "dsd"}, "wav": {"wav", "pcm_s16le"}}
	for suf, want := range cases {
		c, k := ssCodec(suf, "")
		if c != want[0] || k != want[1] {
			t.Errorf("ssCodec(%s) = %s/%s", suf, c, k)
		}
	}
	if _, k := ssCodec("m4a", "audio/alac"); k != "alac" {
		t.Errorf("ALAC nicht erkannt: %s", k)
	}
}

func TestSubsonicProfile(t *testing.T) {
	s := newSubsonic(MusicConfig{URL: "http://x", Auth: "apikey", Token: "k"}, testCaps())
	var p struct {
		DirectPlayProfiles []struct {
			Containers, AudioCodecs, Protocols []string
		}
		TranscodingProfiles []struct{ Container, AudioCodec, Protocol string }
		CodecProfiles       []struct {
			Type, Name  string
			Limitations []struct {
				Name, Comparison string
				Values           []string
				Required         bool
			}
		}
	}
	if err := json.Unmarshal(s.sa30Profile(), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.DirectPlayProfiles) < 5 || p.TranscodingProfiles[0].AudioCodec != "flac" || p.TranscodingProfiles[0].Protocol != "http" {
		t.Errorf("Profil unvollständig: %+v", p)
	}
	found := map[string]bool{}
	for _, dp := range p.DirectPlayProfiles {
		for _, c := range dp.AudioCodecs {
			found[c] = true
		}
	}
	if !found["vorbis"] || !found["opus"] || found["wmav2"] { // seit 2.13.1 OGG/Opus direkt (Formattest am SA30)
		t.Errorf("Direktprofile: %v", found)
	}
	// Grenzwerte, wie Navidrome sie erwartet (Namen und Vergleich aus core/stream/types.go)
	l := p.CodecProfiles[0].Limitations[0]
	if p.CodecProfiles[0].Type != "AudioCodec" || l.Name != "audioSamplerate" || l.Comparison != "LessThanEqual" || l.Values[0] != "384000" {
		t.Errorf("Codec-Profil: %+v", p.CodecProfiles[0])
	}
	// Redact blendet Schlüssel aus
	if r := s.Redact("http://x/rest/stream.view?apiKey=k123"); r != "http://x/rest/stream.view?apiKey=k123" {
		t.Log("kurze Schlüssel (< 4 Zeichen) werden nicht ersetzt:", r)
	}
	s2 := newSubsonic(MusicConfig{URL: "http://x", Auth: "apikey", Token: "geheim42"}, testCaps())
	if strings.Contains(s2.Redact(s2.url("stream", "id", "1")), "geheim42") {
		t.Error("Schlüssel nicht ausgeblendet")
	}
}

const testDIDL = `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">
<container id="0$=Album$3" parentID="0$=Album" childCount="3" restricted="1"><dc:title>Klavier &amp; Mehr</dc:title><upnp:class>object.container.album.musicAlbum</upnp:class>
<upnp:artist>Elias Brandt</upnp:artist><dc:date>2022-01-01</dc:date><upnp:albumArtURI>http://nas:9790/art/3.jpg</upnp:albumArtURI></container>
<item id="0$=Album$3$*t0" parentID="0$=Album$3" restricted="1"><dc:title>Andante</dc:title><upnp:class>object.item.audioItem.musicTrack</upnp:class>
<dc:creator>Elias Brandt</dc:creator><upnp:album>Klavier</upnp:album><upnp:originalTrackNumber>1</upnp:originalTrackNumber>
<res protocolInfo="http-get:*:audio/x-flac:*" duration="0:03:12.000" sampleFrequency="705600" bitsPerSample="24" size="1000">http://nas:9790/t0.flac</res>
<res protocolInfo="http-get:*:audio/mpeg:*" duration="0:03:12.000" sampleFrequency="44100" bitrate="40000">http://nas:9790/t0.mp3</res>
<res protocolInfo="http-get:*:audio/x-flac:*" duration="0:03:12.000" sampleFrequency="176400" bitsPerSample="24">http://nas:9790/t0.176.flac</res>
<res protocolInfo="http-get:*:audio/x-flac:*" duration="0:03:12.000" sampleFrequency="352800" bitsPerSample="24">http://nas:9790/t0.352.flac</res></item>
<item id="img" parentID="x" restricted="1"><dc:title>cover</dc:title><upnp:class>object.item.imageItem.photo</upnp:class><res protocolInfo="http-get:*:image/jpeg:*">http://nas/c.jpg</res></item>
</DIDL-Lite>`

func TestDIDL(t *testing.T) {
	objs, err := parseDIDL(testDIDL)
	if err != nil || len(objs) != 3 {
		t.Fatalf("parseDIDL: %v, %d", err, len(objs))
	}
	d := newDLNA(MusicConfig{URL: "http://nas:9790/desc.xml", Kind: "dlna"}, testCaps())
	items := d.items(objs)
	if len(items) != 2 {
		t.Fatalf("Bild darf nicht als Titel erscheinen: %+v", items)
	}
	al, tr := items[0], items[1]
	if al.Type != "album" || al.Title != "Klavier & Mehr" || al.Artist != "Elias Brandt" || al.Year != 2022 || al.Cover == "" {
		t.Errorf("Album: %+v", al)
	}
	if raw, ok := unb64id(al.ID); !ok || raw != "0$=Album$3" {
		t.Errorf("Objekt-ID: %q %v", raw, ok)
	}
	if tr.Type != "track" || tr.Duration != 192 || tr.No != 1 || tr.Format != "FLAC 24/352.8" {
		t.Errorf("Titel (beste passende Ressource 352,8 kHz erwartet): %+v", tr)
	}
	if r, _ := d.bestRes(objs[1]); r.URL != "http://nas:9790/t0.352.flac" {
		// objs[1] ist der Titel (Container zuerst, dann Items); verlustfrei vor MP3, höchste passende Rate
		t.Errorf("bestRes = %q", r.URL)
	}
	// Nur fremde Fassungen: verlustfreies PCM über der Grenze wird nicht gesendet, DSD/WMA schon (SA30 lehnt selbst ab)
	for _, tc := range []struct {
		res     string
		blocked bool
	}{
		{`<res protocolInfo="http-get:*:audio/x-flac:*" sampleFrequency="768000" bitsPerSample="24">http://nas/a.flac</res>`, true},
		{`<res protocolInfo="http-get:*:audio/wav:*" sampleFrequency="96000" bitsPerSample="32">http://nas/a.wav</res>`, true},
		{`<res protocolInfo="http-get:*:audio/x-flac:*" sampleFrequency="384000" bitsPerSample="24">http://nas/a.flac</res>`, false},
		{`<res protocolInfo="http-get:*:audio/x-dsf:*" sampleFrequency="2822400">http://nas/a.dsf</res>`, false},
		{`<res protocolInfo="http-get:*:audio/x-flac:*" sampleFrequency="96000" bitsPerSample="24" nrAudioChannels="6">http://nas/a.flac</res>`, true},
		{`<res protocolInfo="http-get:*:audio/x-flac:*" sampleFrequency="96000" bitsPerSample="24" nrAudioChannels="2">http://nas/a.flac</res>`, false},
		{`<res protocolInfo="http-get:*:audio/vnd.dolby.dd-raw:*" sampleFrequency="48000" nrAudioChannels="6">http://nas/a.ac3</res>`, true},
		{`<res protocolInfo="http-get:*:audio/eac3:*" sampleFrequency="48000">http://nas/a.ec3</res>`, true},
		{`<res protocolInfo="http-get:*:audio/vnd.dts.hd:*" sampleFrequency="48000">http://nas/a.dts</res>`, true},
		{`<res protocolInfo="http-get:*:audio/mp4:*" sampleFrequency="48000" nrAudioChannels="6">http://nas/a.m4a</res>`, true},
	} {
		o, err := parseDIDL(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="x" parentID="0"><dc:title>x</dc:title><upnp:class>object.item.audioItem.musicTrack</upnp:class>` + tc.res + `</item></DIDL-Lite>`)
		if err != nil || len(o) != 1 {
			t.Fatalf("parseDIDL: %v", err)
		}
		r, _ := d.bestRes(o[0])
		if got := d.blockedRes(r); got != tc.blocked {
			t.Errorf("blockedRes(%s) = %v, erwartet %v", tc.res, got, tc.blocked)
		}
	}
	// Cover nur vom Server selbst
	if _, err := d.Cover(nil, b64id("http://evil.example/x.jpg"), 300); err == nil {
		t.Error("fremde Cover-Adresse angenommen")
	}
	// Adresse für den SA30 umschreiben
	d2 := newDLNA(MusicConfig{URL: "http://172.17.0.5:9790/desc.xml", StreamURL: "http://192.168.1.10:9790"}, testCaps())
	if got := d2.rewrite("http://172.17.0.5:9790/t0.flac?x=1"); got != "http://192.168.1.10:9790/t0.flac?x=1" {
		t.Errorf("rewrite = %s", got)
	}
}

func TestDLNATargets(t *testing.T) {
	got := dlnaTargets([]string{"192.168.20.20", "192.168.20.99", "8.8.8.8", "127.0.0.2", "x"})
	if len(got) != 4+254 || !contains(got, "192.168.20.1") || !contains(got, "127.0.0.2") || contains(got, "8.8.4.4") {
		t.Errorf("dlnaTargets: %d Einträge", len(got))
	}
}

func TestMimeOf(t *testing.T) {
	for proto, want := range map[string]string{"http-get:*:audio/x-flac:DLNA.ORG_PN=FLAC": "flac", "http-get:*:audio/mpeg:*": "mp3",
		"http-get:*:audio/L16;rate=44100;channels=2:*": "wav", "http-get:*:audio/x-dsf:*": "dsf", "http-get:*:audio/mp4:*": "m4a"} {
		if c, _ := mediaOfMime(mimeOf(proto)); c != want {
			t.Errorf("%s → %s, want %s", proto, c, want)
		}
	}
}

func TestSummarizeSink(t *testing.T) {
	s := summarizeSink("http-get:*:audio/flac:*,http-get:*:audio/mpeg:DLNA.ORG_PN=MP3,http-get:*:text/xml:DLNA.ORG_PN=DIDL_S")
	if !strings.Contains(s, "3 Einträge") || !strings.Contains(s, "→ DIDL_S") || !strings.Contains(s, "Playlist-Format: http-get:*:text/xml") {
		t.Errorf("mit DIDL_S:\n%s", s)
	}
	s = summarizeSink("http-get:*:audio/flac:*,http-get:*:audio/mpeg:*")
	if !strings.Contains(s, "keine Playlist-Formate") || strings.Contains(s, "Playlist-Format:") {
		t.Errorf("ohne Playlists:\n%s", s)
	}
}
