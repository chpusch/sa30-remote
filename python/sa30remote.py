#!/usr/bin/env python3
"""
SA30 Remote – schlanke Web-Fernbedienung für den Arcam SA30.

Start:   python3 sa30remote.py            (danach http://localhost:8030 öffnen)
Optionen: --port 8030  --host 192.168.1.50  (IP des Verstärkers, sonst Suche im Netz)

Umgebungsvariablen (z. B. für Docker/Coolify):
  SA30_HOST            IP des Verstärkers
  SA30_PORT            Port der Web-Oberfläche (Standard 8030)
  SA30_CONFIG          Pfad der Einstellungsdatei (Standard ~/.sa30remote.json)
  SA30_ADVERTISE_HOST  Adresse, unter der der Verstärker diesen Server erreicht (für https-Radio),
                       z. B. 192.168.1.20 oder 192.168.1.20:8030 (mit Port, falls nach außen ein anderer)
  SA30_SCAN_SUBNETS    Netze für die Gerätesuche, z. B. 192.168.1.0/24 (Standard: eigenes Netz;
                       im Docker-Bridge-Netz sonst das /24 von SA30_ADVERTISE_HOST bzw. SA30_HOST)
  SA30_IDLE_DISCONNECT Sekunden ohne offene Oberfläche, nach denen die Verbindung zum SA30 getrennt wird,
                       damit er in den Standby gehen kann (Standard 60, 0 = immer verbunden bleiben)
  SA30_STREAM_PROXY    1 = https-Radiostreams über diesen Server an den Verstärker weiterreichen
                       (Standard: aus, der Verstärker holt alle Streams selbst)
  SA30_USER / SA30_PASSWORD  optionaler Passwortschutz (HTTP Basic Auth)

Keine Abhängigkeiten, nur Python 3.8+.
Protokoll: Arcam "SH306E – IP/Serial programming interface for the SA30", TCP-Port 50000.
"""
import argparse
import base64
import hashlib
import hmac
import collections
import concurrent.futures
import ipaddress
import itertools
import json
import os
import queue
import re
import signal
import ssl
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from xml.sax.saxutils import escape as xesc
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

AMP_PORT = 50000
# Kommt so lange keine einzige Antwort (trotz Abfrage alle 10 s), gilt der Verstärker als weg.
# Nötig, weil ein am Netzschalter ausgeschalteter SA30 die TCP-Verbindung nicht abmeldet.
ALIVE_TIMEOUT = 15
# Ist so lange keine Oberfläche offen, wird die Verbindung zum SA30 getrennt (0 = nie trennen).
# Grund: Ständige Abfragen halten den SA30 wach, er geht dann nicht in den Standby.
IDLE_DISCONNECT = int(os.environ.get("SA30_IDLE_DISCONNECT") or 60)
CONFIG = os.environ.get("SA30_CONFIG") or os.path.join(os.path.expanduser("~"), ".sa30remote.json")
CFG_LOCK = threading.Lock()
HTTP_PORT = 8030
# Bei jeder Änderung erhöhen. BUILD ändert sich automatisch mit jeder geänderten Datei:
# offene Browser vergleichen ihn mit dem Server und laden nach einem Deployment neu.
VERSION = "1.8.1"
with open(os.path.abspath(__file__), "rb") as _f:
    BUILD = hashlib.sha256(_f.read()).hexdigest()[:8]
ADVERTISE_HOST = os.environ.get("SA30_ADVERTISE_HOST", "").strip()
# Standard: Der SA30 holt auch https-Streams selbst. 1 = https-Streams über diesen Server weiterreichen.
STREAM_PROXY = os.environ.get("SA30_STREAM_PROXY", "").strip().lower() in ("1", "true", "yes", "ja", "on")
AUTH_USER = os.environ.get("SA30_USER", "sa30")
AUTH_PASS = os.environ.get("SA30_PASSWORD", "")


def load_cfg():
    try:
        with open(CONFIG) as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


def update_cfg(**kw):
    with CFG_LOCK:
        data = load_cfg()
        data.update(kw)
        try:
            os.makedirs(os.path.dirname(CONFIG) or ".", exist_ok=True)
        except OSError:
            pass
        try:
            tmp = CONFIG + ".tmp"
            with open(tmp, "w") as f:
                json.dump(data, f, indent=1, ensure_ascii=False)
            os.replace(tmp, CONFIG)
        except OSError as e:
            print(f"[SA30] Konnte Einstellungen nicht speichern: {e}")

INPUTS = {0x01: "PHONO", 0x02: "AUX", 0x03: "PVR", 0x04: "AV", 0x05: "STB", 0x06: "CD",
          0x07: "BD", 0x08: "SAT", 0x09: "GAME", 0x0B: "NET/USB", 0x0D: "ARC"}
SAMPLE_RATES = ["32 kHz", "44.1 kHz", "48 kHz", "88.2 kHz", "96 kHz", "176.4 kHz", "192 kHz", "", ""]
ENCODERS = ["", "MP3", "WMA", "Ogg", "FLAC", "WAV", "AIFF", "RealAudio", "MPEG", "PLS", "WPL",
            "MP4/AAC", "DSD", "Opus", "Sirius", "MQA"]
RC5 = {"play": 0x35, "pause": 0x30, "stop": 0x36, "next": 0x0B, "prev": 0x21,
       "power_on": 0x7B, "power_off": 0x7C, "direct_on": 0x4E, "direct_off": 0x4F}


def keepalive(sock):
    """TCP-Keepalive, damit auch das Betriebssystem eine tote Verbindung bemerkt."""
    try:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE, 1)
        for opt, val in (("TCP_KEEPIDLE", 10), ("TCP_KEEPINTVL", 5), ("TCP_KEEPCNT", 3)):
            if hasattr(socket, opt):
                sock.setsockopt(socket.IPPROTO_TCP, getattr(socket, opt), val)
    except OSError:
        pass


def frame(cc, data, zone=1):
    data = list(data)
    return bytes([0x21, zone, cc, len(data)] + data + [0x0D])


def split_frames(buf):
    """Zerlegt Antworten <21 Zn Cc Ac Dl Data.. 0D>. Gibt (frames, rest) zurück."""
    out = []
    while True:
        i = buf.find(b"!")
        if i < 0:
            return out, b""
        buf = buf[i:]
        if len(buf) < 5:
            return out, buf
        total = 6 + buf[4]
        if len(buf) < total:
            return out, buf
        if buf[total - 1] != 0x0D:
            buf = buf[1:]
            continue
        out.append((buf[1], buf[2], buf[3], bytes(buf[5:total - 1])))
        buf = buf[total:]


def frame_hex(zn, cc, ac, data):
    return bytes([0x21, zn, cc, ac, len(data)]).hex(" ") + (" " + data.hex(" ") if data else "") + " 0d"


def text(data):
    return data.replace(b"\x00", b"").decode("utf-8", "replace").strip()


QUERY_NAMES = {0x00: "Power", 0x01: "Display", 0x02: "Kopfhörer", 0x04: "Firmware", 0x0D: "Lautstärke",
               0x0E: "Mute", 0x0F: "Direct", 0x1C: "Netzwerk-Wiedergabe", 0x1D: "Eingang", 0x25: "Heartbeat",
               0x30: "Gerätename", 0x34: "Dirac-Namen", 0x37: "Dirac/Raum-EQ", 0x3B: "Balance",
               0x44: "Samplerate", 0x51: "DC-Offset", 0x52: "Kurzschluss", 0x55: "Standby-Timer",
               0x56: "Temp. Lifter", 0x57: "Temp. Endstufe", 0x58: "Auto-Standby", 0x59: "Phono MM/MC",
               0x5A: "Signal", 0x5E: "Modell", 0x61: "DAC-Filter", 0x64: "Now Playing", 0x66: "Max. Lautstärke",
               0x08: "RC5"}
# Werte, die der SA30 nur im eingeschalteten Zustand verlässlich meldet. Im Standby kommen keine oder
# Platzhalterwerte (z. B. Auto-Standby 0 = "Aus"), deshalb werden sie dann ignoriert und verworfen.
POWER_DEPENDENT = {0x01: "brightness", 0x02: "headphones", 0x0F: "direct", 0x37: "roomeq", 0x3B: "balance",
                   0x44: "samplerate", 0x56: "temp_lifter", 0x57: "temp_output", 0x58: "autoshutdown",
                   0x59: "phono", 0x5A: "input_present", 0x61: "dac", 0x66: "maxvol"}
ANSWER_CODES = {0x82: "Zone ungültig", 0x83: "Befehl unbekannt", 0x84: "Wert nicht erkannt",
                0x85: "gerade nicht möglich (z. B. Setup-Menü offen)", 0x86: "falsche Datenlänge"}
SETTINGS_CC = {"brightness": 0x01, "dac": 0x61, "roomeq": 0x37, "phono": 0x59, "autoshutdown": 0x58,
               "maxvol": 0x66, "balance": 0x3B, "input": 0x1D}


