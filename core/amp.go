package core

import (
	"container/heap"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Kommt so lange keine einzige Antwort (trotz Abfrage alle 10 s), gilt der Verstärker als weg.
	// Nötig, weil ein am Netzschalter ausgeschalteter SA30 die TCP-Verbindung nicht abmeldet.
	aliveTimeout = 15 * time.Second
	answerWait   = 1200 * time.Millisecond
)

// ampError ist eine Meldung für die Oberfläche. Über Code (und Detail, unübersetzt) zeigt sie jeder Browser
// in seiner Sprache. Msg ist der deutsche Text für Log und Skripte.
type ampError struct{ Code, Msg, Detail string }

func (e ampError) Error() string { return e.Msg }

// badRequest kennzeichnet ungültige Eingaben (HTTP 400).
type badRequest string

func (e badRequest) Error() string { return string(e) }

// ---- Befehlswarteschlange ----
// Befehle werden nacheinander geschickt: erst wenn die Antwort da ist (oder nach Timeout) kommt der nächste.
// Bedienbefehle (prio 0) vor Abfragen (prio 1). Grund: Bei vielen gleichzeitigen Befehlen gingen Antworten verloren.

type queued struct {
	prio  int
	seq   uint64
	cc    byte
	data  []byte
	quiet bool // Ablehnung nicht als Fehler melden
}

type cmdHeap []queued

func (h cmdHeap) Len() int { return len(h) }
func (h cmdHeap) Less(i, j int) bool {
	if h[i].prio != h[j].prio {
		return h[i].prio < h[j].prio
	}
	return h[i].seq < h[j].seq
}
func (h cmdHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *cmdHeap) Push(x any)   { *h = append(*h, x.(queued)) }
func (h *cmdHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

type cmdQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	h       cmdHeap
	seq     uint64
	pending map[string]bool // gleiche Abfragen werden zusammengefasst
}

func newCmdQueue() *cmdQueue {
	q := &cmdQueue{pending: map[string]bool{}}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func qkey(cc byte, data []byte) string { return string(append([]byte{cc}, data...)) }

func (q *cmdQueue) push(prio int, cc byte, data []byte, quiet bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if prio == 1 {
		k := qkey(cc, data)
		if q.pending[k] {
			return
		}
		q.pending[k] = true
	}
	q.seq++
	heap.Push(&q.h, queued{prio, q.seq, cc, append([]byte(nil), data...), quiet})
	q.cond.Signal()
}

func (q *cmdQueue) pop() queued {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.h.Len() == 0 {
		q.cond.Wait()
	}
	it := heap.Pop(&q.h).(queued)
	if it.prio == 1 {
		delete(q.pending, qkey(it.cc, it.data))
	}
	return it
}

func (q *cmdQueue) size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.h.Len()
}

func (q *cmdQueue) clear() {
	q.mu.Lock()
	q.h = nil
	q.pending = map[string]bool{}
	q.mu.Unlock()
}

// ---- Verstärker ----

type Amp struct {
	state *State
	q     *cmdQueue
	cfg   *Config

	mu   sync.Mutex
	host string
	gen  int
	conn net.Conn

	wmu      sync.Mutex // Warten auf Antworten
	waitCC   int        // -1 = keins
	waitUser bool       // wartet auf die Antwort zu einem Bedienbefehl
	npSub    int        // Unterbefehl der letzten Now-Playing-Abfrage, -1 = keiner
	got      chan struct{}

	dmu      sync.Mutex // Diagnose
	log      []string
	events   []string // Bedienbefehle, Dirac-Versuche, Fehler: bleiben erhalten, auch wenn die Abfragen den Verlauf füllen
	lastRx   map[byte]string
	lastAc   map[byte]byte
	noAnswer map[byte]bool
	quiet    map[byte]bool // cc, deren Ablehnung gerade nicht gemeldet werden soll

	lastDemand atomic.Int64 // letzte Anfrage von Oberfläche oder Skript (UnixNano)

	eqLock  sync.Mutex
	eqEvent chan struct{}
	// Der SA30 meldet auf die Dirac-Abfrage den zuletzt gesetzten Wert, nicht den des aktuellen Eingangs (Dirac ist je
	// Eingang gespeichert). Erst ein Druck auf die DIRAC-Taste bringt die Abfrage auf den echten Stand. Deshalb wird
	// roomeq nur angezeigt, solange eqTrust gilt (nach Tastendruck), und beim Eingangswechsel/Einschalten verworfen.
	eqTrust atomic.Bool
	eqRaw   atomic.Int32 // letzte Antwort auf 0x37, -1 = keine
	lastKey atomic.Int64 // letzter DIRAC-Tastendruck (UnixNano)
	keyIn   atomic.Int32 // Eingang beim letzten Tastendruck
}

