package core

import (
	"bytes"
	"encoding/binary"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// localIPv4s: eigene IPv4-Adressen (ohne 127.x).
func localIPv4s() []string {
	seen := map[string]bool{}
	if c, err := net.Dial("udp4", "10.255.255.255:1"); err == nil {
		seen[c.LocalAddr().(*net.UDPAddr).IP.String()] = true
		c.Close()
	}
	if name, err := os.Hostname(); err == nil {
		if addrs, err := net.LookupHost(name); err == nil {
			for _, a := range addrs {
				if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
					seen[ip.String()] = true
				}
			}
		}
	}
	var out []string
	for ip := range seen {
		if !strings.HasPrefix(ip, "127.") {
			out = append(out, ip)
		}
	}
	sort.Strings(out)
	return out
}

type Device struct {
	IP    string `json:"ip"`
	Model string `json:"model"`
	Name  string `json:"name"`
}

func probe(ip string) *Device {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(ampPort)), 600*time.Millisecond)
	if err != nil {
		return nil
	}
	defer c.Close()
	c.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := c.Write(append(frame(0x5E, []byte{0xF0}), frame(0x30, []byte{0xF3})...)); err != nil {
		return nil
	}
	var buf []byte
	var model, name *string
	end := time.Now().Add(2 * time.Second)
	chunk := make([]byte, 1024)
	for time.Now().Before(end) && (model == nil || name == nil) {
		c.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
		n, err := c.Read(chunk)
		if n > 0 {
			var frames []Frame
			frames, buf = splitFrames(append(buf, chunk[:n]...))
			for _, f := range frames {
				t := text(f.Data)
				if f.Cc == 0x5E && f.Ac == 0 {
					model = &t
				} else if f.Cc == 0x30 && f.Ac == 0 {
					name = &t
				}
			}
		}
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			break
		}
	}
	d := &Device{IP: ip, Model: "Unbekanntes Gerät (Port 50000)"}
	if model != nil && *model != "" {
		d.Model = *model
	}
	if name != nil {
		d.Name = *name
	}
	return d
}

func cidr24(ip string) *net.IPNet {
	p := net.ParseIP(ip)
	if p == nil || p.To4() == nil {
		return nil
	}
	_, n, _ := net.ParseCIDR(p.To4().String() + "/24")
	return n
}

// parseScanNet: Netz aus der Oberfläche oder vom Browser: "192.168.20.0/24", "192.168.20.x", "192.168.20", "192.168.20.57".
// Nur private Netze (RFC 1918), höchstens /22.
func parseScanNet(s string) *net.IPNet {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), ".x"), ".*"))
	var n *net.IPNet
	if strings.Contains(s, "/") {
		_, n, _ = net.ParseCIDR(s)
	} else {
		if strings.Count(s, ".") == 2 {
			s += ".0"
		}
		n = cidr24(s)
	}
	if n == nil || !n.IP.IsPrivate() {
		return nil
	}
	if ones, _ := n.Mask.Size(); ones < 22 {
		return nil
	}
	return n
}

// clientNets: Netze der anfragenden Browser (direkt oder über Traefik per X-Forwarded-For). Im Docker-Bridge-Netz
// kennt der Container das Heimnetz sonst nicht; das Handy im WLAN steht meist im selben /24 wie der SA30.
func clientNets(remoteAddr string, headers ...string) []string {
	var out []string
	cands := []string{remoteAddr}
	for _, h := range headers {
		cands = append(cands, strings.Split(h, ",")...)
	}
	for _, c := range cands {
		c = strings.TrimSpace(c)
		if host, _, err := net.SplitHostPort(c); err == nil {
			c = host
		}
		if ip := net.ParseIP(c); ip != nil && ip.To4() != nil && ip.IsPrivate() {
			out = append(out, ip.String())
		}
	}
	return out
}

// scanNetworks: Netze für die Gerätesuche. Im Docker-Bridge-Netz ist die eigene IP 172.x, deshalb bevorzugt
// SA30_SCAN_SUBNETS, sonst das /24 des Verstärkers und der eigenen Adressen. Dazu extra: Netz aus der Oberfläche
// und Netze der anfragenden Browser.
func scanNetworks(current string, extra ...string) []*net.IPNet {
	var nets []*net.IPNet
	env, envSet := os.LookupEnv("SA30_SCAN_SUBNETS")
	for _, item := range strings.Split(env, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			item += "/32"
		}
		if _, n, err := net.ParseCIDR(item); err == nil {
			nets = append(nets, n)
		}
	}
	if len(nets) == 0 {
		if n := cidr24(current); n != nil {
			nets = append(nets, n)
		}
	}
	if len(nets) == 0 || !envSet {
		for _, ip := range localIPv4s() {
			if n := cidr24(ip); n != nil {
				nets = append(nets, n)
			}
		}
	}
	for _, e := range extra {
		if n := parseScanNet(e); n != nil {
			nets = append(nets, n)
		}
	}
	var out []*net.IPNet
	seen := map[string]bool{}
	for _, n := range nets {
		ones, bits := n.Mask.Size()
		if n.IP.To4() == nil || bits != 32 || bits-ones > 12 || seen[n.String()] {
			continue // nur IPv4 und höchstens 4096 Adressen
		}
		seen[n.String()] = true
		out = append(out, n)
	}
	return out
}

// hostsOf liefert die Host-Adressen eines Netzes (ohne Netz- und Broadcast-Adresse).
func hostsOf(n *net.IPNet) []string {
	ones, bits := n.Mask.Size()
	base := binary.BigEndian.Uint32(n.IP.To4())
	size := uint32(1) << uint(bits-ones)
	var out []string
	for i := uint32(0); i < size; i++ {
		if size > 2 && (i == 0 || i == size-1) {
			continue
		}
		b := make(net.IP, 4)
		binary.BigEndian.PutUint32(b, base+i)
		out = append(out, b.String())
	}
	return out
}

func scan(current string, st *State, extra ...string) ([]Device, []string) {
	own := map[string]bool{}
	for _, ip := range localIPv4s() {
		own[ip] = true
	}
	hosts := map[string]bool{}
	var scanned []string
	for _, n := range scanNetworks(current, extra...) {
		scanned = append(scanned, n.String())
		for _, h := range hostsOf(n) {
			if !own[h] {
				hosts[h] = true
			}
		}
	}
	found := []Device{}
	if current != "" && st.Bool("connected") {
		delete(hosts, current)
		model := st.Str("model")
		if model == "" {
			model = "SA30"
		}
		found = append(found, Device{IP: current, Model: model, Name: st.Str("name")})
	}
	list := make([]string, 0, len(hosts))
	for h := range hosts {
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool {
		return bytes.Compare(net.ParseIP(list[i]).To4(), net.ParseIP(list[j]).To4()) < 0
	})
	results := make([]*Device, len(list))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 96)
	for i, h := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = probe(h)
		}(i, h)
	}
	wg.Wait()
	for _, r := range results {
		if r != nil {
			found = append(found, *r)
		}
	}
	return found, scanned
}