class Amp:
    def __init__(self):
        self.host = None
        self.gen = 0
        self.sock = None
        self.subs = []
        self.subs_lock = threading.Lock()
        self.np_sub = None
        self.state = {"connected": False, "host": None, "app_version": VERSION, "build": BUILD}
        # Befehle werden nacheinander geschickt: erst wenn die Antwort da ist (oder nach Timeout) kommt der nächste.
        self.outq = queue.PriorityQueue()
        self.seq = itertools.count()
        self.wait_cc = None
        self.got = threading.Event()
        self.log = collections.deque(maxlen=400)
        self.last_rx = {}       # cc -> letzte Antwort (hex)
        self.no_answer = set()  # cc ohne Antwort
        self.pending = set()
        self.pend_lock = threading.Lock()
        self.last_demand = time.time()  # letzte Anfrage von Oberfläche oder Skript
        self.wait_user = False      # wartet gerade auf die Antwort zu einem Bedienbefehl
        self.last_ac = {}           # cc -> letzter Antwort-Code
        self.quiet = set()          # cc, deren Ablehnung gerade nicht gemeldet werden soll
        self.eq_event = threading.Event()
        self.eq_lock = threading.Lock()
        self.eq_method = {}         # "aus"/"Profil" -> Weg, mit dem Dirac zuletzt erfolgreich umgeschaltet wurde
        threading.Thread(target=self._run, daemon=True).start()
        threading.Thread(target=self._writer, daemon=True).start()

    # ---- state & subscribers ----
    def publish(self, **patch):
        changed = {k: v for k, v in patch.items() if self.state.get(k, object()) != v}
        if not changed:
            return
        self.state.update(changed)
        msg = json.dumps(changed)
        with self.subs_lock:
            for q in self.subs:
                q.put(msg)

    def touch(self):
        self.last_demand = time.time()

    def wanted(self):
        """Verbindung nur halten, solange jemand die Oberfläche offen hat oder gerade etwas angefragt hat."""
        return IDLE_DISCONNECT <= 0 or bool(self.subs) or time.time() - self.last_demand < IDLE_DISCONNECT

    def ensure_connected(self, timeout=6):
        """Für Befehle aus Skripten: bei Bedarf erst verbinden und kurz warten."""
        self.touch()
        end = time.time() + timeout
        while not (self.sock and self.state.get("connected")) and time.time() < end:
            time.sleep(0.1)

    def subscribe(self):
        q = queue.Queue()
        with self.subs_lock:
            self.subs.append(q)
        return q

    def unsubscribe(self, q):
        with self.subs_lock:
            if q in self.subs:
                self.subs.remove(q)
        self.touch()  # Ruhezeit läuft ab dem Schließen der letzten Seite

    # ---- connection ----
    def set_host(self, host):
        self.host = host
        self.gen += 1
        self.publish(conn_error=None)
        update_cfg(host=host)
        s = self.sock
        if s:
            try:
                s.close()
            except OSError:
                pass

    def send(self, cc, data, prio=1, quiet=False):
        """prio 0 = Bedienung (zuerst), 1 = Abfragen."""
        if not self.sock:
            return False
        key = (cc, tuple(data))
        if prio == 1:
            with self.pend_lock:
                if key in self.pending:
                    return True
                self.pending.add(key)
        self.outq.put((prio, next(self.seq), cc, list(data), quiet))
        return True

    def _writer(self):
        while True:
            prio, _, cc, data, quiet = self.outq.get()
            if prio == 1:
                with self.pend_lock:
                    self.pending.discard((cc, tuple(data)))
            s = self.sock
            if not s:
                continue
            answered = False
            for attempt in range(2):
                self.wait_cc = cc
                self.wait_user = prio == 0 and not quiet and bool(data) and data[0] != 0xF0
                self.got.clear()
                if cc == 0x64:
                    self.np_sub = data[0]
                raw = frame(cc, data)
                try:
                    s.sendall(raw)
                except OSError:
                    break
                self.log.append(f"{time.strftime('%H:%M:%S')} → {raw.hex(' ')}")
                if self.got.wait(1.2):
                    answered = True
                    break
                if cc == 0x64 or data[0] != 0xF0:
                    break  # Setzbefehle nicht doppelt senden
            self.wait_cc = None
            if answered:
                self.no_answer.discard(cc)
            else:
                self.no_answer.add(cc)
                self.log.append(f"{time.strftime('%H:%M:%S')} ✕ keine Antwort auf {cc:02x} ({QUERY_NAMES.get(cc, '?')})")

    def _run(self):
        while True:
            host, gen = self.host, self.gen
            if not host:
                time.sleep(0.3)
                continue
            if not self.wanted():
                if not self.state.get("idle"):
                    self.log.append(f"{time.strftime('%H:%M:%S')} Ruhemodus: keine Oberfläche offen, Verbindung zum SA30 getrennt")
                    self.publish(idle=True, connected=False, power=None, conn_error=None)
                time.sleep(0.5)
                continue
            s, retry_wait = None, 0
            try:
                self.publish(host=host, idle=False)
                s = socket.create_connection((host, AMP_PORT), timeout=3)
                s.settimeout(0.5)
                keepalive(s)
                self.sock = s
                self.query_all()
                buf, last_poll, last_np, last_full = b"", time.time(), 0, time.time()
                last_rx = time.time()
                while self.gen == gen and self.wanted():
                    if time.time() - last_rx > ALIVE_TIMEOUT:
                        raise ConnectionError(f"keine Antwort seit {ALIVE_TIMEOUT} s (Verstärker ausgeschaltet?)")
                    try:
                        chunk = s.recv(4096)
                        if not chunk:
                            raise ConnectionError("Verbindung vom Verstärker beendet")
                        frames, buf = split_frames(buf + chunk)
                        if frames:
                            last_rx = time.time()
                            # Erst als verbunden melden, wenn der Verstärker wirklich antwortet
                            self.publish(connected=True, conn_error=None)
                        for zn, cc, ac, data in frames:
                            raw = frame_hex(zn, cc, ac, data)
                            self.log.append(f"{time.strftime('%H:%M:%S')} ← {raw}")
                            self.last_rx[cc] = raw
                            self.last_ac[cc] = ac
                            if cc == self.wait_cc:
                                if ac != 0 and self.wait_user and cc not in self.quiet:
                                    self.rejected(cc, ac)
                                self.got.set()
                            if zn == 1:
                                self.handle(cc, ac, data)
                    except socket.timeout:
                        pass
                    now = time.time()
                    busy = self.outq.qsize() > 10
                    if now - last_full > 60 and not busy:
                        last_full = now
                        self.query_all()  # Einstellungen regelmäßig neu lesen (Änderungen am Gerätemenü)
                    if now - last_poll > 10 and not busy:
                        last_poll = now
                        for cc in (0x00, 0x0D, 0x0E, 0x1D, 0x25):
                            self.send(cc, [0xF0])
                    if not busy and self.state.get("power") and self.state.get("input") == 0x0B and now - last_np > 3:
                        last_np = now
                        self.send(0x1C, [0xF0])
                        for sub in (0xF0, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5):
                            self.send(0x64, [sub])
            except OSError as e:
                # eigene Meldungen (ohne errno) zeigen, Systemfehler (Timeout, refused, no route) zusammenfassen
                msg = str(e) if e.errno is None and str(e) and not isinstance(e, socket.timeout) else "Verstärker nicht erreichbar"
                if self.state.get("conn_error") != msg:
                    print(f"[SA30] Verbindung zu {host}: {msg} ({e!r})")
                    self.log.append(f"{time.strftime('%H:%M:%S')} ✕ Verbindung: {msg}")
                if self.gen == gen:
                    self.publish(conn_error=msg)
                retry_wait = 3
            finally:
                self.sock = None
                while not self.outq.empty():
                    try:
                        self.outq.get_nowait()
                    except queue.Empty:
                        break
                with self.pend_lock:
                    self.pending.clear()
                if s:
                    try:
                        s.close()
                    except OSError:
                        pass
                # alte Werte nicht als aktuell anzeigen, bis der Verstärker wieder antwortet
                self.publish(connected=False, power=None)
            if self.gen == gen and retry_wait:
                time.sleep(retry_wait)

    def query_all(self):
        for cc in (0x5E, 0x00, 0x0D, 0x0E, 0x1D, 0x3B, 0x01, 0x61, 0x37, 0x34, 0x59, 0x58,
                   0x66, 0x44, 0x02, 0x0F, 0x5A, 0x56, 0x57, 0x51, 0x52, 0x55):
            self.send(cc, [0xF0])
        self.send(0x04, [0xF0])
        self.send(0x30, [0xF3])

    # ---- responses ----
    def rejected(self, cc, ac, text=None):
        """Ablehnung eines Bedienbefehls an die Oberfläche melden."""
        msg = text or f"SA30 hat „{QUERY_NAMES.get(cc, hex(cc))}“ abgelehnt: {ANSWER_CODES.get(ac, f'Code 0x{ac:02x}')}"
        self.log.append(f"{time.strftime('%H:%M:%S')} ✕ {msg}")
        self.publish(cmd_error={"msg": msg, "t": time.time()})

    def _query_eq(self, timeout=2.5):
        self.eq_event.clear()
        self.send(0x37, [0xF0], prio=0)
        self.eq_event.wait(timeout)
        return self.state.get("roomeq")

    def _set_roomeq(self, target):
        """Dirac umschalten. Das SH306E-Dokument widerspricht sich (Tabelle 0x00–0x06, Beispiel 0xF1),
        deshalb werden die Wege nacheinander probiert und der erfolgreiche gemerkt."""
        ok = (lambda v: v in (0, 0x0A)) if target == 0 else (lambda v: v == target)
        methods = [("Tabelle", [target])]
        if target:
            methods.append(("Beispiel", [0xF0 + target]))
        kind = "Profil" if target else "aus"
        known = self.eq_method.get(kind)
        methods.sort(key=lambda m: m[0] != known)
        if known == "DIRAC-Taste":
            methods = []  # direkte Befehle haben schon einmal nicht funktioniert
        with self.eq_lock:
            self.publish(eq_busy=True)
            self.quiet.add(0x37)
            try:
                for name, data in methods:
                    self.eq_event.clear()
                    self.last_ac.pop(0x37, None)
                    self.send(0x37, data, prio=0)
                    self.eq_event.wait(2.5)
                    ac = self.last_ac.get(0x37)
                    cur = self._query_eq()
                    self.log.append(f"{time.strftime('%H:%M:%S')} Dirac → {target} per {name} (0x{data[0]:02x}): "
                                    f"Antwort {'keine' if ac is None else f'0x{ac:02x}'}, jetzt {cur}")
                    if ok(cur):
                        self.eq_method[kind] = name
                        return
                # Rückfallweg: DIRAC-Taste der Fernbedienung (RC5 16-30) drücken, bis das Profil stimmt
                for i in range(8):
                    self.send(0x08, [0x10, 0x1E], prio=0)
                    time.sleep(0.8)
                    cur = self._query_eq()
                    self.log.append(f"{time.strftime('%H:%M:%S')} Dirac → {target} per DIRAC-Taste ({i + 1}×): jetzt {cur}")
                    if ok(cur):
                        self.eq_method[kind] = "DIRAC-Taste"
                        return
                self.rejected(0x37, 0, "Dirac konnte nicht umgeschaltet werden. Details unter Einstellungen → Diagnose.")
            finally:
                self.quiet.discard(0x37)
                self.publish(eq_busy=False)

    def handle(self, cc, ac, d):
        try:
            self._handle(cc, ac, d)
        finally:
            if cc == 0x37:
                self.eq_event.set()  # erst nach dem Speichern des neuen Werts

    def _handle(self, cc, ac, d):
        if cc == 0x64:
            sub = self.np_sub
            if ac != 0 or sub is None:
                return
            key = {0xF0: "np_title", 0xF1: "np_artist", 0xF2: "np_album", 0xF3: "np_app"}.get(sub)
            if key:
                self.publish(**{key: text(d)})
            elif sub == 0xF4 and d:
                self.publish(np_rate=SAMPLE_RATES[d[0]] if d[0] < len(SAMPLE_RATES) else "")
            elif sub == 0xF5 and d:
                self.publish(np_encoder=ENCODERS[d[0]] if d[0] < len(ENCODERS) else "")
            return
        if ac != 0 or not d:
            if cc == 0x1C and ac == 0x85:
                self.publish(net_status=None)
            return
        v = d[-1]
        if cc in POWER_DEPENDENT and self.state.get("power") is not True:
            return  # im Standby nicht verlässlich (siehe POWER_DEPENDENT)
        if cc == 0x00:
            was_on = self.state.get("power")
            self.publish(power=v == 1)
            if v == 1 and not was_on:
                self.query_all()
            elif v != 1:
                self.publish(**{k: None for k in POWER_DEPENDENT.values()})
        elif cc == 0x01: self.publish(brightness=v)
        elif cc == 0x02: self.publish(headphones=v == 1)
        elif cc == 0x04:
            if len(d) >= 3 and d[0] == 0xF0:
                self.publish(version=f"{d[1]}.{d[2]:02d}")
            elif len(d) == 2:
                self.publish(version=f"{d[0]}.{d[1]:02d}")
        elif cc == 0x0D: self.publish(volume=v)
        elif cc == 0x0E: self.publish(mute=v == 0)
        elif cc == 0x0F: self.publish(direct=v == 1)
        elif cc == 0x1C: self.publish(net_status=v)
        elif cc == 0x1D:
            src = v & 0x0F if v != 0x0B and v != 0x0D else v
            self.publish(input=src, proc_mode=bool(v & 0x10))
            if src != 0x0B:
                self.publish(radio=None)
                self.publish(np_title="", np_artist="", np_album="", np_app="", np_rate="", np_encoder="", net_status=None)
        elif cc == 0x30: self.publish(name=text(d))
        elif cc == 0x34:
            names = [text(d[i:i + 20]) for i in range(0, len(d), 20)]
            self.publish(eq_names=names)
        elif cc == 0x37: self.publish(roomeq=v)
        elif cc == 0x3B: self.publish(balance=-(v & 0x7F) if v & 0x80 else v)
        elif cc == 0x44: self.publish(samplerate=SAMPLE_RATES[v] if v < len(SAMPLE_RATES) else "")
        elif cc == 0x51: self.publish(dc_offset=v == 1)
        elif cc == 0x52: self.publish(short_circuit=v == 1)
        elif cc == 0x55 and len(d) >= 2: self.publish(timeout_min=d[0] << 8 | d[1])
        elif cc == 0x56: self.publish(temp_lifter=v)
        elif cc == 0x57: self.publish(temp_output=v)
        elif cc == 0x58: self.publish(autoshutdown=v)
        elif cc == 0x59: self.publish(phono=v)
        elif cc == 0x5A: self.publish(input_present=v == 1)
        elif cc == 0x5E: self.publish(model=text(d))
        elif cc == 0x61: self.publish(dac=v)
        elif cc == 0x66: self.publish(maxvol=v)

    # ---- commands from the UI ----
    def command(self, action, value=None):
        def num(lo, hi):
            n = int(value)
            if not lo <= n <= hi:
                raise ValueError(action)
            return n

        def tx(cc, data, quiet=False):
            self.send(cc, data, prio=0, quiet=quiet)

        if action == "power":
            if value == "on":
                # Der SA30 (FW 1.72) lehnt 0x00/0x01 mit 0x85 ab, schaltet aber per RC5 ein -> Ablehnung nicht melden
                tx(0x00, [0x01], quiet=True)
                tx(0x08, [0x10, RC5["power_on"]])
            elif value == "off":
                tx(0x00, [0x00], quiet=True)
                tx(0x08, [0x10, RC5["power_off"]])  # wie beim Einschalten: RC5 als verlässlicher Weg
            else:
                tx(0x00, [0x02])
            # Per RC5 gibt es keine Zustandsantwort: sofort und nach dem Umschalten nachfragen
            tx(0x00, [0xF0])
            threading.Timer(1.5, lambda: self.send(0x00, [0xF0], prio=0)).start()
        elif action == "volume":
            n = max(0, min(int(value), self.state.get("maxvol") or 99, 99))
            tx(0x0D, [n])
        elif action == "volup": tx(0x0D, [0xF1])
        elif action == "voldown": tx(0x0D, [0xF2])
        elif action == "mute": tx(0x0E, [{"on": 0, "off": 1}.get(value, 2)])
        elif action == "input":
            n = int(value)
            if n not in INPUTS:
                raise ValueError(action)
            tx(0x1D, [n])
        elif action == "balance":
            n = num(-12, 12)
            tx(0x3B, [n if n >= 0 else 0x80 | -n])
        elif action == "brightness": tx(0x01, [num(0, 2)])
        elif action == "dac": tx(0x61, [num(0, 6)])
        elif action == "roomeq":
            target = num(0, 6)
            threading.Thread(target=self._set_roomeq, args=(target,), daemon=True).start()
            return
        elif action == "phono": tx(0x59, [num(0, 1)])
        elif action == "autoshutdown": tx(0x58, [num(0, 5)])
        elif action == "maxvol": tx(0x66, [num(0, 99)])
        elif action == "direct":
            tx(0x08, [0x10, RC5["direct_on" if value == "on" else "direct_off"]])
            tx(0x0F, [0xF0])
        elif action == "transport" and value in ("play", "pause", "stop", "next", "prev"):
            tx(0x08, [0x10, RC5[value]])
        elif action == "refresh":
            self.query_all()
            return
        else:
            raise ValueError(action)
        # Nach jeder Einstellung beim Gerät nachfragen, was jetzt wirklich eingestellt ist
        if action in SETTINGS_CC:
            self.send(SETTINGS_CC[action], [0xF0], prio=0)

    def diag(self):
        lines = [f"SA30 Remote {VERSION} ({BUILD}) – Diagnose {time.strftime('%Y-%m-%d %H:%M:%S')}",
                 f"Gerät: {self.host}  verbunden: {self.state.get('connected')}", "",
                 "Letzte Antwort je Befehl (21 Zone Cmd Answer Len Daten 0d):"]
        for cc in sorted(QUERY_NAMES):
            raw = self.last_rx.get(cc)
            status = "KEINE ANTWORT" if cc in self.no_answer else (raw or "—")
            lines.append(f"  {cc:02x} {QUERY_NAMES[cc]:<20} {status}")
        lines += ["", "Interpretierter Zustand:", json.dumps(self.state, ensure_ascii=False, indent=1),
                  "", "Verlauf (neueste unten):"] + list(self.log)[-120:]
        return "\n".join(lines)


# ---- network discovery ----
def local_ipv4s():
    ips = set()
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.connect(("10.255.255.255", 1))
        ips.add(s.getsockname()[0])
        s.close()
    except OSError:
        pass
    try:
        ips.update(socket.gethostbyname_ex(socket.gethostname())[2])
    except OSError:
        pass
    return [ip for ip in ips if not ip.startswith("127.")]


def probe(ip):
    try:
        with socket.create_connection((ip, AMP_PORT), timeout=0.6) as s:
            s.settimeout(0.4)
            s.sendall(frame(0x5E, [0xF0]) + frame(0x30, [0xF3]))
            buf, model, name, end = b"", None, None, time.time() + 2
            while time.time() < end and (model is None or name is None):
                try:
                    chunk = s.recv(1024)
                except socket.timeout:
                    continue
                if not chunk:
                    break
                frames, buf = split_frames(buf + chunk)
                for zn, cc, ac, d in frames:
                    if cc == 0x5E and ac == 0:
                        model = text(d)
                    elif cc == 0x30 and ac == 0:
                        name = text(d)
            return {"ip": ip, "model": model or "Unbekanntes Gerät (Port 50000)", "name": name or ""}
    except OSError:
        return None


def scan_networks(current=None):
    """Netze für die Gerätesuche. Im Docker-Bridge-Netz ist die eigene IP 172.x, deshalb bevorzugt
    SA30_SCAN_SUBNETS, sonst das /24 der bekannten LAN-Adressen."""
    nets = []
    for item in os.environ.get("SA30_SCAN_SUBNETS", "").split(","):
        try:
            nets.append(ipaddress.ip_network(item.strip(), strict=False))
        except ValueError:
            pass
    if not nets:
        for ip in (ADVERTISE_HOST.split(":")[0], current):
            try:
                nets.append(ipaddress.ip_network(f"{ipaddress.ip_address(ip)}/24", strict=False))
            except ValueError:
                pass
    if not nets or (os.environ.get("SA30_SCAN_SUBNETS") is None and not ADVERTISE_HOST):
        nets += [ipaddress.ip_network(ip + "/24", strict=False) for ip in local_ipv4s()]
    return [n for n in dict.fromkeys(nets) if n.version == 4 and n.num_addresses <= 4096]


def scan(current=None, current_state=None):
    hosts, own = set(), set(local_ipv4s())
    for net in scan_networks(current):
        hosts.update(str(h) for h in net.hosts() if str(h) not in own)
    found = []
    if current and current_state and current_state.get("connected"):
        hosts.discard(current)
        found.append({"ip": current, "model": current_state.get("model") or "SA30",
                      "name": current_state.get("name") or ""})
    with concurrent.futures.ThreadPoolExecutor(max_workers=96) as ex:
        for r in ex.map(probe, sorted(hosts)):
            if r:
                found.append(r)
    return found



# ---- Webradio über UPnP/DLNA (der Streaming-Teil des SA30 ist ein UPnP-Renderer) ----
AVT = "urn:schemas-upnp-org:service:AVTransport:1"
UA = "SA30Remote/1.0"
MIME = {"MP3": "audio/mpeg", "AAC": "audio/aac", "AAC+": "audio/aac", "OGG": "application/ogg",
        "FLAC": "audio/flac", "OPUS": "audio/ogg"}
