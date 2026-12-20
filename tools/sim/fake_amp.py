import os, socket, threading, time
# Wie Dirac (0x37) umgeschaltet werden kann – das SH306E-Dokument widerspricht sich:
#   table   = 0x00–0x06 (Tabelle im Dokument)
#   example = nur 0xF1–0xF6 (Beispiel im Dokument), "aus" nur per DIRAC-Taste
#   rc5     = 0x37 wird immer abgelehnt, nur die DIRAC-Taste (RC5 16-30) schaltet weiter
EQ_MODE = os.environ.get("FAKE_EQ", "table")
EQ_SLOTS = 1  # Anzahl eingemessener Profile
# DIRAC-Taste wie am echten SA30: der erste Druck öffnet nur das Dirac-Menü im Display (ca. 5 s),
# weitere Drücke bei offenem Menü schalten weiter. FAKE_DIRAC_KEY=0: Taste ohne Wirkung.
menu_until = [0.0]
# Dirac je Eingang wie am echten SA30: die Abfrage 0x37 liefert den zuletzt gesetzten Wert (st[0x37]), nicht den des
# Eingangs. Ein DIRAC-Tastendruck holt den echten Wert des Eingangs; danach wirkt auch der direkte Befehl.
dirac_real = {}  # Eingang -> Profil (Standard 1)
dirac_synced = [False]
st = {0x00: 1, 0x01: 2, 0x02: 0, 0x0D: 10, 0x0E: 1, 0x1D: 0x09, 0x3B: 0, 0x61: 6, 0x37: 1, 0x59: 0,
      0x58: 1, 0x66: 75, 0x67: 50, 0x44: 1, 0x0F: 0, 0x5A: 1, 0x56: 45, 0x57: 38, 0x51: 0, 0x52: 0, 0x1C: 2}
NP = {0xF0: b"So What", 0xF1: b"Miles Davis", 0xF2: b"Kind of Blue", 0xF3: b"Spotify", 0xF4: bytes([1]), 0xF5: bytes([4])}

def resp(cc, data, ac=0):
    return bytes([0x21, 1, cc, ac, len(data)]) + bytes(data) + b"\r"

def handle(c):
    buf = b""
    while True:
        d = c.recv(1024)
        if not d: return
        buf += d
        while len(buf) >= 5 and buf[0] == 0x21:
            n = 5 + buf[3]
            if len(buf) < n: break
            zn, cc, dl, data = buf[1], buf[2], buf[3], buf[4:4 + buf[3]]; buf = buf[n:]
            q = data[0] == 0xF0 if data else False
            if cc in (0x0F, 0x44) and q and st[0x1D] == 0x0B:  # wie der echte SA30 auf NET/USB: nicht verfügbar
                c.send(resp(cc, [0x0B, 0x00] if cc == 0x0F else [0xF0], 0x85))
            elif cc == 0x5E: c.send(resp(cc, b"SA30"))
            elif cc == 0x30: c.send(resp(cc, b"ARCAM SA30"))
            elif cc == 0x04: c.send(resp(cc, [1, 0x48]))
            elif cc == 0x34: c.send(resp(cc, b"Wohnzimmer".ljust(120, b"\0")))
            elif cc == 0x55: c.send(resp(cc, [0, 180]))
            elif cc == 0x25: c.send(resp(cc, [0]))
            elif cc == 0x64: c.send(resp(cc, NP[data[0]]))
            elif cc == 0x08:
                if list(data) in ([0x10, 0x7B], [0x10, 0x7C]):  # RC5 Power On / Off
                    st[0x00] = 1 if data[1] == 0x7B else 0
                if list(data) == [0x10, 0x1E] and os.environ.get("FAKE_DIRAC_KEY", "1") == "1":  # DIRAC-Taste: aus -> 1 -> ... -> aus
                    inp = st[0x1D]
                    if time.time() < menu_until[0]:
                        dirac_real[inp] = (dirac_real.get(inp, 1) + 1) % (EQ_SLOTS + 1)
                    st[0x37] = dirac_real.get(inp, 1)
                    dirac_synced[0] = True
                    menu_until[0] = time.time() + 5
                c.send(resp(cc, data))
            elif cc == 0x00 and not q:  # wie der echte SA30 (FW 1.72): Ein/Aus nur per RC5, Setzbefehl -> 0x85
                c.send(resp(cc, [], 0x85))
            elif cc == 0x37 and not q:
                v = data[0]
                if EQ_MODE == "table" and v <= 6:
                    st[cc] = v
                elif EQ_MODE == "example" and 0xF1 <= v <= 0xF6:
                    st[cc] = v - 0xF0
                else:
                    c.send(resp(cc, [], 0x84 if EQ_MODE == "example" else 0x85)); continue
                if dirac_synced[0]:
                    dirac_real[st[0x1D]] = st[cc]
                c.send(resp(cc, [st[cc]]))
            elif cc in st:
                if not q:
                    v = data[0]
                    if cc == 0x0D and v == 0xF1: v = st[cc] + 1
                    elif cc == 0x0D and v == 0xF2: v = st[cc] - 1
                    elif cc == 0x0E and v == 2: v = 1 - st[cc]
                    elif cc == 0x0E and v == 0: v = 0
                    if cc == 0x0D:  # wie das echte Gerät: Grenze 0x66, auf NET zusätzlich 0x67
                        v = max(0, min(v, st[0x66], st[0x67] if st[0x1D] == 0x0B else 99))
                    if cc == 0x1D and v != st[cc]:
                        dirac_synced[0] = False  # anderer Eingang: Abfrage 0x37 zeigt weiter den alten Wert
                    st[cc] = v
                c.send(resp(cc, [st[cc]]))
            else: c.send(resp(cc, [], 0x83))

s = socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", 50000)); s.listen()
while True:
    c, _ = s.accept(); threading.Thread(target=handle, args=(c,), daemon=True).start()