func newAmp(cfg *Config) *Amp {
	a := &Amp{
		state:    newState(map[string]any{"connected": false, "host": nil, "app_version": Version, "build": Build}),
		q:        newCmdQueue(),
		cfg:      cfg,
		waitCC:   -1,
		npSub:    -1,
		got:      make(chan struct{}, 1),
		lastRx:   map[byte]string{},
		lastAc:   map[byte]byte{},
		noAnswer: map[byte]bool{},
		quiet:    map[byte]bool{},
		eqEvent:  make(chan struct{}, 1),
	}
	a.eqRaw.Store(-1)
	// lastDemand bleibt 0: keine Verbindung zum Verstärker, bevor eine Oberfläche (nach Bestätigung des
	// Haftungshinweises) oder ein Skript etwas anfragt. Ausnahme: SA30_IDLE_DISCONNECT=0 (immer verbunden).
	return a
}

func (a *Amp) start() {
	go a.run()
	go a.writer()
}

func notify(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func drain(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}

func waitFor(ch chan struct{}, d time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

func (a *Amp) logf(format string, args ...any) {
	line := time.Now().Format("15:04:05") + " " + fmt.Sprintf(format, args...)
	a.dmu.Lock()
	a.log = append(a.log, line)
	if len(a.log) > 400 {
		a.log = a.log[len(a.log)-400:]
	}
	if !strings.HasPrefix(format, "→ ") && !strings.HasPrefix(format, "← ") { // Meldungen, nicht der normale Datenverkehr
		a.addEvent(line)
	}
	a.dmu.Unlock()
}

// addEvent: ins Ereignisprotokoll der Diagnose (a.dmu muss gehalten werden).
func (a *Amp) addEvent(line string) {
	a.events = append(a.events, line)
	if len(a.events) > 80 {
		a.events = a.events[len(a.events)-80:]
	}
}

// ---- Ruhemodus ----
// Ständige Abfragen halten den SA30 wach, er geht dann nicht in den Standby. Deshalb nur verbunden,
// solange jemand die Oberfläche offen hat oder gerade etwas angefragt hat.

func (a *Amp) touch() { a.lastDemand.Store(time.Now().UnixNano()) }

func (a *Amp) wanted() bool {
	idle := a.cfg.IdleDisconnect
	return idle <= 0 || a.state.SubCount() > 0 ||
		time.Since(time.Unix(0, a.lastDemand.Load())) < idle
}

// ensureConnected: für Befehle aus Skripten bei Bedarf erst verbinden und kurz warten.
func (a *Amp) ensureConnected(timeout time.Duration) {
	a.touch()
	end := time.Now().Add(timeout)
	for !(a.getConn() != nil && a.state.Bool("connected")) && time.Now().Before(end) {
		time.Sleep(100 * time.Millisecond)
	}
}

// ---- Verbindung ----

func (a *Amp) getConn() net.Conn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conn
}

func (a *Amp) Host() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.host
}

func (a *Amp) setHost(host string) {
	a.mu.Lock()
	a.host = host
	a.gen++
	c := a.conn
	a.mu.Unlock()
	a.state.Set("conn_error", nil)
	a.cfg.save(host)
	if c != nil {
		c.Close()
	}
}

func (a *Amp) send(cc byte, data []byte, prio int, quiet bool) bool {
	if a.getConn() == nil {
		return false
	}
	a.q.push(prio, cc, data, quiet)
	return true
}

func (a *Amp) query(cc byte) { a.send(cc, []byte{0xF0}, 1, false) }

func (a *Amp) writer() {
	for {
		it := a.q.pop()
		c := a.getConn()
		if c == nil {
			continue
		}
		answered := false
		for attempt := 0; attempt < 2; attempt++ {
			a.wmu.Lock()
			a.waitCC = int(it.cc)
			a.waitUser = it.prio == 0 && !it.quiet && len(it.data) > 0 && it.data[0] != 0xF0
			if it.cc == 0x64 && len(it.data) > 0 {
				a.npSub = int(it.data[0])
			}
			a.wmu.Unlock()
			drain(a.got)
			raw := frame(it.cc, it.data)
			c.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write(raw); err != nil {
				break
			}
			a.logf("→ %s", hexSpaced(raw))
			if waitFor(a.got, answerWait) {
				answered = true
				break
			}

			if it.cc == 0x64 || len(it.data) == 0 || it.data[0] != 0xF0 {
				break // Setzbefehle nicht doppelt senden
			}
		}
		a.wmu.Lock()
		a.waitCC = -1
		a.wmu.Unlock()
		a.dmu.Lock()
		if answered {
			delete(a.noAnswer, it.cc)
		} else {
			a.noAnswer[it.cc] = true
		}
		if it.prio == 0 && len(it.data) > 0 && it.data[0] != 0xF0 { // Bedienbefehl: mit Antwort ins Ereignisprotokoll
			ans := "keine Antwort"
			if answered {
				ans = a.lastRx[it.cc]
			}
			a.addEvent(fmt.Sprintf("%s Befehl %s (%s) → %s  ← %s", time.Now().Format("15:04:05"), fmt.Sprintf("%02x", it.cc),
				nameOr(it.cc, "?"), hexSpaced(frame(it.cc, it.data)), ans))
		}
		a.dmu.Unlock()
		if !answered {
			a.logf("✕ keine Antwort auf %02x (%s)", it.cc, nameOr(it.cc, "?"))
		}
	}
}

