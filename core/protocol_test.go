package core

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// Echte Antworten des Nutzer-SA30 (Firmware 1.72) aus der Diagnose.
func h(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

func TestFrame(t *testing.T) {
	if got := frame(0x0D, []byte{0xF0}); !bytes.Equal(got, h("21 01 0d 01 f0 0d")) {
		t.Fatalf("frame = % x", got)
	}
}

func TestSplitFrames(t *testing.T) {
	buf := append(h("ff 00"), h("21 01 0d 00 01 10 0d 21 01 59 00 01 00 0d 21 01 59 00 01 00 0d 21 01 37")...)
	frames, rest := splitFrames(buf)
	if len(frames) != 3 {
		t.Fatalf("erwartet 3 Frames (0x59 kommt doppelt), bekommen %d", len(frames))
	}
	if frames[0].Cc != 0x0D || frames[0].Data[0] != 0x10 {
		t.Fatalf("Lautstärke falsch: %+v", frames[0])
	}
	if !bytes.Equal(rest, h("21 01 37")) {
		t.Fatalf("Rest = % x", rest)
	}
	// kaputter Rahmen (kein 0D am Ende) wird übersprungen
	frames, _ = splitFrames(h("21 01 0d 00 01 10 ff 21 01 0e 00 01 01 0d"))
	if len(frames) != 1 || frames[0].Cc != 0x0E {
		t.Fatalf("kaputten Rahmen nicht übersprungen: %+v", frames)
	}
}

func TestFrameHex(t *testing.T) {
	f := Frame{Zn: 1, Cc: 0x5E, Ac: 0, Data: []byte("SA30")}
	if got := frameHex(f); got != "21 01 5e 00 04 53 41 33 30 0d" {
		t.Fatal(got)
	}
	if got := frameHex(Frame{Zn: 1, Cc: 0x00, Ac: 0x85}); got != "21 01 00 85 00 0d" {
		t.Fatal(got)
	}
}

func testAmp() *Amp { return newAmp(&Config{ConfigPath: "/nonexistent/x.json"}) }

func feed(a *Amp, hexFrames ...string) {
	for _, s := range hexFrames {
		fs, _ := splitFrames(h(s))
		for _, f := range fs {
			a.handle(f.Cc, f.Ac, f.Data)
		}
	}
}

func TestRealDeviceAnswers(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d") // Power an
	a.eqTrust.Store(true)           // wie nach einem DIRAC-Tastendruck
	feed(a,
		"21 01 04 00 02 01 48 0d",                         // Firmware ohne Echo-Byte -> 1.72
		"21 01 0e 00 01 01 0d",                            // Mute 0x01 = nicht stumm
		"21 01 1d 00 01 09 0d",                            // Eingang GAME
		"21 01 0f 00 02 09 00 0d",                         // Direct: [Eingang, Status]; GAME ist digital -> nicht anzeigen
		"21 01 37 00 01 01 0d",                            // Dirac Profil 1
		"21 01 3b 00 01 83 0d",                            // Balance 3 dB links
		"21 01 55 00 02 00 13 0d",                         // Standby-Timer 19 min
		"21 01 30 00 0a 41 52 43 41 4d 20 53 41 33 30 0d", // Gerätename
	)
	names := make([]byte, 120) // 6 × 20 Zeichen, mit 0x00 aufgefüllt
	copy(names, "Wohnzimmer")
	a.handle(0x34, 0, names)
	st := a.state
	checks := map[string]any{"power": true, "version": "1.72", "direct": nil, "direct_available": false, "mute": false, "input": 9,
		"roomeq": 1, "balance": -3, "timeout_min": 19, "name": "ARCAM SA30"}
	for k, want := range checks {
		if got := st.Get(k); !jsonEqual(got, want) {
			t.Errorf("%s = %v, erwartet %v", k, got, want)
		}
	}
	if got := st.Get("eq_names").([]string); len(got) != 6 || got[0] != "Wohnzimmer" || got[1] != "" {
		t.Errorf("eq_names = %q", got)
	}
}

func TestNetInputAndProcMode(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 1d 00 01 1b 0d") // NET/USB mit Prozessor-Modus-Bit
	if v, _ := a.state.Int("input"); v != 0x0B || !a.state.Bool("proc_mode") {
		t.Fatalf("input=%v proc_mode=%v", a.state.Get("input"), a.state.Get("proc_mode"))
	}
}

// Im Standby meldet der SA30 Platzhalterwerte (z. B. Auto-Standby 0 -> wurde als "Aus" angezeigt).
func TestStandbyValuesIgnored(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d", "21 01 58 00 01 01 0d")
	if v, _ := a.state.Int("autoshutdown"); v != 1 {
		t.Fatalf("eingeschaltet: autoshutdown = %v", a.state.Get("autoshutdown"))
	}
	feed(a, "21 01 00 00 01 00 0d") // Standby
	if a.state.Get("autoshutdown") != nil {
		t.Fatalf("nach dem Ausschalten nicht verworfen: %v", a.state.Get("autoshutdown"))
	}
	feed(a, "21 01 58 00 01 00 0d") // Platzhalter im Standby
	if a.state.Get("autoshutdown") != nil {
		t.Fatalf("Platzhalter im Standby übernommen: %v", a.state.Get("autoshutdown"))
	}
}

func TestRejectedAnswerIgnoredForState(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d", "21 01 00 85 00 0d") // abgelehnter Power-Befehl ändert nichts
	if !a.state.Bool("power") {
		t.Fatal("Ablehnung hat den Zustand verändert")
	}
}

func TestOnlyChangesPublished(t *testing.T) {
	a := testAmp()
	ch := a.state.Subscribe()
	a.state.Set("volume", 10)
	a.state.Set("volume", 10)
	a.state.Set("volume", 11)
	if n := len(ch); n != 2 {
		t.Fatalf("erwartet 2 Änderungen, bekommen %d", n)
	}
}

func TestCommandValidation(t *testing.T) {
	a := testAmp()
	for _, c := range []struct {
		action string
		value  any
	}{{"balance", float64(13)}, {"input", float64(10)}, {"roomeq", float64(7)}, {"unbekannt", nil}, {"transport", "x"}} {
		if err := a.command(c.action, c.value); err == nil {
			t.Errorf("%s=%v hätte abgelehnt werden müssen", c.action, c.value)
		} else if _, ok := err.(badRequest); !ok {
			t.Errorf("%s: falscher Fehlertyp %T", c.action, err)
		}
	}
	if err := a.command("volume", "20"); err != nil {
		t.Errorf("Lautstärke als Text: %v", err)
	}
}

func TestCleanStation(t *testing.T) {
	if _, err := cleanStation(map[string]any{"url": "ftp://x"}); err == nil {
		t.Fatal("ftp-Adresse akzeptiert")
	}
	st, err := cleanStation(map[string]any{"url": " https://example.org/s.mp3 ", "name": strings.Repeat("ä", 100)})
	if err != nil || st["url"] != "https://example.org/s.mp3" || len([]rune(st["name"])) != 80 {
		t.Fatalf("cleanStation: %v %v", st, err)
	}
}

func TestDIDLEscaping(t *testing.T) {
	d := didl("A & B", "http://x/?a=1&b=2", "audio/mpeg", "")
	if !strings.Contains(d, "A &amp; B") || !strings.Contains(d, "a=1&amp;b=2") {
		t.Fatal(d)
	}
}

func TestHostsOf(t *testing.T) {
	n := cidr24("192.168.1.50")
	hs := hostsOf(n)
	if len(hs) != 254 || hs[0] != "192.168.1.1" || hs[253] != "192.168.1.254" {
		t.Fatalf("%d %s %s", len(hs), hs[0], hs[len(hs)-1])
	}
}

// Auf NET/USB lehnt der SA30 Samplerate und Analog Direct mit 0x85 ab (Diagnose vom Nutzer, 2.0.0).
// Die alten Werte vom vorherigen Eingang dürfen dann nicht stehen bleiben.
func TestNotAvailableOnInput(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d", "21 01 1d 00 01 06 0d", "21 01 44 00 01 01 0d", "21 01 0f 00 02 06 00 0d") // CD
	if a.state.Str("samplerate") != "44.1 kHz" || a.state.Get("direct_available") != true {
		t.Fatalf("Ausgangslage falsch: %v %v", a.state.Get("samplerate"), a.state.Get("direct_available"))
	}
	feed(a, "21 01 44 85 01 f0 0d", "21 01 0f 85 02 0b 00 0d")
	if a.state.Get("samplerate") != nil || a.state.Get("direct") != nil || a.state.Get("direct_available") != false {
		t.Fatalf("nach 0x85: samplerate=%v direct=%v available=%v",
			a.state.Get("samplerate"), a.state.Get("direct"), a.state.Get("direct_available"))
	}
	feed(a, "21 01 0f 00 02 06 00 0d") // Antwort wieder normal (analoger Eingang)
	if a.state.Get("direct_available") != true || a.state.Get("direct") != false {
		t.Fatal("Direct nach Rückkehr nicht wieder verfügbar")
	}
}

func TestRejectedCoded(t *testing.T) {
	a := testAmp()
	a.rejected("rejected", 0x0D, 0x85, "")
	e, _ := a.state.Get("cmd_error").(map[string]any)
	if e["code"] != "rejected" || e["cc"] != 0x0D || e["ac"] != 0x85 || !strings.Contains(e["msg"].(string), "Lautstärke") {
		t.Fatalf("cmd_error: %v", e)
	}
}

func TestWriteErrorCodes(t *testing.T) {
	for _, c := range []struct {
		err          error
		status       int
		code, detail string
	}{
		{ampError{Code: "station_unreachable", Msg: "Sender nicht erreichbar (x)", Detail: "x"}, 502, "station_unreachable", "x"},
		{errBadURL, 400, "invalid_url", ""},
		{badRequest("volume"), 400, "bad_request", "volume"},
	} {
		w := httptest.NewRecorder()
		writeError(w, c.err)
		var got map[string]string
		json.Unmarshal(w.Body.Bytes(), &got)
		if w.Code != c.status || got["code"] != c.code || got["detail"] != c.detail || got["error"] != c.err.Error() {
			t.Errorf("%v: %d %v", c.err, w.Code, got)
		}
	}
}

func TestMaxVolumeStreaming(t *testing.T) {
	a := testAmp()
	a.state.Publish(map[string]any{"power": true, "maxvol": 75, "maxvol_stream": 50, "input": 0x09})
	if m := a.maxVolume(); m != 75 {
		t.Errorf("GAME: %d", m)
	}
	a.state.Set("input", 0x0B)
	if m := a.maxVolume(); m != 50 {
		t.Errorf("NET: %d", m)
	}
}

// Die Dirac-Abfrage zeigt beim SA30 nur nach einem DIRAC-Tastendruck den echten Wert des Eingangs.
func TestDiracOnlyWhenTrusted(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d", "21 01 1d 00 01 09 0d", "21 01 37 00 01 01 0d")
	if v := a.state.Get("roomeq"); v != nil {
		t.Fatalf("ohne Tastendruck angezeigt: %v", v)
	}
	a.eqTrust.Store(true)
	feed(a, "21 01 37 00 01 01 0d")
	if v, _ := a.state.Int("roomeq"); v != 1 {
		t.Fatalf("nach Tastendruck: %v", a.state.Get("roomeq"))
	}
	feed(a, "21 01 1d 00 01 0d 0d") // Wechsel auf ARC: Wert verwerfen
	if v := a.state.Get("roomeq"); v != nil || a.eqTrust.Load() {
		t.Fatalf("nach Eingangswechsel noch angezeigt: %v", v)
	}
	feed(a, "21 01 37 00 01 01 0d")
	if v := a.state.Get("roomeq"); v != nil {
		t.Fatalf("veraltete Abfrage angezeigt: %v", v)
	}
}

// Analog Direct nur an analogen Eingängen (SH306E), auch wenn der SA30 auf ARC normal antwortet (Diagnose 2.4.4).
func TestDirectOnlyAnalog(t *testing.T) {
	a := testAmp()
	feed(a, "21 01 00 00 01 01 0d", "21 01 1d 00 01 0d 0d", "21 01 0f 00 02 0d 00 0d") // ARC
	if a.state.Bool("direct_available") || a.state.Get("direct") != nil {
		t.Fatalf("ARC: available=%v direct=%v", a.state.Get("direct_available"), a.state.Get("direct"))
	}
	feed(a, "21 01 1d 00 01 06 0d", "21 01 0f 00 02 0d 00 0d") // CD, aber verspätete Antwort für ARC
	if !a.state.Bool("direct_available") || a.state.Get("direct") != nil {
		t.Fatalf("CD mit alter Antwort: available=%v direct=%v", a.state.Get("direct_available"), a.state.Get("direct"))
	}
	feed(a, "21 01 0f 00 02 06 01 0d") // CD, Direct an
	if !a.state.Bool("direct") {
		t.Fatal("CD: Direct an nicht übernommen")
	}
	if err := a.command("direct", "on"); err != nil {
		t.Fatalf("CD: %v", err)
	}
	feed(a, "21 01 1d 00 01 0b 0d") // NET
	if a.state.Bool("direct_available") {
		t.Fatal("NET: verfügbar")
	}
	if err := a.command("direct", "on"); err == nil {
		t.Fatal("NET: Direct-Befehl angenommen")
	}
}
