package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/chpusch/sa30-remote/core"
)

// interactive: im Terminal/Konsolenfenster gestartet (Doppelklick, Kommandozeile). Nicht bei Docker-Logs oder systemd.
func interactive() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// primaryIP: eigene Adresse im Heimnetz (Weg ins Netz), sonst die erste gefundene.
func primaryIP() string {
	if c, err := net.Dial("udp4", "10.255.255.255:1"); err == nil {
		defer c.Close()
		if ip := c.LocalAddr().(*net.UDPAddr).IP.String(); !strings.HasPrefix(ip, "127.") {
			return ip
		}
	}
	if ips := core.LocalIPv4s(); len(ips) > 0 {
		return ips[0]
	}
	return ""
}

// openBrowser öffnet die Oberfläche im Standardbrowser, aber nur bei einem Start im Terminal mit Bildschirm.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return // kein Bildschirm (z. B. per SSH auf dem Raspberry Pi)
		}
		cmd = exec.Command("xdg-open", url)
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// waitEnter hält das Konsolenfenster offen, damit eine Fehlermeldung lesbar bleibt (Windows schließt es sonst sofort).
func waitEnter() {
	fmt.Println("\n  Enter drücken zum Beenden / Press Enter to exit")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

// alreadyRunning: Antwortet auf dem Port schon ein SA30 Remote?
func alreadyRunning(port int) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var buf [200]byte
	n, _ := resp.Body.Read(buf[:])
	return resp.StatusCode == 200 && strings.Contains(string(buf[:n]), `"connected"`)
}

// printStart: Startmeldung. Im Konsolenfenster ausführlich und zweisprachig mit QR-Code fürs Handy,
// in Docker-/systemd-Protokollen kurz.
func printStart(cfg *core.Config, tty bool) {
	local := fmt.Sprintf("http://localhost:%d", cfg.Port)
	var lan []string
	if !cfg.Local {
		for _, ip := range core.LocalIPv4s() {
			lan = append(lan, fmt.Sprintf("http://%s:%d", ip, cfg.Port))
		}
	}
	if !tty {
		where := "im Netzwerk: " + strings.Join(lan, ", ")
		if cfg.Local {
			where = "nur auf diesem Rechner, --local"
		} else if core.InContainer() {
			where = "Port des Containers"
		}
		fmt.Printf("SA30 Remote %s (%s) läuft: %s  (%s)\n", Version, Build, local, where)
		fmt.Println("Hinweis: Inoffizielles Projekt, nicht mit Arcam/Harman verbunden. Nutzung auf eigene Gefahr, keine Haftung (PolyForm Noncommercial 1.0.0).")
		fmt.Println("Note: Unofficial project, not affiliated with Arcam/Harman. Use at your own risk, no warranty (PolyForm Noncommercial 1.0.0).")
		if cfg.AuthPass != "" {
			fmt.Printf("Passwortschutz aktiv (Benutzer: %s)\n", cfg.AuthUser)
		}
		return
	}

	fmt.Printf("\n  SA30 Remote %s läuft / is running\n\n", Version)
	fmt.Printf("  Auf diesem Rechner / On this computer:     %s\n", local)
	if cfg.Local {
		fmt.Println("  Nur auf diesem Rechner erreichbar (--local) / Only reachable on this computer")
	} else if phone := primaryIP(); phone != "" {
		url := fmt.Sprintf("http://%s:%d", phone, cfg.Port)
		fmt.Printf("  Am Handy oder Tablet / On phone or tablet:  %s\n", url)
		for _, u := range lan {
			if u != url {
				fmt.Printf("                                              %s\n", u)
			}
		}
		if m := qrEncode(url); m != nil && enableVT() {
			fmt.Print("\n  Mit der Handy-Kamera scannen / Scan with your phone camera:\n\n")
			fmt.Print(qrTerminal(m, "  "))
		}
	}
	fmt.Println()
	fmt.Println("  Fenster offen lassen. Schließen beendet SA30 Remote.")
	fmt.Println("  Keep this window open. Closing it stops SA30 Remote.")
	fmt.Println()
	if !cfg.Local {
		fmt.Println("  Nur fürs Heimnetz. Fragt die Firewall nach: nur „Private Netzwerke“ erlauben.")
		fmt.Println("  Home network only. If the firewall asks: allow private networks only.")
		if cfg.AuthPass != "" {
			fmt.Printf("  Passwortschutz aktiv / Password protection on (Benutzer/user: %s)\n", cfg.AuthUser)
		} else {
			fmt.Println("  Ohne SA30_PASSWORD kann jeder im Heimnetz steuern. / Without SA30_PASSWORD anyone on your network can control it.")
		}
		fmt.Println()
	}
	fmt.Println("  Inoffizielles Projekt, nicht mit Arcam/Harman verbunden. Nutzung auf eigene Gefahr.")
	fmt.Println("  Unofficial project, not affiliated with Arcam/Harman. Use at your own risk.")
	fmt.Println()
}