func nameOr(cc byte, def string) string {
	if n, ok := queryNames[cc]; ok {
		return n
	}
	return def
}

func (a *Amp) run() {
	for {
		a.mu.Lock()
		host, gen := a.host, a.gen
		a.mu.Unlock()
		if host == "" {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if !a.wanted() {
			if !a.state.Bool("idle") {
				a.logf("Ruhemodus: keine Oberfläche offen, Verbindung zum SA30 getrennt")
				a.state.Publish(map[string]any{"idle": true, "connected": false, "power": nil, "conn_error": nil})
			}
			time.Sleep(500 * time.Millisecond)
			continue
		}
		a.state.Publish(map[string]any{"host": host, "idle": false})
		err := a.session(host, gen)
		retry := false
		if err != nil {
			var ae ampError
			msg := "Verstärker nicht erreichbar"
			if errors.As(err, &ae) {
				msg = ae.Msg
			}
			if a.state.Str("conn_error") != msg {
				fmt.Printf("[SA30] Verbindung zu %s: %s (%v)\n", host, msg, err)
				a.logf("✕ Verbindung: %s", msg)
			}
			a.mu.Lock()
			same := a.gen == gen
			a.mu.Unlock()
			if same {
				a.state.Set("conn_error", msg)
			}
			retry = true
		}
		a.mu.Lock()
		same := a.gen == gen
		a.mu.Unlock()
		if same && retry {
			time.Sleep(3 * time.Second)
		}
	}
}

// session hält eine Verbindung, bis sie abbricht, der Verstärker schweigt oder niemand mehr zuschaut.
func (a *Amp) session(host string, gen int) (err error) {
	a.forgetEQ() // neue Verbindung: Dirac erst nach Tastendruck wieder anzeigen
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(ampPort)), 3*time.Second)
	if err != nil {
		return err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		// TCP-Keepalive, damit auch das Betriebssystem eine tote Verbindung bemerkt
		tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 3})
	}
	a.mu.Lock()
	a.conn = c
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.conn = nil
		a.mu.Unlock()
		a.q.clear()
		c.Close()
		// alte Werte nicht als aktuell anzeigen, bis der Verstärker wieder antwortet
		a.state.Publish(map[string]any{"connected": false, "power": nil})
	}()

	a.queryAll()
	var buf []byte
	chunk := make([]byte, 4096)
	now := time.Now()
	lastPoll, lastFull, lastNP, lastRx := now, now, time.Time{}, now
	for {
		a.mu.Lock()
		same := a.gen == gen
		a.mu.Unlock()
		if !same || !a.wanted() {
			return nil
		}
		if time.Since(lastRx) > aliveTimeout {
			return ampError{Code: "no_answer", Msg: fmt.Sprintf("keine Antwort seit %d s (Verstärker ausgeschaltet?)", int(aliveTimeout.Seconds()))}
		}
		c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, rerr := c.Read(chunk)
		if n > 0 {
			var frames []Frame
			frames, buf = splitFrames(append(buf, chunk[:n]...))
			if len(frames) > 0 {
				lastRx = time.Now()
				// Erst als verbunden melden, wenn der Verstärker wirklich antwortet
				a.state.Publish(map[string]any{"connected": true, "conn_error": nil})
			}
			for _, f := range frames {
				a.received(f)
			}
		}
		if rerr != nil {
			var ne net.Error
			if !(errors.As(rerr, &ne) && ne.Timeout()) {
				if errors.Is(rerr, net.ErrClosed) {
					return nil // Host gewechselt
				}
				return ampError{Code: "conn_closed", Msg: "Verbindung vom Verstärker beendet"}
			}
		}
		t := time.Now()
		busy := a.q.size() > 10
		if t.Sub(lastFull) > 60*time.Second && !busy {
			lastFull = t
			a.queryAll() // Einstellungen regelmäßig neu lesen (Änderungen am Gerätemenü)
		}
		if t.Sub(lastPoll) > 10*time.Second && !busy {
			lastPoll = t
			for _, cc := range []byte{0x00, 0x0D, 0x0E, 0x1D, 0x25} {
				a.query(cc)
			}
		}
		if in, _ := a.state.Int("input"); !busy && a.state.Bool("power") && in == 0x0B && t.Sub(lastNP) > 3*time.Second {
			lastNP = t
			a.query(0x1C)
			for _, sub := range []byte{0xF0, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5} {
				a.send(0x64, []byte{sub}, 1, false)
			}
		}
	}
}