PLAYLIST_TYPES = ("audio/x-mpegurl", "audio/mpegurl", "application/x-mpegurl", "audio/x-scpls",
                  "application/pls+xml", "application/xspf+xml")
RB_SERVERS = ["de1", "de2", "fi1", "nl1", "at1"]


def http_get(url, timeout=6, maxbytes=200000):
    req = urllib.request.Request(url, headers={"User-Agent": UA})
    with urllib.request.urlopen(req, timeout=timeout, context=ssl.create_default_context()) as r:
        return r.read(maxbytes), r.headers.get("Content-Type", ""), r.geturl()


def resolve_stream(url):
    """Löst .m3u/.pls-Playlists auf und ermittelt den Content-Type des Streams."""
    for _ in range(4):
        req = urllib.request.Request(url, headers={"User-Agent": UA, "Icy-MetaData": "0"})
        with urllib.request.urlopen(req, timeout=8) as r:
            ctype = (r.headers.get("Content-Type") or "").split(";")[0].strip().lower()
            final = r.geturl()
            path = urllib.parse.urlparse(final).path.lower()
            if ctype not in PLAYLIST_TYPES and not path.endswith((".m3u", ".pls")):
                return final, ctype
            body = r.read(65536).decode("utf-8", "replace")
        nxt = None
        for line in body.splitlines():
            line = line.strip()
            if line.lower().startswith("file") and "=" in line:
                line = line.split("=", 1)[1].strip()
            if line.startswith(("http://", "https://")):
                nxt = line
                break
        if not nxt:
            raise RuntimeError("Die Playlist des Senders enthält keinen Stream")
        url = nxt
    return url, ""


def local_ip_for(host):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect((host, 1))
        return s.getsockname()[0]
    finally:
        s.close()


def ssdp_locations(host, timeout=2.5):
    tpl = 'M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: "ssdp:discover"\r\nMX: 2\r\nST: {}\r\n\r\n'
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_UDP)
    s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 2)
    s.settimeout(0.3)
    for st in (AVT, "urn:schemas-upnp-org:device:MediaRenderer:1", "ssdp:all"):
        for dest in ((host, 1900), ("239.255.255.250", 1900)):
            try:
                s.sendto(tpl.format(st).encode(), dest)
            except OSError:
                pass
    locs, end = [], time.time() + timeout
    while time.time() < end:
        try:
            data, addr = s.recvfrom(65535)
        except socket.timeout:
            continue
        except OSError:
            break
        for line in data.decode("utf-8", "replace").split("\r\n"):
            if line.lower().startswith("location:"):
                loc = line.split(":", 1)[1].strip()
                if urllib.parse.urlparse(loc).hostname == host and loc not in locs:
                    locs.append(loc)
    s.close()
    return locs


def find_avtransport(loc):
    body, _, final = http_get(loc, timeout=4)
    root = ET.fromstring(body)
    base = next((e.text.strip() for e in root.iter() if e.tag.endswith("URLBase") and e.text and e.text.strip()), final)
    for svc in root.iter():
        if not svc.tag.endswith("}service") and svc.tag != "service":
            continue
        f = {c.tag.split("}")[-1]: (c.text or "").strip() for c in svc}
        if "AVTransport" in f.get("serviceType", ""):
            return urllib.parse.urljoin(base, f.get("controlURL", ""))
    return None


def soap(ctrl, action, args=""):
    body = ('<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" '
            's:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>'
            f'<u:{action} xmlns:u="{AVT}"><InstanceID>0</InstanceID>{args}</u:{action}></s:Body></s:Envelope>')
    req = urllib.request.Request(ctrl, data=body.encode(), method="POST", headers={
        "Content-Type": 'text/xml; charset="utf-8"', "SOAPACTION": f'"{AVT}#{action}"', "User-Agent": UA})
    try:
        with urllib.request.urlopen(req, timeout=8) as r:
            return r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        detail = e.read().decode("utf-8", "replace")
        code = re.search(r"<errorCode>(\d+)</errorCode>", detail)
        raise RuntimeError(f"Der SA30 hat '{action}' abgelehnt (Fehler {code.group(1) if code else e.code})")


def didl(title, url, mime, art):
    art_xml = f"<upnp:albumArtURI>{xesc(art)}</upnp:albumArtURI>" if art else ""
    return ('<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" '
            'xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="radio" parentID="0" restricted="1">'
            f"<dc:title>{xesc(title)}</dc:title><upnp:class>object.item.audioItem.audioBroadcast</upnp:class>{art_xml}"
            f'<res protocolInfo="http-get:*:{mime}:*">{xesc(url)}</res></item></DIDL-Lite>')


def radio_search(q):
    params = {"limit": "40", "hidebroken": "true", "order": "clickcount", "reverse": "true"}
    if q:
        params["name"] = q
    else:
        params["countrycode"] = "DE"
    last = None
    for srv in RB_SERVERS:
        try:
            body, _, _ = http_get(f"https://{srv}.api.radio-browser.info/json/stations/search?"
                                  + urllib.parse.urlencode(params), timeout=6, maxbytes=5_000_000)
            out = []
            for st in json.loads(body):
                url = st.get("url_resolved") or st.get("url")
                if url:
                    out.append({"name": (st.get("name") or "").strip(), "url": url, "favicon": st.get("favicon") or "",
                                "codec": st.get("codec") or "", "bitrate": st.get("bitrate") or 0,
                                "country": st.get("countrycode") or ""})
            return out
        except (OSError, ValueError) as e:
            last = e
    raise RuntimeError(f"Senderverzeichnis nicht erreichbar ({last})")


def clean_station(st):
    url = str(st.get("url", "")).strip()
    if not url.startswith(("http://", "https://")):
        raise ValueError("Ungültige Stream-Adresse")
    return {"name": str(st.get("name") or "Radio").strip()[:80], "url": url,
            "favicon": str(st.get("favicon") or "")[:500], "codec": str(st.get("codec") or "")[:20]}


class Radio:
    def __init__(self, amp):
        self.amp = amp
        self.ctrl = None
        self.ctrl_host = None
        self.info = "noch nicht gesucht"
        self.lock = threading.Lock()
        self.stream_url = None
        self.last_play = "–"
        self.stream_id = 0

    def control_url(self):
        host = self.amp.host
        if self.ctrl and self.ctrl_host == host:
            return self.ctrl
        locs = ssdp_locations(host)
        self.info = "SSDP: " + (", ".join(locs) or "keine Antwort vom Gerät")
        for loc in locs:
            try:
                c = find_avtransport(loc)
            except Exception as e:  # kaputte Beschreibung -> nächste probieren
                self.info += f" | {loc}: {e}"
                continue
            if c:
                self.ctrl, self.ctrl_host = c, host
                self.info += f" | AVTransport: {c}"
                return c
        raise RuntimeError("Der Streaming-Teil des SA30 meldet sich nicht (UPnP). Ist Netzwerk-Standby aktiv?")

    def play(self, st):
        amp = self.amp
        if not amp.state.get("connected"):
            raise RuntimeError("Nicht mit dem Verstärker verbunden")
        if not amp.state.get("power"):
            amp.command("power", "on")
            for _ in range(40):
                if amp.state.get("power"):
                    break
                time.sleep(0.5)
        if amp.state.get("input") != 0x0B:
            amp.command("input", 0x0B)
            time.sleep(1.5)
        try:
            url, ctype = resolve_stream(st["url"])
        except OSError as e:
            raise RuntimeError(f"Sender nicht erreichbar ({e})")
        if ctype.startswith("audio/") or ctype == "application/ogg":
            mime = ctype
        else:
            mime = MIME.get(st.get("codec", "").upper(), "audio/mpeg")
        with self.lock:
            if url.startswith("https://") and STREAM_PROXY:
                # Falls der Verstärker kein https kann: über diesen Server weiterreichen
                self.stream_url = url
                self.stream_id += 1
                adv = ADVERTISE_HOST or f"{local_ip_for(amp.host)}:{HTTP_PORT}"
                if ":" not in adv:
                    adv = f"{adv}:{HTTP_PORT}"
                play_url = f"http://{adv}/radio/stream/{self.stream_id}"
            else:
                play_url = url
            self.last_play = f"{play_url} ({'über diesen Server' if play_url != url else 'direkt vom Verstärker'}, {mime})"
            meta = didl(st.get("name") or "Radio", play_url, mime, st.get("favicon") or "")
            last = None
            for _ in range(6):  # nach dem Einschalten braucht das Netzwerkmodul etwas
                try:
                    ctrl = self.control_url()
                    try:
                        soap(ctrl, "Stop")
                    except (OSError, RuntimeError):
                        pass
                    soap(ctrl, "SetAVTransportURI",
                         f"<CurrentURI>{xesc(play_url)}</CurrentURI><CurrentURIMetaData>{xesc(meta)}</CurrentURIMetaData>")
                    soap(ctrl, "Play", "<Speed>1</Speed>")
                    break
                except (OSError, RuntimeError) as e:
                    last = e
                    if not isinstance(e, RuntimeError) or "abgelehnt" not in str(e):
                        self.ctrl = None
                    time.sleep(2)
            else:
                raise RuntimeError(str(last))
        amp.publish(radio={"name": st.get("name") or "Radio", "favicon": st.get("favicon") or "", "url": st["url"]})

    def stop(self):
        soap(self.control_url(), "Stop")


def web_probe(host):
    try:
        body, ctype, final = http_get(f"http://{host}/", timeout=3, maxbytes=20000)
        txt = body.decode("utf-8", "replace")
        refs = sorted(set(re.findall(r'(?:src|href)="([^"]+)"', txt)))[:30]
        apis = sorted(set(re.findall(r'["\'](/[a-zA-Z0-9_\-/]*api[a-zA-Z0-9_\-/]*)', txt)))[:20]
        return f"{final} ({ctype}, {len(body)} Bytes)\n  Verweise: {', '.join(refs)}\n  API-Pfade: {', '.join(apis) or '–'}"
    except Exception as e:
        return f"nicht erreichbar ({e})"


# ---- HTTP ----
AMP = Amp()
RADIO = Radio(AMP)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def _authorized(self):
        """Optionaler Passwortschutz. /radio/stream bleibt offen, weil der Verstärker ihn ohne Passwort abruft."""
        if not AUTH_PASS or self.path.startswith(("/radio/stream/", "/healthz")):
            return True
        h = self.headers.get("Authorization", "")
        if h.startswith("Basic "):
            try:
                user, _, pw = base64.b64decode(h[6:]).decode("utf-8").partition(":")
            except (ValueError, UnicodeDecodeError):
                user, pw = "", ""
            if hmac.compare_digest(user.encode(), AUTH_USER.encode()) and hmac.compare_digest(pw.encode(), AUTH_PASS.encode()):
                return True
        body = b"Anmeldung erforderlich"
        self.send_response(401)
        self.send_header("WWW-Authenticate", 'Basic realm="SA30 Remote", charset="UTF-8"')
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
        return False

    def _from_own_page(self):
        """Schutz gegen fremde Webseiten, die im Hintergrund Befehle schicken (CSRF).
        Befehle müssen als JSON kommen (fremde Seiten können das nicht ohne CORS-Freigabe, die es hier nicht gibt)
        und, falls der Browser es mitteilt, von derselben Adresse stammen."""
        if (self.headers.get("Content-Type") or "").split(";")[0].strip().lower() != "application/json":
            return False
        site = (self.headers.get("Sec-Fetch-Site") or "").lower()
        if site and site not in ("same-origin", "none"):
            return False
        origin = self.headers.get("Origin")
        if origin and origin != "null":
            if urllib.parse.urlparse(origin).netloc.lower() != (self.headers.get("Host") or "").lower():
                return False
        return True

    def _send(self, body, ctype, cache="no-store"):
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Cache-Control", cache)
        self.send_header("X-SA30-Version", f"{VERSION}+{BUILD}")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _json(self, obj, code=200):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _body(self):
        n = int(self.headers.get("Content-Length") or 0)
        return json.loads(self.rfile.read(n) or b"{}")

    def do_GET(self):
        if not self._authorized():
            return
        path = self.path.split("?")[0]
        if path == "/" or path.startswith("/api/") or path == "/events":
            AMP.touch()  # Healthcheck, Icons und Radio-Weiterleitung zählen nicht
        if path == "/":
            self._send(PAGE.replace("__SA30_BUILD__", BUILD).replace("__SA30_VERSION__", VERSION).encode(), "text/html; charset=utf-8")
        elif path == "/healthz":
            self._json({"ok": True, "connected": bool(AMP.state.get("connected"))})
        elif path == "/manifest.webmanifest":
            self._send(MANIFEST.replace("__SA30_BUILD__", BUILD).encode(), "application/manifest+json", "no-cache")
        elif path in ("/icon.svg", "/favicon.svg"):
            self._send(ICON_SVG.encode(), "image/svg+xml", "max-age=86400")
        elif path in ("/icon-192.png", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png"):
            self._send(ICON_PNG, "image/png", "max-age=86400")
        elif path == "/api/state":
            self._json(AMP.state)
        elif path == "/api/radio/search":
            q = urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query).get("q", [""])[0].strip()
            try:
                self._json(radio_search(q))
            except RuntimeError as e:
                self._json({"error": str(e)}, 502)
        elif path.startswith("/radio/stream/"):
            self._proxy()
        elif path == "/api/diag":
            text_ = AMP.diag()
            if AMP.host:
                try:
                    RADIO.control_url()
                except Exception:
                    pass
                text_ += (f"\n\nUPnP: {RADIO.info}\nRadio-Stream: {RADIO.last_play}"
                          f"\nhttps-Weiterleitung über Server: {'an' if STREAM_PROXY else 'aus'}"
                          f"\nWeb-Oberfläche: {web_probe(AMP.host)}")
            body = text_.encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        elif path == "/api/scan":
            self._json(scan(AMP.host, AMP.state))
        elif path == "/events":
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Cache-Control", "no-cache")
            self.send_header("Connection", "keep-alive")
            self.send_header("X-Accel-Buffering", "no")  # Reverse-Proxys sollen Events nicht puffern
            self.end_headers()
            q = AMP.subscribe()
            try:
                self.wfile.write(f"data: {json.dumps(AMP.state)}\n\n".encode())
                self.wfile.flush()
                while True:
                    try:
                        msg = q.get(timeout=5)  # kurzes Ping-Intervall: geschlossene Seiten schnell bemerken
                        self.wfile.write(f"data: {msg}\n\n".encode())
                    except queue.Empty:
                        self.wfile.write(b": ping\n\n")
                    self.wfile.flush()
            except OSError:
                pass
            finally:
                AMP.unsubscribe(q)
        else:
            self._json({"error": "not found"}, 404)

    def do_HEAD(self):
        if not self._authorized():
            return
        if self.path.startswith("/radio/stream/"):
            self.send_response(200)
            self.send_header("Content-Type", "audio/mpeg")
            self.send_header("Connection", "close")
            self.end_headers()
            self.close_connection = True
        else:
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()

    def _proxy(self):
        url = RADIO.stream_url
        if not url:
            self._json({"error": "kein Stream"}, 404)
            return
        try:
            up = urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": UA, "Icy-MetaData": "0"}),
                                        timeout=10)
        except OSError as e:
            self._json({"error": str(e)}, 502)
            return
        with up:
            self.send_response(200)
            self.send_header("Content-Type", up.headers.get("Content-Type", "audio/mpeg"))
            self.send_header("Connection", "close")
            self.end_headers()
            self.close_connection = True
            try:
                while True:
                    chunk = up.read1(16384) if hasattr(up, "read1") else up.read(16384)
                    if not chunk:
                        break
                    self.wfile.write(chunk)
            except OSError:
                pass

    def do_POST(self):
        if not self._authorized():
            return
        if not self._from_own_page():
            self.rfile.read(int(self.headers.get("Content-Length") or 0))  # Body verwerfen (Keep-Alive)
            self._json({"error": "Befehl abgelehnt: kommt nicht von der SA30-Remote-Oberfläche"}, 403)
            return
        try:
            body = self._body()
            AMP.touch()
            if self.path in ("/api/cmd", "/api/radio/play", "/api/radio/stop"):
                AMP.ensure_connected()
            if self.path == "/api/connect":
                ip = str(ipaddress.ip_address(body["ip"].strip()))
                AMP.set_host(ip)
                self._json({"ok": True})
            elif self.path == "/api/cmd":
                AMP.command(body.get("action"), body.get("value"))
                self._json({"ok": True})
            elif self.path == "/api/radio/play":
                RADIO.play(clean_station(body["station"]))
                self._json({"ok": True})
            elif self.path == "/api/radio/stop":
                RADIO.stop()
                self._json({"ok": True})
            else:
                self._json({"error": "not found"}, 404)
        except (ValueError, KeyError, TypeError) as e:
            self._json({"error": str(e)}, 400)
        except (RuntimeError, OSError) as e:
            self._json({"error": str(e)}, 502)


