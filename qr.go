package main

// Kleiner QR-Code-Erzeuger für die Adresse im Startfenster: Byte-Modus, Fehlerkorrektur L, Version 1–6
// (bis 134 Zeichen). Aufbau nach ISO/IEC 18004, angelehnt an die Referenz von Project Nayuki.

var (
	qrDataCW  = [7]int{0, 19, 34, 55, 80, 108, 136} // Datenbytes gesamt
	qrECBytes = [7]int{0, 7, 10, 15, 20, 26, 18}    // Fehlerkorrektur-Bytes je Block
	qrBlocks  = [7]int{0, 1, 1, 1, 1, 1, 2}
	qrAlign   = [7]int{0, 0, 18, 22, 26, 30, 34} // Mitte des Ausrichtungsmusters (ab Version 2)
)

// qrEncode liefert die Module (true = dunkel) als [Zeile][Spalte] oder nil, wenn der Text zu lang ist.
func qrEncode(text string) [][]bool {
	data := []byte(text)
	ver := 0
	for v := 1; v <= 6; v++ {
		if len(data) <= qrDataCW[v]-2 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil
	}

	// Bitfolge: Modus 0100, Länge (8 Bit), Daten, Abschluss, Füllbytes
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, v>>uint(i)&1 == 1)
		}
	}
	put(4, 4)
	put(len(data), 8)
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := qrDataCW[ver] * 8
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	cw := make([]byte, qrDataCW[ver])
	for i, b := range bits {
		if b {
			cw[i/8] |= 0x80 >> uint(i%8)
		}
	}

	// Blöcke mit Reed-Solomon-Fehlerkorrektur, dann verschränken
	nb, ecn := qrBlocks[ver], qrECBytes[ver]
	per := len(cw) / nb
	div := rsDivisor(ecn)
	var all []byte
	for i := 0; i < per; i++ {
		for b := 0; b < nb; b++ {
			all = append(all, cw[b*per+i])
		}
	}
	ecs := make([][]byte, nb)
	for b := range ecs {
		ecs[b] = rsRemainder(cw[b*per:(b+1)*per], div)
	}
	for i := 0; i < ecn; i++ {
		for b := 0; b < nb; b++ {
			all = append(all, ecs[b][i])
		}
	}

	n := 17 + 4*ver
	q := &qr{n: n, m: grid(n), fn: grid(n)}
	q.functionPatterns(ver)
	q.placeData(all)
	best, bestScore := 0, -1
	for mask := 0; mask < 8; mask++ {
		q.applyMask(mask)
		q.formatBits(mask)
		if s := q.penalty(); bestScore < 0 || s < bestScore {
			best, bestScore = mask, s
		}
		q.applyMask(mask) // zurücknehmen (XOR)
	}
	q.applyMask(best)
	q.formatBits(best)
	return q.m
}

type qr struct {
	n     int
	m, fn [][]bool
}

func grid(n int) [][]bool {
	g := make([][]bool, n)
	for i := range g {
		g[i] = make([]bool, n)
	}
	return g
}

func (q *qr) set(x, y int, dark bool) { q.m[y][x], q.fn[y][x] = dark, true }

func (q *qr) functionPatterns(ver int) {
	n := q.n
	for i := 0; i < n; i++ { // Taktlinien
		q.set(6, i, i%2 == 0)
		q.set(i, 6, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} { // Suchmuster mit Rand
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := c[0]+dx, c[1]+dy
				if x >= 0 && x < n && y >= 0 && y < n {
					d := max(abs(dx), abs(dy))
					q.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	if a := qrAlign[ver]; a > 0 {
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				q.set(a+dx, a+dy, max(abs(dx), abs(dy)) != 1)
			}
		}
	}
	q.formatBits(0) // Platz reservieren
}

// formatBits: Fehlerkorrektur L (01) und Maske, BCH-gesichert, an beiden Stellen.
func (q *qr) formatBits(mask int) {
	data := 1<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	v := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return v>>uint(i)&1 == 1 }
	n := q.n
	for i := 0; i <= 5; i++ {
		q.set(8, i, bit(i))
	}
	q.set(8, 7, bit(6))
	q.set(8, 8, bit(7))
	q.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		q.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		q.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		q.set(8, n-15+i, bit(i))
	}
	q.set(8, n-8, true)
}

func (q *qr) placeData(data []byte) {
	n, i := q.n, 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < n; vert++ {
			for j := 0; j < 2; j++ {
				x, y := right-j, vert
				if (right+1)&2 == 0 {
					y = n - 1 - vert
				}
				if !q.fn[y][x] && i < len(data)*8 {
					q.m[y][x] = data[i>>3]>>uint(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (q *qr) applyMask(mask int) {
	for y := 0; y < q.n; y++ {
		for x := 0; x < q.n; x++ {
			var inv bool
			switch mask {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv && !q.fn[y][x] {
				q.m[y][x] = !q.m[y][x]
			}
		}
	}
}

// penalty: vereinfachte Bewertung (lange Reihen, 2×2-Flächen, Hell/Dunkel-Verhältnis) zur Wahl der Maske.
func (q *qr) penalty() int {
	n, p, dark := q.n, 0, 0
	for a := 0; a < n; a++ {
		for _, horiz := range []bool{true, false} {
			run, last := 0, false
			for b := 0; b < n; b++ {
				c := q.m[a][b]
				if !horiz {
					c = q.m[b][a]
				}
				if b > 0 && c == last {
					run++
					if run == 5 {
						p += 3
					} else if run > 5 {
						p++
					}
				} else {
					run, last = 1, c
				}
			}
		}
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if q.m[y][x] {
				dark++
			}
			if x < n-1 && y < n-1 {
				c := q.m[y][x]
				if c == q.m[y][x+1] && c == q.m[y+1][x] && c == q.m[y+1][x+1] {
					p += 3
				}
			}
		}
	}
	return p + abs(dark*20-n*n*10)/(n*n)*10
}

func rsDivisor(deg int) []byte {
	res := make([]byte, deg)
	res[deg-1] = 1
	root := byte(1)
	for i := 0; i < deg; i++ {
		for j := range res {
			res[j] = gfMul(res[j], root)
			if j+1 < len(res) {
				res[j] ^= res[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return res
}

func rsRemainder(data, div []byte) []byte {
	res := make([]byte, len(div))
	for _, b := range data {
		f := b ^ res[0]
		copy(res, res[1:])
		res[len(res)-1] = 0
		for i := range res {
			res[i] ^= gfMul(div[i], f)
		}
	}
	return res
}

func gfMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= int(y>>uint(i)&1) * int(x)
	}
	return byte(z)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// qrTerminal zeichnet den Code mit Halbblöcken und festen Farben (Schwarz auf Weiß), unabhängig vom Farbschema
// des Terminals. Zwei Modulzeilen pro Textzeile, 2 Module Ruhezone.
func qrTerminal(m [][]bool, indent string) string {
	const quiet = 2
	n := len(m)
	at := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < n && y < n && m[y][x]
	}
	color := func(dark bool, fg bool) string {
		switch {
		case dark && fg:
			return "30"
		case dark:
			return "40"
		case fg:
			return "97"
		default:
			return "107"
		}
	}
	var out []byte
	size := n + 2*quiet
	for y := 0; y < size; y += 2 {
		out = append(out, indent...)
		for x := 0; x < size; x++ {
			out = append(out, "\x1b["+color(at(x, y), true)+";"+color(at(x, y+1), false)+"m▀"...)
		}
		out = append(out, "\x1b[0m\n"...)
	}
	return string(out)
}