func (a *Amp) received(f Frame) {
	raw := frameHex(f)
	a.logf("← %s", raw)
	a.dmu.Lock()
	a.lastRx[f.Cc] = raw
	a.lastAc[f.Cc] = f.Ac
	quiet := a.quiet[f.Cc]
	a.dmu.Unlock()
	a.wmu.Lock()
	waiting := a.waitCC == int(f.Cc)
	user := a.waitUser
	a.wmu.Unlock()
	if waiting {
		if f.Ac != 0 && user && !quiet {
			a.rejected("rejected", f.Cc, f.Ac, "")
		}
		notify(a.got)
	}
	if f.Zn == 1 {
		a.handle(f.Cc, f.Ac, f.Data)
	}
}

func (a *Amp) queryAll() {
	for _, cc := range []byte{0x5E, 0x00, 0x0D, 0x0E, 0x1D, 0x3B, 0x01, 0x61, 0x37, 0x34, 0x59, 0x58,
		0x66, 0x67, 0x44, 0x02, 0x0F, 0x5A, 0x56, 0x57, 0x51, 0x52, 0x55} {
		a.query(cc)
	}
	a.query(0x04)
	a.send(0x30, []byte{0xF3}, 1, false)
}

// ---- Antworten ----

// rejected meldet die Ablehnung eines Bedienbefehls an die Oberfläche. Die Oberfläche übersetzt anhand von code, cc und ac.
func (a *Amp) rejected(code string, cc, ac byte, msg string) {
	if msg == "" {
		reason, ok := answerCodes[ac]
		if !ok {
			reason = fmt.Sprintf("Code 0x%02x", ac)
		}
		msg = fmt.Sprintf("SA30 hat „%s“ abgelehnt: %s", nameOr(cc, fmt.Sprintf("0x%x", cc)), reason)
	}
	a.logf("✕ %s", msg)
	a.state.Set("cmd_error", map[string]any{"code": code, "cc": int(cc), "ac": int(ac), "msg": msg,
		"t": float64(time.Now().UnixNano()) / 1e9})
}

func (a *Amp) handle(cc, ac byte, d []byte) {
	a.handleFrame(cc, ac, d)
	if cc == 0x37 {
		notify(a.eqEvent) // erst nach dem Speichern des neuen Werts
	}
}