ICON_SVG = r"""<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><defs><radialGradient id="b" cx="50%" cy="30%" r="80%"><stop offset="0" stop-color="#22201d"/><stop offset="1" stop-color="#0a0a0c"/></radialGradient><linearGradient id="a" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#b88444"/><stop offset="1" stop-color="#f6dca8"/></linearGradient><radialGradient id="k" cx="50%" cy="35%" r="70%"><stop offset="0" stop-color="#4a4740"/><stop offset="1" stop-color="#1c1b19"/></radialGradient></defs><rect width="512" height="512" fill="url(#b)"/><path d="M155 357A143 143 0 1 1 357 357" fill="none" stroke="#ffffff1c" stroke-width="18" stroke-linecap="round"/><path d="M155 357A143 143 0 0 1 256 113A143 143 0 0 1 382 188" fill="none" stroke="url(#a)" stroke-width="18" stroke-linecap="round"/><circle cx="256" cy="256" r="98" fill="url(#k)"/><circle cx="256" cy="256" r="98" fill="none" stroke="#000" stroke-opacity=".5" stroke-width="3"/><circle cx="318" cy="200" r="11" fill="#f6dca8"/></svg>"""

ICON_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAMAAAADACAMAAABlApw1AAABgFBMVEXw0pzfvITJnWKkf05GQTo/PDY7OTM5NjE3NC81My40Mi0x"
    "MC0wLisvLSktKycqKSUoJyMmJCEjIR4hHxwgHhsfHRseHBodHBodGxkcGxkcGhkbGhkbGhgbGhcbGRgbGRcaGhgaGRgaGRcaGRYZ"
    "GRccGBYaGBcaGBYZGBgZGBcZGBYZFxYYGBcYFxcYFxYYFxUXFxYYFhYXFhYXFhUXFhQXFRUWFhUWFRYWFRUWFRQVFRQWFRMWFBQV"
    "FBUVFBQVFBMUFBMVExMUExQUExMUExITExQTExMTExIUEhITEhMTEhITEhETERISExQSEhMSEhIREhMSEhESERISERESERARERIR"
    "EREREQ8QERISEBEREBEREBAQEBEQEBAQEA8PEBIRDxAQDxEQDxAQDw8PDxEPDxAPDw8PDhAPDg8PDg4ODxEODhAODg8ODg4ODQ8O"
    "DQ4NDhANDQ8NDQ4NDQwMDQ8NDA4MDA4MDA0MCw0LDA0LCw0LCwwKCw4LCgwKCg0KCgwKbwq9AAAy7ElEQVR42qV9i0OS2dY3KU3l"
    "BbnIRePTwa+PXqBIID1ABhiGQZ0oSKcjOn1jx8s0pol5yabpX3/3uu29H8CZOe+756lRQl2/vX7rui+6tjbWYbTbrVar2Ww1GvVG"
    "o1GrVWtVNZZLlXKlBKNQKjwuFPKF/MP8wmIORjaXS+cy85l0Jg0jlU4n4EndS6US8CRTyWSCnxQ8+Pq9VDqJb6YBX43fSo0F9V9e"
    "DfVT1E+DH1oulZ9UqjSe1VCyRqPVbLVbbSXyBg7X5gYiAPkBQQMQPKvxV1XV9xD54fuqb5+ToX7qfEYESSvB0kkQMcFC9w96PaWQ"
    "pVLwfoMik5sXFHk1Q+oHFQrFQqmIICqVZQRRq9Uaq0q4ZvMFQlgjCK4NBNBiDSDG+ipJX67S7C+VSo/he+YXNQCY/mxOJLgP068k"
    "Syi5jehx6+lBojCgHgRDNpdR/5EaRAkFmrpyuVRdRnFqVaJHUxGlpXTQXt9YBwAKyHp7TUF60XzRaFr8qVaFP0WYEJj+vPr+DCCT"
    "FvIoSdS4pyYX5tggiCfi8QEwkkQnWwUPRHw1FhdAfAVgqcgsWhYWNWoNpYNmgwAAAiW6CxWgpr/ZaqL4av5Z/NKTMhGouOTgD8x+"
    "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")

MANIFEST = json.dumps({"name": "SA30 Remote", "short_name": "SA30", "start_url": "/", "display": "standalone", "background_color": "#0a0a0c", "theme_color": "#0a0a0c", "icons": [{"src": "/icon-192.png?v=__SA30_BUILD__", "sizes": "192x192", "type": "image/png", "purpose": "any"}, {"src": "/icon.svg?v=__SA30_BUILD__", "sizes": "any", "type": "image/svg+xml"}]}, ensure_ascii=False)

