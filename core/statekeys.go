package core

import (
	_ "embed"
	"fmt"
	"strings"
)

// Liste aller Zustandsschlüssel mit den Oberflächen, die sie verarbeiten (ADR 0003, Regel 2).
//
//go:embed statekeys.txt
var stateKeysTxt string

// checkStateKeys lässt Publish bei einem Schlüssel abbrechen, der nicht in statekeys.txt steht (nur in Tests an).
var checkStateKeys bool

var stateKeys = parseStateKeys(stateKeysTxt)

// parseStateKeys liest „Schlüssel<Tab>Oberflächen<Tab>Bedeutung“, Zeilen mit # sind Kommentare.
func parseStateKeys(txt string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(txt, "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 3 {
			panic(fmt.Sprintf("statekeys.txt: Zeile %q braucht drei Spalten (Tab-getrennt)", line))
		}
		m[f[0]] = f[1]
	}
	return m
}

func mustKnowStateKey(k string) {
	if _, ok := stateKeys[k]; !ok {
		panic(fmt.Sprintf("Zustandsschlüssel %q fehlt in core/statekeys.txt (ADR 0003): mit Bedeutung eintragen", k))
	}
}