func (a *Amp) handleFrame(cc, ac byte, d []byte) {
	p := a.state.Publish
	if cc == 0x64 {
		a.wmu.Lock()
		sub := a.npSub
		a.wmu.Unlock()
		if ac != 0 || sub < 0 {
			return
		}
		key := map[int]string{0xF0: "np_title", 0xF1: "np_artist", 0xF2: "np_album", 0xF3: "np_app"}[sub]
		switch {
		case key != "":
			p(map[string]any{key: text(d)})
		case sub == 0xF4 && len(d) > 0:
			p(map[string]any{"np_rate": tableValue(sampleRates, d[0])})
		case sub == 0xF5 && len(d) > 0:
			p(map[string]any{"np_encoder": tableValue(encoders, d[0])})
		}
		return
	}
	if ac != 0 || len(d) == 0 {
		// 0x85 = "gerade nicht möglich": am aktuellen Eingang nicht verfügbar -> alten Wert nicht weiter anzeigen
		// (z. B. auf NET/USB: Samplerate und Analog Direct)
		if ac == 0x85 {
			switch {
			case cc == 0x1C:
				p(map[string]any{"net_status": nil})
			case cc == 0x44 && a.state.Bool("power"):
				p(map[string]any{"samplerate": nil})
			case cc == 0x0F && a.state.Bool("power"):
				p(map[string]any{"direct": nil, "direct_available": false})
			}
		}
		return
	}
	v := int(d[len(d)-1])
	if _, dep := powerDependent[cc]; dep && !a.state.Bool("power") {
		return // im Standby nicht verlässlich (siehe powerDependent)
	}
	switch cc {
	case 0x00:
		wasOn := a.state.Bool("power")
		p(map[string]any{"power": v == 1})
		if v == 1 && !wasOn {
			a.forgetEQ()
			a.queryAll()
		} else if v != 1 {
			a.eqTrust.Store(false)
			reset := map[string]any{}
			for _, k := range powerDependent {
				reset[k] = nil
			}
			reset["direct_available"] = nil
			p(reset)
		}
	case 0x01:
		p(map[string]any{"brightness": v})
	case 0x02:
		p(map[string]any{"headphones": v == 1})
	case 0x04:
		// Firmware 1.72 antwortet ohne Echo-Byte: 04 00 02 01 48
		if len(d) >= 3 && d[0] == 0xF0 {
			p(map[string]any{"version": fmt.Sprintf("%d.%02d", d[1], d[2])})
		} else if len(d) == 2 {
			p(map[string]any{"version": fmt.Sprintf("%d.%02d", d[0], d[1])})
		}
	case 0x0D:
		p(map[string]any{"volume": v})
	case 0x0E:
		p(map[string]any{"mute": v == 0}) // 0x00 = stumm
	case 0x0F:
		// Antwort [Eingang, Status], ausgewertet wird das letzte Byte. Gilt die Antwort einem anderen Eingang (kam
		// noch vor dem Umschalten) oder ist der Eingang nicht analog, wird sie nicht angezeigt.
		in, _ := a.state.Int("input")
		if !analogDirect[in] || (len(d) >= 2 && int(d[0]) != in) {
			p(map[string]any{"direct": nil, "direct_available": analogDirect[in]})
			break
		}
		p(map[string]any{"direct": v == 1, "direct_available": true})
	case 0x1C:
		p(map[string]any{"net_status": v})
	case 0x1D:
		src := v & 0x0F
		if v == 0x0B || v == 0x0D {
			src = v
		}
		prev, known := a.state.Int("input")
		p(map[string]any{"input": src, "proc_mode": v&0x10 != 0})
		if !analogDirect[src] {
			p(map[string]any{"direct": nil, "direct_available": false})
		} else if a.state.Bool("power") {
			p(map[string]any{"direct_available": true})
		}
		if known && prev != src {
			// eingangsabhängige Werte (Dirac und Filter sind beim SA30 je Eingang gespeichert) sofort und nach dem
			// Umschalten noch einmal neu lesen, statt bis zur nächsten Komplettabfrage zu warten
			// Dirac (0x37) nicht: die Abfrage liefert hier nur den zuletzt gesetzten Wert, siehe eqTrust
			a.forgetEQ()
			again := []byte{0x0F, 0x44, 0x5A, 0x61, 0x3B}
			for _, q := range again {
				a.query(q)
			}
			time.AfterFunc(2*time.Second, func() {
				for _, q := range again {
					a.query(q)
				}
			})
		}
		if src != 0x0B {
			p(map[string]any{"radio": nil})
			p(map[string]any{"np_title": "", "np_artist": "", "np_album": "", "np_app": "", "np_rate": "", "np_encoder": "", "net_status": nil})
		}
	case 0x30:
		p(map[string]any{"name": text(d)})
	case 0x34:
		names := []string{}
		for i := 0; i < len(d); i += 20 {
			names = append(names, text(d[i:min(i+20, len(d))]))
		}
		p(map[string]any{"eq_names": names})
	case 0x37:
		a.eqRaw.Store(int32(v))
		if a.eqTrust.Load() {
			p(map[string]any{"roomeq": v})
		}
	case 0x3B:
		bal := v
		if v&0x80 != 0 {
			bal = -(v & 0x7F)
		}
		p(map[string]any{"balance": bal})
	case 0x44:
		p(map[string]any{"samplerate": tableValue(sampleRates, byte(v))})
	case 0x51:
		p(map[string]any{"dc_offset": v == 1})
	case 0x52:
		p(map[string]any{"short_circuit": v == 1})
	case 0x55:
		if len(d) >= 2 {
			p(map[string]any{"timeout_min": int(d[0])<<8 | int(d[1])})
		}
	case 0x56:
		p(map[string]any{"temp_lifter": v})
	case 0x57:
		p(map[string]any{"temp_output": v})
	case 0x58:
		p(map[string]any{"autoshutdown": v})
	case 0x59:
		p(map[string]any{"phono": v})
	case 0x5A:
		p(map[string]any{"input_present": v == 1})
	case 0x5E:
		p(map[string]any{"model": text(d)})
	case 0x61:
		p(map[string]any{"dac": v})
	case 0x66:
		p(map[string]any{"maxvol": v})
	case 0x67:
		p(map[string]any{"maxvol_stream": v})
	}
}