PAGE = r"""<!doctype html>
<html lang="de">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="SA30">
<meta name="theme-color" content="#0a0a0c">
<meta name="color-scheme" content="dark">
<link rel="manifest" href="/manifest.webmanifest?v=__SA30_BUILD__">
<link rel="icon" href="/icon.svg?v=__SA30_BUILD__" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png?v=__SA30_BUILD__">
<title>SA30 Remote</title>
<style>
:root{
  --bg:#0a0a0c;--bg2:#111114;
  --surface:rgba(255,255,255,.035);--surface2:rgba(255,255,255,.06);--surface3:rgba(255,255,255,.09);
  --line:rgba(255,255,255,.075);--line2:rgba(255,255,255,.13);
  --text:#f4f0e8;--muted:#a19b90;--faint:#6e695f;
  --accent:#e2bc78;--accent2:#c7944f;--accent-hi:#f6dca8;--accent-soft:rgba(226,188,120,.12);--accent-glow:rgba(226,188,120,.35);
  --ok:#73d79e;--danger:#ff6b5d;
  --r-lg:26px;--r:18px;--r-sm:13px;
  --ease:cubic-bezier(.2,.8,.2,1);
  --font:-apple-system,BlinkMacSystemFont,"SF Pro Text","Segoe UI Variable Text","Segoe UI",Inter,Roboto,"Helvetica Neue",sans-serif;
  --font-display:-apple-system,BlinkMacSystemFont,"SF Pro Display","Segoe UI Variable Display","Segoe UI",Inter,Roboto,sans-serif;
}
*{box-sizing:border-box;-webkit-tap-highlight-color:transparent}
html{background:var(--bg);color-scheme:dark}
html.lock{overflow:hidden}
body{margin:0;min-height:100vh;min-height:100dvh;color:var(--text);font:15px/1.45 var(--font);-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale;
  background:
    radial-gradient(1200px 620px at 50% -220px,rgba(226,188,120,.10),transparent 70%),
    radial-gradient(900px 500px at 100% 0,rgba(120,140,255,.035),transparent 70%),
    var(--bg);
  background-attachment:fixed;
  padding:env(safe-area-inset-top) max(16px,env(safe-area-inset-right)) calc(32px + env(safe-area-inset-bottom)) max(16px,env(safe-area-inset-left))}
button,select,input{font:inherit;color:inherit}
button{background:var(--surface2);border:1px solid var(--line);border-radius:var(--r-sm);padding:11px 14px;cursor:pointer;touch-action:manipulation;
  transition:background .2s var(--ease),border-color .2s var(--ease),color .2s var(--ease),transform .12s var(--ease),box-shadow .25s var(--ease)}
@media (hover:hover){button:hover{background:var(--surface3);border-color:var(--line2)}}
button:active{transform:scale(.96)}
button:disabled{opacity:.4;cursor:default}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.hidden{display:none!important}
svg{display:block}

/* ---------- header ---------- */
.top{position:sticky;top:0;z-index:5;margin:0 calc(-1 * max(16px,env(safe-area-inset-left)));padding:14px max(16px,env(safe-area-inset-left)) 12px;
  background:linear-gradient(var(--bg) 40%,rgba(10,10,12,.82) 75%,rgba(10,10,12,0));}
.top-in{max-width:1180px;margin:0 auto;display:flex;align-items:center;gap:10px}
.brand{flex:1;min-width:0}
.eyebrow{display:block;font-size:11px;font-weight:600;letter-spacing:.22em;text-transform:uppercase;color:var(--faint);margin-bottom:2px}
.brand h1{margin:0;font:600 21px/1.15 var(--font-display);letter-spacing:-.01em;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.pill{display:inline-flex;align-items:center;gap:7px;margin-top:5px;padding:3px 10px 3px 8px;border-radius:99px;background:var(--surface);border:1px solid var(--line);font-size:12px;color:var(--muted);max-width:100%}
.pill span:last-child{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.dot{width:7px;height:7px;border-radius:50%;background:var(--danger);flex:none;box-shadow:0 0 0 3px rgba(255,107,93,.15)}
.dot.ok{background:var(--ok);box-shadow:0 0 0 3px rgba(115,215,158,.15)}
.dot.idle{background:var(--accent);box-shadow:0 0 0 3px var(--accent-soft)}
.icon{width:44px;height:44px;padding:0;display:grid;place-items:center;border-radius:50%;flex:none;background:var(--surface);color:var(--muted)}
.icon:hover{color:var(--text)}
.icon svg{width:20px;height:20px}
.icon.power{color:var(--accent)}

/* ---------- layout ---------- */
main{max-width:1180px;margin:0 auto}
.layout{display:flex;flex-direction:column;gap:14px}
.col{display:flex;flex-direction:column;gap:14px;min-width:0}
@media (min-width:760px){
  .layout{display:grid;grid-template-columns:minmax(320px,440px) minmax(0,1fr);gap:20px;align-items:start}
  .col-main{position:sticky;top:88px}
}
@media (min-width:1240px){
  .col-side{display:grid;grid-template-columns:1fr 1fr;align-items:start}
  .col-side>.wide{grid-column:1/-1}
}

.card{position:relative;background:linear-gradient(180deg,rgba(255,255,255,.045),rgba(255,255,255,.02));border:1px solid var(--line);border-radius:var(--r-lg);padding:20px;
  box-shadow:0 1px 0 rgba(255,255,255,.04) inset,0 20px 50px -30px rgba(0,0,0,.8)}
.card-h{display:flex;align-items:center;justify-content:space-between;gap:12px;margin:0 0 16px}
.card-h h2,.label{margin:0;font-size:11.5px;font-weight:600;letter-spacing:.16em;text-transform:uppercase;color:var(--muted)}
.label{display:flex;justify-content:space-between;align-items:baseline;gap:8px;margin:22px 0 10px}
.label:first-child{margin-top:0}
.label b{font-weight:600;letter-spacing:.02em;text-transform:none;font-size:13px;color:var(--text)}
.label b.active{color:var(--accent)}
.link{background:none;border:0;color:var(--accent);padding:4px 2px;font-size:13.5px;font-weight:500}
.link:hover{background:none;color:var(--accent-hi)}
.sub{color:var(--muted)}
.hint{color:var(--faint);font-size:13px;margin-top:8px}

/* ---------- hero states ---------- */
.state{min-height:62vh;display:flex;flex-direction:column;align-items:center;justify-content:center;text-align:center;padding:24px 8px}
.state h2{font:600 24px/1.2 var(--font-display);letter-spacing:-.01em;margin:28px 0 6px}
.state p{color:var(--muted);margin:0 0 22px;max-width:340px}
.powerbtn{position:relative;width:168px;height:168px;border-radius:50%;display:grid;place-items:center;padding:0;border:1px solid rgba(226,188,120,.35);
  background:radial-gradient(circle at 50% 35%,#2b2620,#141312 70%);color:var(--accent);
  box-shadow:0 0 0 10px rgba(226,188,120,.04),0 0 0 22px rgba(226,188,120,.025),0 30px 60px -20px rgba(0,0,0,.9),0 1px 0 rgba(255,255,255,.08) inset}
.powerbtn::after{content:"";position:absolute;inset:-1px;border-radius:50%;box-shadow:0 0 50px var(--accent-glow);opacity:.35;animation:breathe 3.6s ease-in-out infinite}
.powerbtn svg{width:56px;height:56px;filter:drop-shadow(0 0 12px var(--accent-glow))}
@media (hover:hover){.powerbtn:hover{background:radial-gradient(circle at 50% 35%,#352e25,#171513 70%);border-color:var(--accent)}}
@keyframes breathe{50%{opacity:.85}}
.btn-primary{background:linear-gradient(180deg,var(--accent-hi),var(--accent) 45%,var(--accent2));color:#1c1408;border:0;font-weight:600;padding:12px 22px;border-radius:99px;box-shadow:0 10px 30px -10px var(--accent-glow)}
@media (hover:hover){.btn-primary:hover{background:linear-gradient(180deg,#fbe6bd,var(--accent-hi) 45%,var(--accent))}}
.lost{width:96px;height:96px;border-radius:50%;display:grid;place-items:center;color:var(--danger);background:rgba(255,107,93,.08);border:1px solid rgba(255,107,93,.3);box-shadow:0 0 0 12px rgba(255,107,93,.04)}
.lost svg{width:40px;height:40px}
.state p.retry{font-size:13px;color:var(--faint);margin-top:-8px}
.loader{width:64px;height:64px;border-radius:50%;border:2px solid var(--line2);border-top-color:var(--accent);animation:spin 1s linear infinite}

/* ---------- volume ---------- */
.hero{padding:22px 20px 20px}
.dial{position:relative;width:min(100%,330px);aspect-ratio:1;margin:0 auto;user-select:none;-webkit-user-select:none;touch-action:none;cursor:grab}
.dial:active{cursor:grabbing}
.dial>svg{position:absolute;inset:0;width:100%;height:100%;overflow:visible}
.tick{stroke:rgba(255,255,255,.13);stroke-width:2;stroke-linecap:round;transition:stroke .25s var(--ease)}
.tick.major{stroke:rgba(255,255,255,.24);stroke-width:2.4}
.tick.lit{stroke:var(--accent)}
.knob{position:absolute;inset:19%;border-radius:50%;
  background:
    radial-gradient(circle at 50% 50%,transparent 58%,rgba(0,0,0,.35) 59%,transparent 61%),
    repeating-conic-gradient(from 0deg,rgba(255,255,255,.028) 0 2deg,rgba(0,0,0,.03) 2deg 4deg),
    conic-gradient(from 210deg,#2c2a27,#4a4740 18%,#24221f 36%,#3d3a35 55%,#1f1d1b 72%,#45423b 88%,#2c2a27),
    #2a2826;
  box-shadow:0 0 0 1px rgba(0,0,0,.6),0 0 0 7px rgba(255,255,255,.025),0 18px 40px -8px rgba(0,0,0,.95),0 2px 1px rgba(255,255,255,.12) inset,0 -6px 14px rgba(0,0,0,.45) inset;
  transform:rotate(var(--rot,-135deg));transition:transform .18s var(--ease)}
.dial.drag .knob{transition:none}
.knob::before{content:"";position:absolute;left:50%;top:7.5%;width:7px;height:7px;margin-left:-3.5px;border-radius:50%;background:var(--accent-hi);box-shadow:0 0 10px 2px var(--accent-glow),0 0 2px #fff8}
.knob::after{content:"";position:absolute;inset:30%;border-radius:50%;background:radial-gradient(circle at 50% 40%,#2a2825,#151413);box-shadow:0 1px 0 rgba(255,255,255,.06),0 2px 6px rgba(0,0,0,.6) inset}
.readout{position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;pointer-events:none}
.readout b{font:200 clamp(54px,15vw,68px)/1 var(--font-display);font-variant-numeric:tabular-nums;letter-spacing:-.04em;color:var(--text);text-shadow:0 2px 12px rgba(0,0,0,.6)}
.readout span{margin-top:6px;font-size:10.5px;font-weight:600;letter-spacing:.24em;text-transform:uppercase;color:var(--muted)}
.dial.muted .tick.lit{stroke:rgba(255,255,255,.28)}
.dial.muted #arc{stroke:rgba(255,255,255,.22)}
.dial.muted .knob::before{background:var(--faint);box-shadow:none}
.dial.muted .readout b{color:var(--faint)}
.dial.muted .readout span{color:var(--danger)}
.volbar{display:flex;align-items:center;justify-content:center;gap:16px;margin-top:14px}
.round{width:58px;height:58px;padding:0;border-radius:50%;display:grid;place-items:center;background:var(--surface)}
.round svg{width:22px;height:22px}
.mute{display:inline-flex;align-items:center;gap:8px;height:46px;padding:0 20px;border-radius:99px;background:var(--surface);color:var(--muted);font-weight:500;font-size:14px}
.mute svg{width:18px;height:18px}
.mute.on{background:rgba(255,107,93,.12);border-color:rgba(255,107,93,.45);color:#ffb0a7}

/* ---------- inputs ---------- */
.inputs{display:grid;grid-template-columns:repeat(auto-fill,minmax(94px,1fr));gap:8px}
.inputs button{position:relative;padding:15px 8px 14px;font-size:13px;font-weight:600;letter-spacing:.06em;background:var(--surface);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.inputs button.on,.seg button.on{background:linear-gradient(180deg,rgba(226,188,120,.2),rgba(226,188,120,.08));border-color:rgba(226,188,120,.55);color:var(--accent-hi);box-shadow:0 0 24px -8px var(--accent-glow),0 1px 0 rgba(255,255,255,.08) inset}
.inputs button.on::after{content:"";position:absolute;left:50%;bottom:6px;width:16px;height:2px;margin-left:-8px;border-radius:2px;background:var(--accent);box-shadow:0 0 8px var(--accent)}

/* ---------- now playing ---------- */
.np{display:flex;gap:16px;align-items:center}
.art{width:76px;height:76px;flex:none;border-radius:16px;display:grid;place-items:center;color:var(--accent);
  background:linear-gradient(145deg,#2a2621,#161513) center/cover no-repeat;border:1px solid var(--line);box-shadow:0 12px 30px -12px rgba(0,0,0,.9)}
.art svg{width:30px;height:30px;opacity:.8}
.art.logo{font-size:28px}
.np-txt{min-width:0;flex:1}
.np-title{font:600 18px/1.25 var(--font-display);letter-spacing:-.01em;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.np-sub{color:var(--muted);margin-top:3px;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.chips{display:flex;gap:6px;flex-wrap:wrap;margin:16px 0 4px}
.chips:empty{display:none}
.chip{font-size:11.5px;font-weight:600;letter-spacing:.04em;padding:4px 10px;border-radius:99px;background:var(--surface2);border:1px solid var(--line);color:var(--muted)}
.chip:first-child{background:var(--accent-soft);border-color:rgba(226,188,120,.25);color:var(--accent)}
.transport{display:flex;justify-content:center;align-items:center;gap:22px;margin-top:18px}
.transport button{width:52px;height:52px;border-radius:50%;padding:0;display:grid;place-items:center;background:transparent;border-color:transparent;color:var(--text)}
.transport button svg{width:22px;height:22px}
.transport #pp{width:66px;height:66px;background:linear-gradient(180deg,var(--accent-hi),var(--accent) 50%,var(--accent2));color:#1c1408;box-shadow:0 12px 30px -10px var(--accent-glow)}
.transport #pp svg{width:26px;height:26px}
.eq{display:inline-flex;align-items:flex-end;gap:2px;height:12px;margin-right:6px;vertical-align:-1px}
.eq i{width:2.5px;height:100%;border-radius:1px;background:currentColor;animation:eq 1s ease-in-out infinite;transform-origin:bottom}
.eq i:nth-child(2){animation-delay:-.4s}.eq i:nth-child(3){animation-delay:-.7s}
@keyframes eq{0%,100%{transform:scaleY(.3)}50%{transform:scaleY(1)}}

/* ---------- radio ---------- */
.presets{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px}
@media (min-width:560px){.presets{grid-template-columns:repeat(auto-fill,minmax(112px,1fr))}}
.preset{position:relative;display:flex;flex-direction:column;align-items:center;gap:10px;padding:16px 8px 13px;font-size:12.5px;font-weight:500;text-align:center;min-width:0;background:var(--surface);border-radius:var(--r)}
.preset>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:100%}
.preset.on{border-color:rgba(226,188,120,.55);background:linear-gradient(180deg,rgba(226,188,120,.14),rgba(226,188,120,.04));color:var(--accent-hi);box-shadow:0 0 28px -10px var(--accent-glow)}
.preset.on .logo{box-shadow:0 0 0 2px var(--bg),0 0 0 3.5px var(--accent)}
.preset.loading{opacity:.55;animation:pulse 1s ease-in-out infinite}
@keyframes pulse{50%{opacity:.3}}
.preset.edit{animation:wiggle .35s ease-in-out infinite alternate}
@keyframes wiggle{from{transform:rotate(-1deg)}to{transform:rotate(1deg)}}
.logo{width:52px;height:52px;flex:none;border-radius:14px;background:#24221f center/cover no-repeat;display:grid;place-items:center;font:600 20px var(--font-display);color:var(--muted);box-shadow:0 8px 20px -10px rgba(0,0,0,.9),0 0 0 1px var(--line)}
.logo.has{background-color:#fff}
.preset .x{position:absolute;top:-7px;right:-7px;width:26px;height:26px;border-radius:50%;background:var(--danger);color:#fff;font-size:12px;display:grid;place-items:center;box-shadow:0 4px 12px rgba(0,0,0,.5)}
.mv{display:flex;gap:6px}.mv span{width:32px;height:26px;border-radius:9px;background:var(--surface3);display:grid;place-items:center;font-size:16px}
.addbtn{width:100%;margin-top:12px;border:1px dashed var(--line2);background:transparent;color:var(--muted);padding:13px;border-radius:var(--r)}
.addbtn:hover{color:var(--text)}
.empty{grid-column:1/-1;margin:0;color:var(--muted);font-size:14px;padding:6px 0 2px}

/* ---------- controls ---------- */
.seg{display:flex;flex-wrap:wrap;gap:4px;padding:4px;border-radius:15px;background:rgba(0,0,0,.28);border:1px solid var(--line)}
.seg button{flex:1 1 auto;padding:9px 12px;font-size:13.5px;font-weight:500;border-radius:11px;background:transparent;border-color:transparent;color:var(--muted)}
.seg button.on{color:var(--accent-hi)}
.select{position:relative}
.select::after{content:"";position:absolute;right:16px;top:50%;width:7px;height:7px;margin-top:-6px;border-right:1.5px solid var(--muted);border-bottom:1.5px solid var(--muted);transform:rotate(45deg);pointer-events:none}
select,input[type=text]{width:100%;color:var(--text);background:rgba(0,0,0,.28);border:1px solid var(--line);border-radius:var(--r-sm);padding:12px 14px;outline:none;transition:border-color .2s}
select{-webkit-appearance:none;appearance:none;padding-right:40px;cursor:pointer}
select option{background:#1a1a1d}
select:focus,input[type=text]:focus{border-color:rgba(226,188,120,.6)}
input::placeholder{color:var(--faint)}
input[type=range]{-webkit-appearance:none;appearance:none;width:100%;height:34px;background:transparent;margin:0;cursor:pointer;--p:50%}
input[type=range]::-webkit-slider-runnable-track{height:6px;border-radius:3px;background:linear-gradient(90deg,var(--accent2),var(--accent)) 0/var(--p) 100% no-repeat,rgba(255,255,255,.1)}
input[type=range]::-moz-range-track{height:6px;border-radius:3px;background:rgba(255,255,255,.1)}
input[type=range]::-moz-range-progress{height:6px;border-radius:3px;background:var(--accent)}
input[type=range]::-webkit-slider-thumb{-webkit-appearance:none;width:24px;height:24px;margin-top:-9px;border-radius:50%;background:radial-gradient(circle at 50% 35%,#fff,#d9d4ca);border:0;box-shadow:0 2px 8px rgba(0,0,0,.6),0 0 0 4px rgba(226,188,120,.18)}
input[type=range]::-moz-range-thumb{width:24px;height:24px;border-radius:50%;background:radial-gradient(circle at 50% 35%,#fff,#d9d4ca);border:0;box-shadow:0 2px 8px rgba(0,0,0,.6),0 0 0 4px rgba(226,188,120,.18)}
input[type=range]:disabled{opacity:.35}
input[type=range]:disabled::-webkit-slider-thumb{visibility:hidden}
input[type=range]:disabled::-moz-range-thumb{visibility:hidden}
input[type=range].bal::-webkit-slider-runnable-track{background:linear-gradient(90deg,transparent calc(50% - 1px),rgba(255,255,255,.35) calc(50% - 1px),rgba(255,255,255,.35) calc(50% + 1px),transparent calc(50% + 1px)),rgba(255,255,255,.1)}
.balscale{display:flex;justify-content:space-between;color:var(--faint);font-size:11px;font-weight:600;letter-spacing:.14em;margin-top:-2px}

/* ---------- sheets ---------- */
.modal{position:fixed;inset:0;z-index:20;display:flex;align-items:flex-end;justify-content:center;background:rgba(4,4,6,.62);-webkit-backdrop-filter:blur(10px);backdrop-filter:blur(10px);animation:fade .25s var(--ease)}
.sheet{position:relative;width:100%;max-width:600px;max-height:90vh;max-height:90dvh;overflow:auto;overscroll-behavior:contain;background:linear-gradient(180deg,#17171a,#111113);border:1px solid var(--line2);border-bottom:0;border-radius:28px 28px 0 0;
  padding:10px 20px calc(28px + env(safe-area-inset-bottom));box-shadow:0 -30px 80px rgba(0,0,0,.6);animation:up .35s var(--ease)}
.sheet::before{content:"";display:block;width:40px;height:5px;border-radius:3px;background:var(--line2);margin:0 auto 6px}
.sheet-h{position:sticky;top:-10px;z-index:2;display:flex;align-items:center;gap:12px;margin:0 -20px 8px;padding:10px 20px 12px;background:linear-gradient(#17171a 75%,rgba(23,23,26,0))}
.sheet-h div{flex:1;min-width:0}
.sheet-h h2{margin:0;font:600 20px/1.2 var(--font-display);letter-spacing:-.01em}
.sheet-h small{color:var(--muted);font-size:13px}
@media (min-width:700px){
  .modal{align-items:center;padding:24px}
  .sheet{border-radius:28px;border-bottom:1px solid var(--line2);max-height:84vh;padding-bottom:28px;animation:pop .3s var(--ease)}
  .sheet::before{display:none}
  .sheet-h{padding-top:18px;top:-10px}
}
@keyframes fade{from{opacity:0}}
@keyframes up{from{transform:translateY(40px);opacity:.4}}
@keyframes pop{from{transform:translateY(12px) scale(.98);opacity:0}}
.group{background:var(--surface);border:1px solid var(--line);border-radius:var(--r);padding:16px;margin-bottom:12px}
.group.off>:not(.needs-on){opacity:.35;filter:grayscale(1);pointer-events:none}
.needs-on{margin:0 0 16px;padding:10px 12px;border-radius:var(--r-sm);background:var(--accent-soft);border:1px solid rgba(226,188,120,.25);color:var(--accent-hi);font-size:13.5px}
.group .label{margin-top:18px}.group .label:first-child{margin-top:0}
.dev{display:flex;align-items:center;gap:14px;width:100%;text-align:left;margin-bottom:8px;padding:14px 16px;background:var(--surface);border-radius:var(--r)}
.dev .devicon{width:42px;height:42px;border-radius:12px;display:grid;place-items:center;background:var(--accent-soft);color:var(--accent);flex:none}
.dev .devicon svg{width:22px;height:22px}
.dev div:nth-child(2){flex:1;min-width:0}.dev b{display:block;font-weight:600}.dev small{color:var(--muted);display:block}
.dev .chev{color:var(--faint);font-size:20px}.dev .chev.ok{color:var(--ok)}
.inrow{display:flex;gap:12px;align-items:center;padding:6px 0}
.inrow+.inrow{border-top:1px solid var(--line)}
.inrow input[type=text]{padding:9px 12px;background:transparent;border-color:transparent}
.inrow input[type=text]:focus{background:rgba(0,0,0,.28);border-color:rgba(226,188,120,.5)}
.switch{position:relative;width:46px;height:28px;flex:none}
.switch input{position:absolute;inset:0;opacity:0;margin:0;cursor:pointer;z-index:1}
.switch i{position:absolute;inset:0;border-radius:99px;background:rgba(255,255,255,.12);transition:background .2s}
.switch i::after{content:"";position:absolute;top:3px;left:3px;width:22px;height:22px;border-radius:50%;background:#fff;box-shadow:0 2px 6px rgba(0,0,0,.4);transition:transform .25s var(--ease)}
.switch input:checked+i{background:var(--accent)}
.switch input:checked+i::after{transform:translateX(18px)}
.switch input:focus-visible+i{outline:2px solid var(--accent);outline-offset:2px}
.row{display:flex;gap:10px;align-items:center}
.row>input{flex:1;min-width:0}
.row>button{flex:none}
.search{position:relative}
.search svg{position:absolute;left:14px;top:50%;width:18px;height:18px;margin-top:-9px;color:var(--faint);pointer-events:none}
.search input{padding-left:42px}
.res{display:flex;align-items:center;gap:12px;padding:10px 0;border-bottom:1px solid var(--line)}
.res:last-child{border-bottom:0}
.res .logo{width:42px;height:42px;font-size:16px;border-radius:11px}
.res>div:nth-child(2){flex:1;min-width:0}.res b{display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;font-weight:500}
.res small{color:var(--muted);font-size:12.5px}
.res button{width:40px;height:40px;padding:0;border-radius:50%;flex:none;display:grid;place-items:center;background:var(--surface)}
.res button svg{width:16px;height:16px}
.res button.add.has{color:var(--ok);border-color:rgba(115,215,158,.4)}
dl{display:grid;grid-template-columns:auto 1fr;gap:0;margin:0;font-size:14px}
dt,dd{padding:9px 0;border-bottom:1px solid var(--line)}
dt{color:var(--muted)}dd{margin:0;text-align:right;font-variant-numeric:tabular-nums}
dl>:nth-last-child(-n+2){border-bottom:0}
.warn{color:var(--danger);font-weight:600}
#diagOut{width:100%;height:260px;margin-top:12px;font:12px/1.5 ui-monospace,"SF Mono",Menlo,monospace;color:var(--text);background:rgba(0,0,0,.35);border:1px solid var(--line);border-radius:var(--r-sm);padding:12px;resize:vertical}
.toast{position:fixed;left:50%;bottom:calc(22px + env(safe-area-inset-bottom));transform:translateX(-50%);z-index:40;max-width:min(92vw,460px);
  padding:12px 18px;border-radius:99px;background:rgba(36,35,38,.88);-webkit-backdrop-filter:blur(16px) saturate(1.4);backdrop-filter:blur(16px) saturate(1.4);
  border:1px solid var(--line2);font-size:14px;font-weight:500;box-shadow:0 16px 40px rgba(0,0,0,.55);animation:toast .3s var(--ease)}
@keyframes toast{from{transform:translate(-50%,16px);opacity:0}}
.banner{max-width:1180px;margin:0 auto 14px;display:flex;align-items:center;gap:10px;background:rgba(255,107,93,.1);border:1px solid rgba(255,107,93,.3);color:#ffb6ad;padding:12px 16px;border-radius:var(--r);font-size:14px}
.spin{display:inline-block;width:15px;height:15px;border:2px solid var(--line2);border-top-color:var(--accent);border-radius:50%;animation:spin .8s linear infinite;vertical-align:-3px;margin-right:6px}
@keyframes spin{to{transform:rotate(360deg)}}
.fold-h{display:flex;align-items:center;gap:12px;width:calc(100% + 40px);margin:-20px;padding:20px;background:none;border:0;border-radius:var(--r-lg);text-align:left}
.fold-h:active{transform:none}
@media (hover:hover){.fold-h:hover{background:rgba(255,255,255,.025);border-color:transparent}}
.fold-h h2{margin:0;font-size:11.5px;font-weight:600;letter-spacing:.16em;text-transform:uppercase;color:var(--muted)}
.fold-sum{flex:1;min-width:0;text-align:right;font-size:13px;color:var(--muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;transition:opacity .2s}
.fold-sum b{color:var(--accent);font-weight:600}
.fold .chev{width:18px;height:18px;flex:none;color:var(--muted);transition:transform .35s var(--ease)}
.fold.open .chev{transform:rotate(180deg)}
.fold.open .fold-sum{opacity:0}
.fold-body{display:grid;grid-template-rows:0fr;transition:grid-template-rows .35s var(--ease)}
.fold.open .fold-body{grid-template-rows:1fr}
.fold-in{min-height:0;overflow:hidden;padding-top:0;transition:padding-top .35s var(--ease)}
.fold.open .fold-in{padding-top:22px}
.fold.open.done .fold-in{overflow:visible}
.foot{max-width:1180px;margin:28px auto 0;text-align:center;color:var(--faint);font-size:12px}
@media (prefers-reduced-motion:reduce){*,*::before,*::after{animation:none!important;transition:none!important}}
</style>
</head>
<body>
<header class="top"><div class="top-in">
  <div class="brand">
    <span class="eyebrow">SA30 Remote</span>
    <h1 id="devname">SA30</h1>
    <span class="pill"><span class="dot" id="dot"></span><span id="status">Nicht verbunden</span></span>
  </div>
  <button class="icon power hidden" id="powerSmall" title="Ausschalten" aria-label="Ausschalten"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M12 3v9M6.4 6.4a8 8 0 1 0 11.2 0"/></svg></button>
  <button class="icon" id="openDevices" title="Verstärker" aria-label="Verstärker wählen"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M2 9a15 15 0 0 1 20 0"/><circle cx="12" cy="19.5" r="1" fill="currentColor"/></svg></button>
  <button class="icon" id="openSettings" title="Einstellungen" aria-label="Einstellungen"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M4 7h10M18 7h2M4 17h4M12 17h8"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="17" r="2"/></svg></button>
</div></header>

<div id="banner" class="banner hidden" role="alert"></div>

<main>
<section id="offline" class="state">
  <div class="loader" id="offLoader"></div>
  <div class="lost hidden" id="offLost"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M12 3v9M6.4 6.4a8 8 0 1 0 11.2 0"/><path d="M3 3l18 18"/></svg></div>
  <h2 id="offTitle">Verbinde …</h2>
  <p id="offText">Einen Moment, die Verbindung zum Verstärker wird aufgebaut.</p>
  <p class="retry hidden" id="offRetry"><span class="spin"></span>Neuer Versuch läuft automatisch</p>
  <button class="btn-primary hidden" id="offPick">Verstärker suchen</button>
</section>

<section id="standby" class="state hidden">
  <button class="powerbtn" id="powerOn" aria-label="Einschalten"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M12 3v9M6.4 6.4a8 8 0 1 0 11.2 0"/></svg></button>
  <h2>Standby</h2>
  <p>Tippe auf den Schalter, um den Verstärker einzuschalten.</p>
</section>

<div id="controls" class="layout hidden">
  <div class="col col-main">
    <section class="card hero" aria-label="Lautstärke">
      <div class="dial" id="vol" role="slider" aria-label="Lautstärke" aria-valuemin="0" aria-valuemax="99" tabindex="0">
        <svg viewBox="0 0 240 240" id="dial">
          <defs><linearGradient id="g" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#b88444"/><stop offset="1" stop-color="#f6dca8"/></linearGradient></defs>
          <g id="ticks"></g>
          <path d="M 47.9 192.1 A 102 102 0 1 1 192.1 192.1" fill="none" stroke="rgba(255,255,255,.06)" stroke-width="3" stroke-linecap="round"/>
          <path id="arc" d="" fill="none" stroke="url(#g)" stroke-width="3" stroke-linecap="round"/>
        </svg>
        <div class="knob" id="knob"></div>
        <div class="readout"><b id="volnum">–</b><span id="vollabel">Lautstärke</span></div>
      </div>
      <div class="volbar">
        <button class="round" id="voldown" aria-label="Leiser"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 12h14"/></svg></button>
        <button class="mute" id="mute"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9.5h3.5L12 5.5v13l-4.5-4H4z"/><path id="muteWave" d="M15.5 9a4 4 0 0 1 0 6M18 6.5a7.5 7.5 0 0 1 0 11"/></svg><span id="muteText">Stumm</span></button>
        <button class="round" id="volup" aria-label="Lauter"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 12h14M12 5v14"/></svg></button>
      </div>
    </section>

    <section class="card hidden" id="np" aria-label="Läuft gerade">
      <div class="card-h"><h2 id="npHead">Läuft gerade</h2></div>
      <div class="np">
        <div class="art" id="npLogo"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M9 18V5l11-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="17" cy="16" r="3"/></svg></div>
        <div class="np-txt"><div class="np-title" id="npTitle">–</div><div class="np-sub" id="npArtist"></div></div>
      </div>
      <div class="chips" id="npChips"></div>
      <div class="transport">
        <button data-t="prev" aria-label="Zurück"><svg viewBox="0 0 24 24" fill="currentColor"><path d="M6 5h2v14H6zM20 5v14L9 12z"/></svg></button>
        <button data-t="playpause" id="pp" aria-label="Play/Pause"><svg viewBox="0 0 24 24" fill="currentColor" id="ppIcon"><path d="M8 5v14l11-7z"/></svg></button>
        <button data-t="next" aria-label="Weiter"><svg viewBox="0 0 24 24" fill="currentColor"><path d="M16 5h2v14h-2zM4 5v14l11-7z"/></svg></button>
      </div>
    </section>
  </div>

  <div class="col col-side">
    <section class="card wide">
      <div class="card-h"><h2>Eingang</h2></div>
      <div class="inputs" id="inputs"></div>
    </section>

    <section class="card">
      <div class="card-h"><h2>Webradio</h2><button class="link" id="radioEdit">Bearbeiten</button></div>
      <div class="presets" id="presets"></div>
      <button id="radioAdd" class="addbtn">+ Sender hinzufügen</button>
    </section>

    <section class="card fold" id="sound">
      <button class="fold-h" id="soundToggle" aria-expanded="false" aria-controls="soundBody"><h2>Klang</h2><span class="fold-sum" id="soundSum"></span>
        <svg class="chev" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9l6 6 6-6"/></svg></button>
      <div class="fold-body" id="soundBody"><div class="fold-in" inert>
      <div class="label">Balance <b id="balval">Mitte</b></div>
      <input type="range" class="bal" id="balance" min="-12" max="12" step="1" value="0" aria-label="Balance">
      <div class="balscale"><span>L</span><span>R</span></div>
      <div class="label">Raumkorrektur <b id="eqState">wird gelesen …</b></div>
      <div class="seg" id="roomeq"></div>
      <div class="hint hidden" id="eqHint">Dirac wurde noch nicht eingemessen.</div>
      <div class="label">DAC-Filter</div>
      <div class="select"><select id="dac" aria-label="DAC-Filter">
        <option value="" disabled>– wird gelesen –</option>
        <option value="0">Linear Phase · Fast Roll-off</option>
        <option value="1">Linear Phase · Slow Roll-off</option>
        <option value="2">Minimum Phase · Fast Roll-off</option>
        <option value="3">Minimum Phase · Slow Roll-off</option>
        <option value="4">Brick Wall</option>
        <option value="5">Corrected Phase · Fast Roll-off</option>
        <option value="6">Apodizing</option>
      </select></div>
      <div class="label">Analog Direct <b class="sub" style="color:var(--faint);font-weight:500">aktueller Eingang</b></div>
      <div class="seg" id="direct"><button data-v="off">Aus</button><button data-v="on">An</button></div>
      </div></div>
    </section>
  </div>
</div>
<p class="foot">SA30 Remote v__SA30_VERSION__ · Inoffizielles Projekt · nicht mit Arcam oder Harman verbunden</p>
</main>

<div class="modal hidden" id="devModal" role="dialog" aria-modal="true" aria-labelledby="devH"><div class="sheet">
  <div class="sheet-h"><div><h2 id="devH">Verstärker</h2><small>Geräte im Netzwerk</small></div><button class="icon" data-close aria-label="Schließen"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg></button></div>
  <div id="devList"></div>
  <button id="scan" style="width:100%;margin:4px 0 22px">Netzwerk durchsuchen</button>
  <div class="label">IP-Adresse manuell</div>
  <div class="row"><input type="text" id="manualIp" placeholder="192.168.1.50" inputmode="decimal" autocomplete="off"><button id="manualGo" class="btn-primary">Verbinden</button></div>
</div></div>

<div class="modal hidden" id="radioModal" role="dialog" aria-modal="true" aria-labelledby="radH"><div class="sheet">
  <div class="sheet-h"><div><h2 id="radH">Sender hinzufügen</h2><small>Belegt: <span id="pcount">0/6</span> · nur auf diesem Gerät gespeichert</small></div><button class="icon" data-close aria-label="Schließen"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg></button></div>
  <div class="search"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="M20 20l-4-4"/></svg>
    <input type="text" id="rq" placeholder="Sender suchen, z. B. Deutschlandfunk" enterkeyhint="search" autocomplete="off"></div>
  <div id="rres" style="margin-top:8px"></div>
  <div class="group" style="margin-top:18px">
    <div class="label">Eigene Stream-Adresse</div>
    <input type="text" id="mName" placeholder="Name" style="margin-bottom:8px">
    <div class="row"><input type="text" id="mUrl" placeholder="http://…" inputmode="url" autocomplete="off"><button id="mAdd">Hinzufügen</button></div>
  </div>
</div></div>

<div class="modal hidden" id="setModal" role="dialog" aria-modal="true" aria-labelledby="setH"><div class="sheet">
  <div class="sheet-h"><div><h2 id="setH">Einstellungen</h2></div><button class="icon" data-close aria-label="Schließen"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg></button></div>
  <div class="group" id="ampSettings">
    <p class="needs-on hidden" id="ampSettingsHint">Diese Einstellungen liest der SA30 nur im eingeschalteten Zustand aus. Schalte ihn ein, um sie zu sehen und zu ändern.</p>
    <div class="label">Display-Helligkeit</div>
    <div class="seg" id="brightness"><button data-v="0">Aus</button><button data-v="1">Gedimmt</button><button data-v="2">Hell</button></div>
    <div class="label">Phono-Tonabnehmer</div>
    <div class="seg" id="phono"><button data-v="0">MM</button><button data-v="1">MC</button></div>
    <div class="label">Auto-Standby ohne Signal</div>
    <div class="select"><select id="autoshutdown" aria-label="Auto-Standby"><option value="" disabled>–</option><option value="0">Aus</option><option value="1">20 Min.</option><option value="2">30 Min.</option><option value="3">1 Std.</option><option value="4">2 Std.</option><option value="5">4 Std.</option></select></div>
    <div class="label">Maximale Lautstärke <b id="maxvolval">–</b></div>
    <input type="range" id="maxvol" min="20" max="99" step="1" aria-label="Maximale Lautstärke">
  </div>
  <div class="group">
    <div class="label">Eingänge anzeigen &amp; umbenennen</div>
    <div id="inputCfg"></div>
  </div>
  <div class="group">
    <div class="label">Gerät</div>
    <dl id="info"></dl>
  </div>
  <div class="group">
    <div class="label">Diagnose</div>
    <p class="sub" style="font-size:14px;margin:0 0 12px">Zeigt, was der Verstärker wirklich antwortet – hilfreich, wenn ein Wert nicht stimmt.</p>
    <div class="row"><button id="diagBtn" style="flex:1">Diagnose erstellen</button><button id="diagCopy" class="hidden">Kopieren</button></div>
    <textarea id="diagOut" class="hidden" readonly></textarea>
  </div>
</div></div>

<script>
const INPUTS=[[6,"CD"],[11,"NET/USB"],[1,"PHONO"],[2,"AUX"],[13,"ARC"],[3,"PVR"],[4,"AV"],[5,"STB"],[7,"BD"],[8,"SAT"],[9,"GAME"]];
const $=id=>document.getElementById(id);
const BUILD="__SA30_BUILD__";
const esc=v=>String(v).replace(/[&<>"]/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"}[c]));
let S={},cfg={};
try{cfg=JSON.parse(localStorage.getItem("sa30cfg")||"{}")}catch(e){}
cfg.hidden=cfg.hidden||[];cfg.names=cfg.names||{};
const saveCfg=()=>{try{localStorage.setItem("sa30cfg",JSON.stringify(cfg))}catch(e){}};
const label=c=>cfg.names[c]||(INPUTS.find(i=>i[0]==c)||[0,"?"])[1];
const ICON={play:'<path d="M8 5v14l11-7z"/>',pause:'<path d="M7 5h3.5v14H7zM13.5 5H17v14h-3.5z"/>',
  plus:'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M5 12h14M12 5v14"/></svg>',
  check:'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>',
  playSm:'<svg viewBox="0 0 24 24" fill="currentColor"><path d="M8 5v14l11-7z"/></svg>',
  amp:'<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><rect x="2.5" y="7" width="19" height="10" rx="2"/><circle cx="16.5" cy="12" r="2.5"/><path d="M6 11h4M6 13.5h2"/></svg>'};

function cmd(action,value){return fetch("/api/cmd",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({action,value})})}

// ---- live state ----
let es,errSeen;
function connectES(){
  es=new EventSource("/events");
  es.onmessage=e=>{const d=JSON.parse(e.data);if(newVersion(d))return;
    // Ablehnungen des SA30 anzeigen (nicht die alte beim ersten Laden)
    if(d.cmd_error){if(errSeen!==undefined&&d.cmd_error.t!==errSeen)toast(d.cmd_error.msg,6000);errSeen=d.cmd_error.t}
    else if(errSeen===undefined)errSeen=null;
    Object.assign(S,d);render()};
  es.onerror=()=>{showBanner("Keine Verbindung zum SA30-Remote-Server – versuche erneut …");};
  es.onopen=()=>render();
}
connectES();
// Nach einem Deployment hat der Server einen anderen Build -> Seite einmal neu laden
function newVersion(d){
  if(!d.build||d.build===BUILD)return false;
  let tried=null;try{tried=sessionStorage.getItem("sa30reload")}catch(e){}
  if(tried===d.build)return false;
  try{sessionStorage.setItem("sa30reload",d.build)}catch(e){}
  toast("Neue Version "+(d.app_version||"")+" – wird geladen …",5000);setTimeout(()=>location.reload(),700);return true}
// Seite im Hintergrund (Tab gewechselt, Handy gesperrt): nach 30 s abmelden, damit der Server die
// Verbindung zum SA30 trennen kann und der Verstärker in den Standby darf. Beim Zurückkehren neu verbinden.
let pauseT,paused=false;
document.addEventListener("visibilitychange",()=>{
  if(document.visibilityState!=="visible"){clearTimeout(pauseT);pauseT=setTimeout(()=>{paused=true;if(es)es.close()},30000);return}
  clearTimeout(pauseT);
  if(paused||(es&&es.readyState===2)){paused=false;connectES()}
  fetch("/api/state",{cache:"no-store"}).then(r=>r.json()).then(newVersion).catch(()=>{})});
function showBanner(t){$("banner").innerHTML=t?'<span class="spin"></span>':"";$("banner").append(t||"");$("banner").classList.toggle("hidden",!t)}

// ---- volume dial ----
const A0=-135,A1=135,R=102,C=120,NT=41;
let localVol=null,volLock=0,volTimer=null,pending=null;
const maxv=()=>S.maxvol||99;
function pt(a,r=R){const t=(a-90)*Math.PI/180;return[C+r*Math.cos(t),C+r*Math.sin(t)]}
(function buildTicks(){let h="";for(let i=0;i<NT;i++){const a=A0+(A1-A0)*i/(NT-1),maj=i%10===0,[x0,y0]=pt(a,maj?108:110),[x1,y1]=pt(a,118);
  h+=`<line class="tick${maj?" major":""}" x1="${x0.toFixed(2)}" y1="${y0.toFixed(2)}" x2="${x1.toFixed(2)}" y2="${y1.toFixed(2)}"/>`}$("ticks").innerHTML=h})();
const ticks=[...document.querySelectorAll(".tick")];
function drawVol(v){
  const f=Math.max(0,Math.min(1,v/maxv())),a=A0+(A1-A0)*f,[x0,y0]=pt(A0),[x,y]=pt(a);
  $("arc").setAttribute("d",f<=0.001?"":`M ${x0} ${y0} A ${R} ${R} 0 ${a-A0>180?1:0} 1 ${x} ${y}`);
  $("knob").style.setProperty("--rot",a+"deg");
  ticks.forEach((t,i)=>t.classList.toggle("lit",f>0&&i/(NT-1)<=f+1e-6));
  $("volnum").textContent=v;$("vol").setAttribute("aria-valuenow",v);
}
function setVol(v){
  v=Math.max(0,Math.min(maxv(),Math.round(v)));localVol=v;volLock=Date.now();drawVol(v);
  pending=v;if(!volTimer)volTimer=setTimeout(()=>{volTimer=null;cmd("volume",pending)},110);
}
const dial=$("vol");let dragging=false;
function angleFromEvent(e){
  const b=dial.getBoundingClientRect(),x=e.clientX-b.left-b.width/2,y=e.clientY-b.top-b.height/2;
  let a=Math.atan2(y,x)*180/Math.PI+90;if(a>180)a-=360;return a;
}
dial.addEventListener("pointerdown",e=>{dragging=true;dial.classList.add("drag");dial.setPointerCapture(e.pointerId);move(e)});
dial.addEventListener("pointermove",e=>{if(dragging)move(e)});
const endDrag=()=>{dragging=false;dial.classList.remove("drag")};
dial.addEventListener("pointerup",endDrag);
dial.addEventListener("pointercancel",endDrag);
function move(e){
  let a=angleFromEvent(e);
  const cur=localVol??S.volume??0,curA=A0+(A1-A0)*cur/maxv();
  if(a<A0||a>A1){a=Math.abs(a-A0)<Math.abs(a-A1)?A0:A1}
  // keine Sprünge über die Lücke unten
  if(Math.abs(a-curA)>120&&dragging&&e.type==="pointermove")return;
  setVol((a-A0)/(A1-A0)*maxv());
}
dial.addEventListener("wheel",e=>{e.preventDefault();setVol((localVol??S.volume??0)+(e.deltaY<0?1:-1))},{passive:false});
$("volup").onclick=()=>setVol((localVol??S.volume??0)+1);
$("voldown").onclick=()=>setVol((localVol??S.volume??0)-1);
$("mute").onclick=()=>{S.mute=!S.mute;render();cmd("mute","toggle")};
document.addEventListener("keydown",e=>{
  if(e.key==="Escape"){closeAll();return}
  if(["INPUT","SELECT","TEXTAREA"].includes(e.target.tagName)||!$("controls").offsetParent||openModal())return;
  if(e.key==="ArrowUp"||e.key==="ArrowRight"&&e.target===dial){setVol((localVol??S.volume??0)+1);e.preventDefault()}
  if(e.key==="ArrowDown"||e.key==="ArrowLeft"&&e.target===dial){setVol((localVol??S.volume??0)-1);e.preventDefault()}
  if(e.key==="m")cmd("mute","toggle")});

// ---- power ----
$("powerOn").onclick=()=>cmd("power","on");
$("powerSmall").onclick=()=>cmd("power","off");

// ---- inputs ----
let inputsKey="";
function renderInputs(){
  const key=JSON.stringify([S.input,cfg]);if(key===inputsKey)return;inputsKey=key;
  const box=$("inputs");box.innerHTML="";
  INPUTS.filter(i=>!cfg.hidden.includes(i[0])).forEach(([c])=>{
    const b=document.createElement("button");b.textContent=label(c);b.className=S.input===c?"on":"";b.title=label(c);
    b.onclick=()=>{S.input=c;render();cmd("input",c)};box.appendChild(b);
  });
}
function renderInputCfg(){
  const box=$("inputCfg");box.innerHTML="";
  INPUTS.forEach(([c,n])=>{
    const row=document.createElement("div");row.className="inrow";
    const sw=document.createElement("label");sw.className="switch";
    const cb=document.createElement("input");cb.type="checkbox";cb.checked=!cfg.hidden.includes(c);cb.setAttribute("aria-label",n+" anzeigen");
    cb.onchange=()=>{cfg.hidden=cb.checked?cfg.hidden.filter(x=>x!==c):[...cfg.hidden,c];saveCfg();render()};
    sw.append(cb,document.createElement("i"));
    const t=document.createElement("input");t.type="text";t.value=cfg.names[c]||"";t.placeholder=n;
    t.oninput=()=>{if(t.value.trim())cfg.names[c]=t.value.trim();else delete cfg.names[c];saveCfg();renderInputs()};
    row.append(sw,t);box.appendChild(row);
  });
}

// ---- now playing ----
const radioActive=()=>S.radio&&S.input===11;
document.querySelectorAll(".transport button").forEach(b=>b.onclick=()=>{
  let t=b.dataset.t;
  if(radioActive()){
    if(t==="playpause"){if(S.net_status===2)post("/api/radio/stop",{});else playStation(S.radio);return}
    const l=P;if(!l.length)return;const i=l.findIndex(p=>p.url===S.radio.url);
    playStation(l[((i<0?0:i)+(t==="next"?1:-1)+l.length)%l.length]);return}
  if(t==="playpause")t=S.net_status===2?"pause":"play";cmd("transport",t)});

// ---- radio ----
const MAXP=6;let editMode=false,presetKey="",P=[];
try{P=JSON.parse(localStorage.getItem("sa30presets")||"[]");if(!Array.isArray(P))P=[]}catch(e){P=[]}
P=P.slice(0,MAXP);
async function post(url,body){const r=await fetch(url,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)});
  const j=await r.json().catch(()=>({}));if(!r.ok)toast(j.error||"Fehler");return r.ok}
let toastT;function toast(t,ms=3500){let el=$("toast");if(!el){el=document.createElement("div");el.id="toast";el.className="toast";el.setAttribute("role","status");document.body.append(el)}
  el.textContent=t;el.classList.remove("hidden");el.style.animation="none";void el.offsetWidth;el.style.animation="";clearTimeout(toastT);toastT=setTimeout(()=>el.classList.add("hidden"),ms)}
function logoEl(st,el){const d=el||document.createElement("div");d.classList.add("logo");d.classList.remove("has");d.textContent="";d.style.backgroundImage="";
  const letter=()=>{d.style.backgroundImage="";d.classList.remove("has");d.textContent=((st.name||"?").trim()[0]||"?").toUpperCase()};
  if(st.favicon){const img=new Image();img.onload=()=>{d.textContent="";d.classList.add("has");d.style.backgroundImage=`url("${st.favicon.replace(/"/g,"%22")}")`};img.onerror=letter;img.src=st.favicon;letter()}else letter();
  return d}
async function playStation(st,el){if(el)el.classList.add("loading");toast("Starte „"+st.name+"“ …",20000);
  const ok=await post("/api/radio/play",{station:st});if(el)el.classList.remove("loading");if(ok)toast("▶  "+st.name,1800)}
function savePresets(l){P=l.slice(0,MAXP);try{localStorage.setItem("sa30presets",JSON.stringify(P))}catch(e){toast("Konnte nicht speichern (privater Modus?)")}presetKey="";renderPresets();refreshAddButtons()}
function addPreset(st){const l=[...P];if(l.some(p=>p.url===st.url)){toast("Schon in deinen Sendern");return false}
  if(l.length>=MAXP){toast("Alle 6 Plätze belegt – entferne erst einen Sender");return false}
  l.push({name:st.name,url:st.url,favicon:st.favicon||"",codec:st.codec||""});savePresets(l);toast("„"+st.name+"“ auf Platz "+l.length,1800);return true}
function refreshAddButtons(){document.querySelectorAll("#rres .res").forEach(r=>{const b=r.querySelector("button.add");
  const has=P.some(p=>p.url===r.dataset.url);b.innerHTML=has?ICON.check:ICON.plus;b.classList.toggle("has",has);b.disabled=!has&&P.length>=MAXP});
  $("pcount").textContent=P.length+"/"+MAXP}
function renderPresets(){
  const l=P,key=JSON.stringify([l,S.radio&&S.radio.url,S.input,S.net_status,editMode]);if(key===presetKey)return;presetKey=key;
  const box=$("presets");box.innerHTML="";
  if(!l.length)box.innerHTML='<p class="empty">Noch keine Sender. Füge bis zu 6 Lieblingssender hinzu – sie werden nur auf diesem Gerät gespeichert.</p>';
  l.forEach((st,i)=>{const b=document.createElement("button");b.className="preset";
    const on=radioActive()&&S.radio.url===st.url;
    if(on)b.classList.add("on");
    b.append(logoEl(st));const sp=document.createElement("span");
    if(on&&S.net_status===2)sp.innerHTML='<span class="eq"><i></i><i></i><i></i></span>';
    sp.append(st.name);b.append(sp);
    if(editMode){
      b.classList.add("edit");
      const x=document.createElement("span");x.className="x";x.textContent="✕";x.title="Entfernen";
      x.onclick=e=>{e.stopPropagation();const n=[...l];n.splice(i,1);savePresets(n)};b.append(x);
      const mv=document.createElement("div");mv.className="mv";
      [["‹",-1],["›",1]].forEach(([t,d])=>{const m=document.createElement("span");m.textContent=t;
        m.onclick=e=>{e.stopPropagation();const j=i+d;if(j<0||j>=l.length)return;const n=[...l];[n[i],n[j]]=[n[j],n[i]];savePresets(n)};mv.append(m)});
      b.append(mv);
    }else b.onclick=()=>playStation(st,b);
    box.append(b)});
  $("radioEdit").textContent=editMode?"Fertig":"Bearbeiten";$("radioEdit").classList.toggle("hidden",!l.length&&!editMode);
  const full=l.length>=MAXP;$("radioAdd").textContent=full?"Sender suchen · 6/6 belegt":"+ Sender hinzufügen  ·  "+l.length+"/"+MAXP;
}
$("radioEdit").onclick=()=>{editMode=!editMode;presetKey="";renderPresets()};
$("radioAdd").onclick=()=>{open("radioModal");if(!$("rres").children.length)search("")};
let sT;$("rq").oninput=()=>{clearTimeout(sT);sT=setTimeout(()=>search($("rq").value.trim()),400)};
let sSeq=0;
async function search(q){const my=++sSeq,box=$("rres");box.innerHTML='<p class="sub"><span class="spin"></span>Suche …</p>';
  let r,j;try{r=await fetch("/api/radio/search?q="+encodeURIComponent(q));j=await r.json()}catch(e){}
  if(my!==sSeq)return;box.innerHTML="";
  if(!r||!r.ok||!Array.isArray(j)){const p=document.createElement("p");p.className="sub";p.textContent=(j&&j.error)||"Suche fehlgeschlagen";box.append(p);return}
  const h=document.createElement("div");h.className="label";h.style.margin="14px 0 2px";h.textContent=q?(j.length?j.length+" Treffer":"Nichts gefunden"):"Beliebt in Deutschland";box.append(h);
  j.forEach(st=>{const row=document.createElement("div");row.className="res";row.dataset.url=st.url;
    const info=document.createElement("div"),nb=document.createElement("b"),sm=document.createElement("small");
    nb.textContent=st.name;sm.textContent=[st.country,st.codec,st.bitrate?st.bitrate+" kbit/s":""].filter(Boolean).join(" · ");info.append(nb,sm);
    const pl=document.createElement("button");pl.innerHTML=ICON.playSm;pl.title="Probehören";pl.setAttribute("aria-label","Probehören");pl.onclick=()=>playStation(st);
    const ad=document.createElement("button");ad.className="add";ad.title="Zu meinen Sendern";ad.setAttribute("aria-label","Zu meinen Sendern");ad.onclick=()=>addPreset(st);
    row.append(logoEl(st),info,pl,ad);box.append(row)});
  refreshAddButtons();
}
$("mAdd").onclick=()=>{const url=$("mUrl").value.trim(),name=$("mName").value.trim();
  if(!/^https?:\/\//.test(url)){toast("Bitte eine Adresse mit http:// oder https:// eingeben");return}
  if(addPreset({name:name||url.replace(/^https?:\/\//,"").split("/")[0],url})){$("mUrl").value="";$("mName").value=""}};

// ---- sound & settings ----
function seg(id,action,cur){
  document.querySelectorAll("#"+id+" button").forEach(b=>{
    b.classList.toggle("on",String(cur)===b.dataset.v);
    b.onclick=()=>cmd(action,isNaN(+b.dataset.v)?b.dataset.v:+b.dataset.v);
  });
}
const fill=el=>el.style.setProperty("--p",((el.value-el.min)/(el.max-el.min)*100)+"%");
let balTimer;
$("balance").oninput=e=>{const v=+e.target.value;$("balval").textContent=balText(v);clearTimeout(balTimer);balTimer=setTimeout(()=>cmd("balance",v),120)};
$("balance").ondblclick=()=>{$("balance").value=0;cmd("balance",0)};
const balText=v=>v===0?"Mitte":v<0?`${-v} dB links`:`${v} dB rechts`;
$("dac").onchange=e=>cmd("dac",+e.target.value);
$("autoshutdown").onchange=e=>cmd("autoshutdown",+e.target.value);
$("maxvol").oninput=e=>{$("maxvolval").textContent=e.target.value;fill(e.target)};
$("maxvol").onchange=e=>cmd("maxvol",+e.target.value);

// ---- Klang ein-/ausklappen (startet immer zugeklappt) ----
$("soundToggle").onclick=()=>{const c=$("sound"),o=!c.classList.contains("open");
  c.classList.toggle("open",o);c.classList.remove("done");$("soundToggle").setAttribute("aria-expanded",o);
  const inner=c.querySelector(".fold-in");if(o)inner.removeAttribute("inert");else inner.setAttribute("inert","");
  clearTimeout(foldT);if(o)foldT=setTimeout(()=>c.classList.add("done"),380)};
let foldT;

// ---- modals ----
const openModal=()=>document.querySelector(".modal:not(.hidden)");
function lock(){document.documentElement.classList.toggle("lock",!!openModal())}
function open(id){$(id).classList.remove("hidden");lock()}
function close(m){m.classList.add("hidden");lock()}
function closeAll(){document.querySelectorAll(".modal").forEach(m=>m.classList.add("hidden"));lock()}
document.querySelectorAll(".modal").forEach(m=>{m.addEventListener("click",e=>{if(e.target===m||e.target.closest("[data-close]"))close(m)})});
$("openSettings").onclick=()=>{renderInputCfg();cmd("refresh");open("setModal")};
$("diagBtn").onclick=async()=>{
  const b=$("diagBtn");b.disabled=true;b.innerHTML='<span class="spin"></span>Lese Gerät aus …';
  await cmd("refresh");await new Promise(r=>setTimeout(r,6000));
  const t=await (await fetch("/api/diag")).text();
  $("diagOut").value=t;$("diagOut").classList.remove("hidden");$("diagCopy").classList.remove("hidden");
  b.disabled=false;b.textContent="Neu erstellen";
};
$("diagCopy").onclick=async()=>{const t=$("diagOut");
  try{await navigator.clipboard.writeText(t.value)}catch(e){t.select();document.execCommand("copy")}
  $("diagCopy").textContent="Kopiert ✓";setTimeout(()=>$("diagCopy").textContent="Kopieren",1500)};
const openDevices=()=>{open("devModal");if(!$("devList").children.length)doScan()};
$("openDevices").onclick=openDevices;$("offPick").onclick=openDevices;
async function doScan(){
  const b=$("scan");b.disabled=true;b.innerHTML='<span class="spin"></span>Suche im Netzwerk …';
  try{
    const list=await (await fetch("/api/scan")).json();const box=$("devList");box.innerHTML="";
    if(!list.length)box.innerHTML='<p class="sub" style="margin:4px 0 14px">Kein Gerät gefunden. Ist der SA30 im selben Netz und nicht im tiefen Standby? Sonst die IP-Adresse unten eintragen.</p>';
    list.forEach(d=>{const el=document.createElement("button");el.className="dev";const cur=d.ip===S.host&&S.connected;
      el.innerHTML=`<span class="devicon">${ICON.amp}</span><div><b></b><small></small></div><span class="chev${cur?" ok":""}">${cur?"✓":"›"}</span>`;
      el.querySelector("b").textContent=d.name||d.model;el.querySelector("small").textContent=`${d.model} · ${d.ip}`;
      el.onclick=()=>connectTo(d.ip);box.appendChild(el)});
  }catch(e){toast("Suche fehlgeschlagen")}
  b.disabled=false;b.textContent="Erneut suchen";
}
$("scan").onclick=doScan;
$("manualGo").onclick=()=>connectTo($("manualIp").value);
$("manualIp").onkeydown=e=>{if(e.key==="Enter")connectTo($("manualIp").value)};
async function connectTo(ip){
  const r=await fetch("/api/connect",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({ip})});
  if(r.ok){S={host:ip.trim()};close($("devModal"));render()}else toast("Ungültige IP-Adresse");
}

// Einstellungen (Dialog): auch im Standby rendern, dann ausgegraut, weil der SA30 sie nur eingeschaltet meldet
function renderSettings(on){
  $("ampSettings").classList.toggle("off",!on);$("ampSettingsHint").classList.toggle("hidden",on);
  [...$("ampSettings").children].forEach(el=>{if(!el.classList.contains("needs-on"))el.toggleAttribute("inert",!on)});
  seg("brightness","brightness",S.brightness);seg("phono","phono",S.phono);
  $("autoshutdown").value=S.autoshutdown??"";
  if(document.activeElement!==$("maxvol")){$("maxvol").disabled=S.maxvol==null;$("maxvol").value=S.maxvol??20;fill($("maxvol"));$("maxvolval").textContent=S.maxvol??(on?"wird gelesen …":"–")}
  const info=[["App-Version",S.app_version?S.app_version+" ("+S.build+")":null],["Modell",S.model],["Firmware",S.version],["IP",S.host],["Samplerate",S.samplerate],
    ["Signal",S.input_present==null?null:(S.input_present?"vorhanden":"kein Signal")],
    ["Prozessor-Modus",S.proc_mode==null?null:(S.proc_mode?"aktiv":"aus")],["Kopfhörer",S.headphones==null?null:(S.headphones?"eingesteckt":"nein")],
    ["Temperatur Endstufe",S.temp_output!=null?S.temp_output+" °C":null],["Temperatur Lifter",S.temp_lifter!=null?S.temp_lifter+" °C":null],
    ["Schutzschaltung",S.dc_offset==null&&S.short_circuit==null?null:((S.dc_offset||S.short_circuit)?"<span class=warn>Fehler!</span>":"OK")]];
  $("info").innerHTML=info.filter(r=>r[1]!=null&&r[1]!=="").map(r=>`<dt>${r[0]}</dt><dd>${r[0]==="Schutzschaltung"?r[1]:esc(r[1])}</dd>`).join("");
}
// ---- render ----
let firstRender=true,eqKey="";
function render(){
  showBanner(!paused&&es&&es.readyState===2?"Keine Verbindung zum SA30-Remote-Server …":"");
  const on=S.connected&&S.power===true,standby=S.connected&&S.power===false;
  $("dot").className="dot"+(on?" ok":standby?" idle":"");
  const lost=!!S.host&&!S.connected&&!!S.conn_error;
  $("status").textContent=S.connected?(S.power==null?"Lese Gerät aus":S.power?"Eingeschaltet":"Standby")+" · "+S.host
    :lost?"Nicht erreichbar · "+S.host:(S.host?"Verbinde mit "+S.host+" …":"Kein Gerät ausgewählt");
  $("devname").textContent=S.name||S.model||"SA30";
  $("offline").classList.toggle("hidden",on||standby);
  if(!on&&!standby){
    const known=S.hasOwnProperty("host"),has=!!S.host||!known;
    $("offLoader").classList.toggle("hidden",!has||lost);$("offLost").classList.toggle("hidden",!lost);
    $("offRetry").classList.toggle("hidden",!lost);$("offPick").classList.toggle("hidden",!known);
    $("offTitle").textContent=!known?"Verbinde …":lost?"Verstärker nicht erreichbar":has?(S.connected?"Lese Gerät aus …":"Verbinde mit "+S.host):"Kein Verstärker ausgewählt";
    $("offText").textContent=!known?"Einen Moment bitte."
      :lost?"Keine Antwort von "+S.host+". Ist der SA30 am Netzschalter ausgeschaltet oder ist Netzwerk-Standby deaktiviert? Sobald er wieder antwortet, geht es hier automatisch weiter."
      :has?"Die Verbindung zum Verstärker wird aufgebaut. Klappt das nicht, prüfe Netzwerk-Standby am SA30 oder wähle ein anderes Gerät.":"Suche deinen Arcam SA30 im Netzwerk oder gib seine IP-Adresse ein.";
    $("offPick").textContent=has?"Anderes Gerät wählen":"Verstärker suchen";
  }
  $("standby").classList.toggle("hidden",!standby);
  $("controls").classList.toggle("hidden",!on);
  $("powerSmall").classList.toggle("hidden",!on);
  if(firstRender&&S.hasOwnProperty("host")){firstRender=false;if(!S.host){openDevices()}}
  renderSettings(on);
  if(!on)return;
  if(Date.now()-volLock>900){localVol=null;drawVol(S.volume??0)}
  $("vol").setAttribute("aria-valuemax",maxv());
  $("vol").classList.toggle("muted",!!S.mute);
  $("vollabel").textContent=S.mute?"Stumm":(S.headphones?"Kopfhörer":"Lautstärke");
  $("mute").classList.toggle("on",!!S.mute);$("muteText").textContent=S.mute?"Stumm an":"Stumm";
  $("muteWave").setAttribute("d",S.mute?"M16 9.5l5 5M21 9.5l-5 5":"M15.5 9a4 4 0 0 1 0 6M18 6.5a7.5 7.5 0 0 1 0 11");
  renderInputs();
  // now playing
  const net=S.input===11;$("np").classList.toggle("hidden",!net);
  renderPresets();
  if(net){
    const ra=radioActive(),art=$("npLogo");
    if(ra){
      if(art.dataset.u!==S.radio.url){art.dataset.u=S.radio.url;art.className="art";logoEl(S.radio,art)}
      $("npTitle").textContent=S.radio.name;
      $("npArtist").textContent=[S.np_title,S.np_artist].filter(x=>x&&x!==S.radio.name).join(" — ")||(S.net_status===2?"Live":S.net_status===1?"Verbinde …":"Gestoppt");
    }else{
      if(art.dataset.u){art.dataset.u="";art.className="art";art.style.backgroundImage="";art.innerHTML='<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M9 18V5l11-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="17" cy="16" r="3"/></svg>'}
      $("npTitle").textContent=S.np_title||(S.net_status===2?"Wiedergabe":"Nichts aktiv");
      $("npArtist").textContent=[S.np_artist,S.np_album].filter(Boolean).join(" — ");}
    $("npHead").innerHTML=S.net_status===2?'<span class="eq" style="color:var(--accent)"><i></i><i></i><i></i></span>Läuft gerade':"Läuft gerade";
    const chips=[radioActive()?"Webradio":S.np_app,S.np_encoder,S.np_rate].filter(Boolean);
    $("npChips").innerHTML="";chips.forEach(c=>{const s=document.createElement("span");s.className="chip";s.textContent=c;$("npChips").appendChild(s)});
    $("ppIcon").innerHTML=S.net_status===2?ICON.pause:ICON.play;
  }
  // sound
  if(document.activeElement!==$("balance")){
    $("balance").disabled=S.balance==null;$("balance").value=S.balance??0;
    $("balval").textContent=S.balance==null?"wird gelesen …":balText(S.balance)}
  const slots=new Map();(S.eq_names||[]).forEach((n,i)=>{if(n)slots.set(i+1,n)});
  if(S.roomeq>=1&&S.roomeq<=6&&!slots.has(S.roomeq))slots.set(S.roomeq,"EQ "+S.roomeq);
  if(!slots.size&&S.roomeq!==10)slots.set(1,"EQ 1");
  const ek=JSON.stringify([...slots]);
  if(ek!==eqKey){eqKey=ek;const eq=$("roomeq");eq.innerHTML="";
    [[0,"Aus"],...[...slots].sort((a,b)=>a[0]-b[0])].forEach(([v,n])=>{const b=document.createElement("button");b.dataset.v=v;b.textContent=n;eq.appendChild(b)})}
  seg("roomeq","roomeq",S.roomeq===10?0:S.roomeq);
  $("eqHint").classList.toggle("hidden",S.roomeq!==10);
  const eqOn=S.roomeq>=1&&S.roomeq<=6;
  $("eqState").textContent=S.eq_busy?"wird umgeschaltet …":S.roomeq==null?"wird gelesen …":(eqOn?"Dirac aktiv · "+(slots.get(S.roomeq)||"EQ "+S.roomeq):"Dirac aus");
  $("eqState").classList.toggle("active",eqOn);
  const sum=[S.roomeq==null?"":eqOn?"<b>Dirac</b> "+esc(slots.get(S.roomeq)||"EQ "+S.roomeq):"Dirac aus",
    S.balance?balText(S.balance):"",S.direct?"<b>Direct</b>":""].filter(Boolean);
  $("soundSum").innerHTML=sum.join(" · ");
  $("dac").value=S.dac??"";
  seg("direct","direct",S.direct==null?null:(S.direct?"on":"off"));
}
render();
</script>
</body>
</html>
"""


