package core

// Arcam-Protokoll „SH306E – IP/Serial programming interface for the SA30“, TCP-Port 50000.
// Befehl:  21 Zn Cc Dl Data 0D
// Antwort: 21 Zn Cc Ac Dl Data 0D   (0xF0 als Daten heißt „abfragen“)

import (
	"bytes"
	"encoding/hex"
	"strings"
)

const ampPort = 50000

var inputs = map[int]string{0x01: "PHONO", 0x02: "AUX", 0x03: "PVR", 0x04: "AV", 0x05: "STB", 0x06: "CD",
	0x07: "BD", 0x08: "SAT", 0x09: "GAME", 0x0B: "NET/USB", 0x0D: "ARC"}

// Eingänge mit Analog Direct laut SH306E (Befehl 0x0F): PHONO, AUX, PVR, STB, CD. Der SA30 beantwortet die Direct-Abfrage
// auch an digitalen Eingängen wie ARC (beobachtet), darauf ist also kein Verlass.
var analogDirect = map[int]bool{0x01: true, 0x02: true, 0x03: true, 0x05: true, 0x06: true}

var sampleRates = []string{"32 kHz", "44.1 kHz", "48 kHz", "88.2 kHz", "96 kHz", "176.4 kHz", "192 kHz", "", ""}

var encoders = []string{"", "MP3", "WMA", "Ogg", "FLAC", "WAV", "AIFF", "RealAudio", "MPEG", "PLS", "WPL",
	"MP4/AAC", "DSD", "Opus", "Sirius", "MQA"}

var rc5 = map[string]byte{"play": 0x35, "pause": 0x30, "stop": 0x36, "next": 0x0B, "prev": 0x21,
	"power_on": 0x7B, "power_off": 0x7C, "direct_on": 0x4E, "direct_off": 0x4F}

var queryNames = map[byte]string{0x00: "Power", 0x01: "Display", 0x02: "Kopfhörer", 0x04: "Firmware", 0x0D: "Lautstärke",
	0x0E: "Mute", 0x0F: "Direct", 0x1C: "Netzwerk-Wiedergabe", 0x1D: "Eingang", 0x25: "Heartbeat",
	0x30: "Gerätename", 0x34: "Dirac-Namen", 0x37: "Dirac/Raum-EQ", 0x3B: "Balance",
	0x44: "Samplerate", 0x51: "DC-Offset", 0x52: "Kurzschluss", 0x55: "Standby-Timer",
	0x56: "Temp. Lifter", 0x57: "Temp. Endstufe", 0x58: "Auto-Standby", 0x59: "Phono MM/MC",
	0x5A: "Signal", 0x5E: "Modell", 0x61: "DAC-Filter", 0x64: "Now Playing", 0x66: "Max. Lautstärke", 0x67: "Max. Streaming-Lautst.",
	0x08: "RC5"}

// Englische Namen für die Diagnose (nur wo sie sich unterscheiden).
var queryNamesEN = map[byte]string{0x02: "Headphones", 0x0D: "Volume", 0x1C: "Network playback", 0x1D: "Input",
	0x30: "Device name", 0x34: "Dirac names", 0x37: "Dirac/room EQ", 0x44: "Sample rate", 0x52: "Short circuit",
	0x55: "Standby timer", 0x56: "Temp. lifter", 0x57: "Temp. output stage", 0x58: "Auto standby", 0x5A: "Signal",
	0x5E: "Model", 0x61: "DAC filter", 0x66: "Max. volume", 0x67: "Max. streaming vol."}

// Werte, die der SA30 nur im eingeschalteten Zustand verlässlich meldet. Im Standby kommen keine oder
// Platzhalterwerte (z. B. Auto-Standby 0 = "Aus"), deshalb werden sie dann ignoriert und verworfen.
var powerDependent = map[byte]string{0x01: "brightness", 0x02: "headphones", 0x0F: "direct", 0x37: "roomeq", 0x3B: "balance",
	0x44: "samplerate", 0x56: "temp_lifter", 0x57: "temp_output", 0x58: "autoshutdown",
	0x59: "phono", 0x5A: "input_present", 0x61: "dac", 0x66: "maxvol", 0x67: "maxvol_stream"}

var answerCodes = map[byte]string{0x82: "Zone ungültig", 0x83: "Befehl unbekannt", 0x84: "Wert nicht erkannt",
	0x85: "gerade nicht möglich (z. B. Setup-Menü offen)", 0x86: "falsche Datenlänge"}

// Nach diesen Einstellungen wird der Wert beim Gerät neu abgefragt.
var settingsCC = map[string]byte{"brightness": 0x01, "dac": 0x61, "roomeq": 0x37, "phono": 0x59, "autoshutdown": 0x58,
	"maxvol": 0x66, "maxvol_stream": 0x67, "balance": 0x3B, "input": 0x1D, "volume": 0x0D}

// Frame ist eine Antwort des Verstärkers.
type Frame struct {
	Zn, Cc, Ac byte
	Data       []byte
}

func frame(cc byte, data []byte) []byte {
	out := []byte{0x21, 0x01, cc, byte(len(data))}
	out = append(out, data...)
	return append(out, 0x0D)
}

// splitFrames zerlegt Antworten <21 Zn Cc Ac Dl Data.. 0D> und gibt den unvollständigen Rest zurück.
func splitFrames(buf []byte) ([]Frame, []byte) {
	var out []Frame
	for {
		i := bytes.IndexByte(buf, 0x21)
		if i < 0 {
			return out, nil
		}
		buf = buf[i:]
		if len(buf) < 5 {
			return out, buf
		}
		total := 6 + int(buf[4])
		if len(buf) < total {
			return out, buf
		}
		if buf[total-1] != 0x0D {
			buf = buf[1:]
			continue
		}
		out = append(out, Frame{Zn: buf[1], Cc: buf[2], Ac: buf[3], Data: append([]byte(nil), buf[5:total-1]...)})
		buf = buf[total:]
	}
}

func hexSpaced(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = hex.EncodeToString([]byte{x})
	}
	return strings.Join(parts, " ")
}

func frameHex(f Frame) string {
	s := hexSpaced([]byte{0x21, f.Zn, f.Cc, f.Ac, byte(len(f.Data))})
	if len(f.Data) > 0 {
		s += " " + hexSpaced(f.Data)
	}
	return s + " 0d"
}

func text(b []byte) string {
	b = bytes.ReplaceAll(b, []byte{0}, nil)
	return strings.TrimSpace(strings.ToValidUTF8(string(b), "�"))
}