func tableValue(t []string, i byte) string {
	if int(i) < len(t) {
		return t[i]
	}
	return ""
}

// ---- Dirac ----

func (a *Amp) queryEQ(timeout time.Duration) (int, bool) {
	drain(a.eqEvent)
	a.eqRaw.Store(-1)
	a.send(0x37, []byte{0xF0}, 0, false)
	waitFor(a.eqEvent, timeout)
	v := int(a.eqRaw.Load())
	return v, v >= 0
}

// forgetEQ: angezeigter Dirac-Wert gilt nicht mehr (Eingangswechsel, Einschalten, neue Verbindung).
func (a *Amp) forgetEQ() {
	a.eqTrust.Store(false)
	a.state.Set("roomeq", nil)
}

// pressDiracKey: DIRAC-Taste (RC5 16-30). Öffnet das Dirac-Menü im Display; bei offenem Menü schaltet sie weiter.
func (a *Amp) pressDiracKey() {
	in, _ := a.state.Int("input")
	a.send(0x08, []byte{0x10, 0x1E}, 0, false)
	a.lastKey.Store(time.Now().UnixNano())
	a.keyIn.Store(int32(in))
	time.Sleep(800 * time.Millisecond)
}

// syncEQ bringt die Dirac-Abfrage auf den echten Stand des Eingangs: einmal die DIRAC-Taste (öffnet nur das Menü).
// Wurde sie gerade erst gedrückt, ist das Menü evtl. noch offen und ein weiterer Druck würde umschalten:
// auf demselben Eingang ist die Abfrage dann schon aktuell (nicht drücken), auf einem anderen erst nach Ablauf drücken.
func (a *Amp) syncEQ() {
	const menuOpen = 6 * time.Second
	since := time.Since(time.Unix(0, a.lastKey.Load()))
	in, _ := a.state.Int("input")
	switch {
	case since > menuOpen:
		a.pressDiracKey()
	case int32(in) != a.keyIn.Load():
		time.Sleep(menuOpen - since)
		a.pressDiracKey()
	}
	a.eqTrust.Store(true)
}

// readRoomEQ: Dirac-Zustand auslesen (beim Aufklappen von „Klang“ in der Oberfläche).
func (a *Amp) readRoomEQ() {
	a.eqLock.Lock()
	defer a.eqLock.Unlock()
	a.state.Set("eq_reading", true)
	defer a.state.Set("eq_reading", false)
	a.syncEQ()
	cur, set := a.queryEQ(2500 * time.Millisecond)
	in, _ := a.state.Int("input")
	a.logf("Dirac auslesen (Eingang %s): DIRAC-Taste, jetzt %s", inputs[in], fmtOpt(cur, set))
}

// setRoomEQ: erst die DIRAC-Taste (bringt die Abfrage auf den echten Stand und öffnet das Menü), dann das Profil
// direkt wählen. Am echten SA30 (FW 1.72) beobachtet: ohne Tastendruck nimmt er den direkten Befehl 0x37 an und meldet
// den neuen Wert, die Raumkorrektur selbst (Display „D“) bleibt aber unverändert. Rückfallweg: Taste durchschalten.
func (a *Amp) setRoomEQ(target int) {
	ok := func(v int, set bool) bool {
		if !set {
			return false
		}
		if target == 0 {
			return v == 0 || v == 0x0A
		}
		return v == target
	}
	a.eqLock.Lock()
	defer a.eqLock.Unlock()
	a.state.Set("eq_busy", true)
	a.dmu.Lock()
	a.quiet[0x37] = true
	a.dmu.Unlock()
	defer func() {
		a.dmu.Lock()
		delete(a.quiet, 0x37)
		a.dmu.Unlock()
		a.state.Set("eq_busy", false)
	}()
	in, _ := a.state.Int("input")
	a.syncEQ()
	cur, set := a.queryEQ(2500 * time.Millisecond)
	a.logf("Dirac → %d angefordert (Eingang %s, nach DIRAC-Taste: %s)", target, inputs[in], fmtOpt(cur, set))
	if ok(cur, set) {
		return
	}

	// Profil direkt wählen: Tabelle 0x00–0x06, sonst Beispiel 0xF0+n aus dem SH306E
	type method struct {
		name string
		data []byte
	}
	methods := []method{{"Tabelle", []byte{byte(target)}}}
	if target != 0 {
		methods = append(methods, method{"Beispiel", []byte{byte(0xF0 + target)}})
	}
	for _, m := range methods {
		drain(a.eqEvent)
		a.dmu.Lock()
		delete(a.lastAc, 0x37)
		a.dmu.Unlock()
		a.send(0x37, m.data, 0, false)
		waitFor(a.eqEvent, 2500*time.Millisecond)
		a.dmu.Lock()
		ac, hasAc := a.lastAc[0x37]
		a.dmu.Unlock()
		cur, set = a.queryEQ(2500 * time.Millisecond)
		answer := "keine"
		if hasAc {
			answer = fmt.Sprintf("0x%02x", ac)
		}
		a.logf("Dirac → %d per %s (0x%02x): Antwort %s, jetzt %s", target, m.name, m.data[0], answer, fmtOpt(cur, set))
		if ok(cur, set) {
			return
		}
	}

	// Rückfallweg: DIRAC-Taste durchschalten (aus → Profil 1 → … → aus), höchstens einmal ganz herum
	presses := 1
	if names, _ := a.state.Get("eq_names").([]string); len(names) > 0 {
		for _, n := range names {
			if n != "" {
				presses++
			}
		}
	}
	presses = max(2, min(presses, 7))
	for i := 1; i <= presses; i++ {
		a.pressDiracKey()
		cur, set = a.queryEQ(2500 * time.Millisecond)
		a.logf("Dirac → %d per DIRAC-Taste durchschalten (%d×): jetzt %s", target, i, fmtOpt(cur, set))
		if ok(cur, set) {
			return
		}
	}
	a.rejected("eq_failed", 0x37, 0, "Dirac konnte nicht umgeschaltet werden. Details unter Einstellungen → Diagnose.")
}

