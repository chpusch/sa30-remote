package core

import "os"

// Version bei jeder Änderung erhöhen. Build setzt das Hauptprogramm (Prüfsumme der Programmdatei), damit offene
// Browser nach einem Deployment neu laden; in der iOS-App setzt ihn die App.
const Version = "2.17.13"

// Build: Kennung der laufenden Programmdatei. Muss vor New gesetzt sein.
var Build = "dev"

func InContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

// inContainer: kurz für InContainer (im Paket benutzt).
func inContainer() bool { return InContainer() }