def main():
    ap = argparse.ArgumentParser(description="Web-Fernbedienung für den Arcam SA30")
    ap.add_argument("--port", type=int, default=int(os.environ.get("SA30_PORT") or 8030),
                    help="Port der Web-Oberfläche (Standard 8030)")
    ap.add_argument("--host", default=os.environ.get("SA30_HOST") or None,
                    help="IP-Adresse des SA30 (sonst gespeicherte bzw. Suche in der App)")
    args = ap.parse_args()
    global HTTP_PORT
    HTTP_PORT = args.port
    cfg = load_cfg()
    host = args.host or cfg.get("host")
    if "presets" in cfg:  # alte Versionen haben Sender auf dem Server gespeichert -> entfernen
        with CFG_LOCK:
            cfg.pop("presets", None)
            try:
                with open(CONFIG, "w") as f:
                    json.dump(cfg, f, indent=1)
            except OSError:
                pass
    AMP.publish(host=host)
    if host:
        AMP.set_host(host)
    srv = ThreadingHTTPServer(("0.0.0.0", args.port), Handler)
    srv.daemon_threads = True
    ips = ", ".join(f"http://{ip}:{args.port}" for ip in local_ipv4s())
    print(f"SA30 Remote {VERSION} ({BUILD}) läuft: http://localhost:{args.port}  (im Netzwerk: {ips})")
    if AUTH_PASS:
        print(f"Passwortschutz aktiv (Benutzer: {AUTH_USER})")

    def stop(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, stop)  # sauber beenden bei "docker stop"
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