func fmtOpt(v int, set bool) string {
	if !set {
		return "None"
	}
	return strconv.Itoa(v)
}

// ---- Befehle der Oberfläche ----

// intValue wandelt Zahlen aus JSON (Zahl oder Text) um.
func intValue(v any) (int, error) {
	switch x := v.(type) {
	case float64:
		return int(x), nil
	case int:
		return x, nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, badRequest(fmt.Sprintf("Ungültiger Wert: %q", x))
		}
		return n, nil
	}
	return 0, badRequest(fmt.Sprintf("Ungültiger Wert: %v", v))
}

// maxVolume: Obergrenze des SA30. Auf NET/USB gilt zusätzlich die maximale Streaming-Lautstärke (0x67),
// am echten Gerät beobachtet: Max. 75, auf NET aber bei 50 Schluss.
func (a *Amp) maxVolume() int {
	m, ok := a.state.Int("maxvol")
	if !ok || m == 0 {
		m = 99
	}
	if in, _ := a.state.Int("input"); in == 0x0B {
		if s, ok := a.state.Int("maxvol_stream"); ok && s > 0 {
			m = min(m, s)
		}
	}
	return min(m, 99)
}

func (a *Amp) command(action string, value any) error {
	if action != "refresh" {
		in, _ := a.state.Int("input")
		a.logf("Bedienung: %s %v (Eingang %s)", action, value, inputs[in])
	}
	num := func(lo, hi int) (int, error) {
		n, err := intValue(value)
		if err != nil {
			return 0, err
		}
		if n < lo || n > hi {
			return 0, badRequest(action)
		}
		return n, nil
	}
	tx := func(cc byte, data []byte) { a.send(cc, data, 0, false) }
	txQuiet := func(cc byte, data []byte) { a.send(cc, data, 0, true) }
	sval, _ := value.(string)

	switch action {
	case "power":
		switch sval {
		case "on":
			// Der SA30 (FW 1.72) lehnt 0x00/0x01 mit 0x85 ab, schaltet aber per RC5 ein -> Ablehnung nicht melden
			txQuiet(0x00, []byte{0x01})
			tx(0x08, []byte{0x10, rc5["power_on"]})
		case "off":
			txQuiet(0x00, []byte{0x00})
			tx(0x08, []byte{0x10, rc5["power_off"]}) // wie beim Einschalten: RC5 als verlässlicher Weg
		default:
			tx(0x00, []byte{0x02})
		}
		// Per RC5 gibt es keine Zustandsantwort: sofort und nach dem Umschalten nachfragen
		tx(0x00, []byte{0xF0})
		time.AfterFunc(1500*time.Millisecond, func() { a.send(0x00, []byte{0xF0}, 0, false) })
	case "volume":
		n, err := intValue(value)
		if err != nil {
			return err
		}
		tx(0x0D, []byte{byte(max(0, min(n, a.maxVolume())))})
	case "volup":
		tx(0x0D, []byte{0xF1})
	case "voldown":
		tx(0x0D, []byte{0xF2})
	case "mute":
		v := byte(2)
		if sval == "on" {
			v = 0
		} else if sval == "off" {
			v = 1
		}
		tx(0x0E, []byte{v})
	case "input":
		n, err := intValue(value)
		if err != nil {
			return err
		}
		if _, ok := inputs[n]; !ok {
			return badRequest(action)
		}
		tx(0x1D, []byte{byte(n)})
	case "balance":
		n, err := num(-12, 12)
		if err != nil {
			return err
		}
		if n >= 0 {
			tx(0x3B, []byte{byte(n)})
		} else {
			tx(0x3B, []byte{byte(0x80 | -n)})
		}
	case "brightness", "dac", "phono", "autoshutdown", "maxvol", "maxvol_stream":
		hi := map[string]int{"brightness": 2, "dac": 6, "phono": 1, "autoshutdown": 5, "maxvol": 99, "maxvol_stream": 99}[action]
		n, err := num(0, hi)
		if err != nil {
			return err
		}
		tx(settingsCC[action], []byte{byte(n)})
	case "roomeq":
		n, err := num(0, 6)
		if err != nil {
			return err
		}
		go a.setRoomEQ(n)
		return nil
	case "eq_read":
		go a.readRoomEQ()
		return nil
	case "direct":
		if in, _ := a.state.Int("input"); !analogDirect[in] {
			return badRequest("Analog Direct gibt es nur an analogen Eingängen")
		}
		code := rc5["direct_off"]
		if sval == "on" {
			code = rc5["direct_on"]
		}
		tx(0x08, []byte{0x10, code})
		tx(0x0F, []byte{0xF0})
	case "transport":
		code, ok := map[string]byte{"play": rc5["play"], "pause": rc5["pause"], "stop": rc5["stop"],
			"next": rc5["next"], "prev": rc5["prev"]}[sval]
		if !ok {
			return badRequest(action)
		}
		tx(0x08, []byte{0x10, code})
	case "refresh":
		a.queryAll()
		return nil
	default:
		return badRequest(action)
	}
	// Nach jeder Einstellung beim Gerät nachfragen, was jetzt wirklich eingestellt ist
	if cc, ok := settingsCC[action]; ok {
		a.send(cc, []byte{0xF0}, 0, false)
	}
	return nil
}

// ---- Diagnose ----

func (a *Amp) diag(lang string) string {
	en := lang == "en"
	tr := func(de, eng string) string {
		if en {
			return eng
		}
		return de
	}
	var b strings.Builder
	fmt.Fprintf(&b, tr("SA30 Remote %s (%s) – Diagnose %s\n", "SA30 Remote %s (%s) – diagnostics %s\n"), Version, Build, time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, tr("Gerät: %s  verbunden: %s\n\n", "Device: %s  connected: %s\n\n"), a.Host(), pyBool(a.state.Bool("connected")))
	b.WriteString(tr("Letzte Antwort je Befehl (21 Zone Cmd Answer Len Daten 0d):\n", "Last answer per command (21 Zone Cmd Answer Len Data 0d):\n"))
	ccs := make([]int, 0, len(queryNames))
	for cc := range queryNames {
		ccs = append(ccs, int(cc))
	}
	sort.Ints(ccs)
	a.dmu.Lock()
	for _, c := range ccs {
		cc := byte(c)
		status := "—"
		if a.noAnswer[cc] {
			status = tr("KEINE ANTWORT", "NO ANSWER")
		} else if raw, ok := a.lastRx[cc]; ok {
			status = raw
		}
		name := queryNames[cc]
		if n, ok := queryNamesEN[cc]; ok && en {
			name = n
		}
		fmt.Fprintf(&b, "  %02x %-20s %s\n", cc, name, status)
	}
	logs := a.log
	if len(logs) > 120 {
		logs = logs[len(logs)-120:]
	}
	logs = append([]string(nil), logs...)
	events := append([]string(nil), a.events...)
	a.dmu.Unlock()
	b.WriteString(tr("\nInterpretierter Zustand:\n", "\nInterpreted state:\n"))
	b.WriteString(a.state.JSONIndent())
	b.WriteString(tr("\n\nEreignisse: Bedienung, Dirac, Fehler (neueste unten):\n", "\n\nEvents: controls, Dirac, errors (newest last, entries in German):\n"))
	if len(events) == 0 {
		events = []string{"–"}
	}
	b.WriteString(strings.Join(events, "\n"))
	b.WriteString(tr("\n\nVerlauf (neueste unten):\n", "\n\nLog (newest last, entries in German):\n"))
	b.WriteString(strings.Join(logs, "\n"))
	return b.String()
}

func pyBool(v bool) string {
	if v {
		return "True"
	}
	return "False"
}

// stateJSON für /api/state und das erste Event.
func (a *Amp) stateJSON() []byte { return a.state.JSON() }
