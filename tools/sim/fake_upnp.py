"""Simulierter UPnP-Renderer (SSDP + Beschreibung + AVTransport) und Radiosender mit .pls-Playlist.

Spielt die Wiedergabe nach: Position, Pause, Seek, Titelende (Dauer aus den DIDL-Metadaten), SetNextAVTransportURI.
FAKE_SPEED=10  Zeit läuft 10x schneller (Titelwechsel schnell testen)
FAKE_GAPLESS=0 SetNextAVTransportURI wird abgelehnt (401), dann muss der Server selbst weiterschalten
FAKE_DIDLS=0   Formatliste (GetProtocolInfo) ohne DIDL_S-Playlists
FAKE_EVENTS=1   UPnP-Ereignisse (SUBSCRIBE/NOTIFY mit LastChange); 0 = keine eventSubURL, deaf = Abo ja, aber nie eine Meldung
FAKE_MIME_STRICT=1 wie Rygel 0.38.3 + Harman-Player: Playlist-Titel mit anderem Medientyp als die letzte Einzeladresse bleiben in TRANSITIONING hängen
Playlists (DIDL_S per HEAD mit contentFeatures.dlna.org wie bei Rygel, sowie M3U) werden selbst durchgespielt, Next/Previous.
"""
import socket, threading, re, time, os, html, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

SPEED = float(os.environ.get("FAKE_SPEED", "1"))
GAPLESS = os.environ.get("FAKE_GAPLESS", "1") != "0"
DIDLS = os.environ.get("FAKE_DIDLS", "1") != "0"
STRICT = os.environ.get("FAKE_MIME_STRICT", "0") == "1"
EVENTS = os.environ.get("FAKE_EVENTS", "1")
SUBS = {}  # SID -> Rückmeldeadresse
# Formatliste wie bei Rygel (gekürzt); ob der echte SA30 DIDL_S meldet, ist unbekannt
SINK = ",".join(["http-get:*:audio/flac:*", "http-get:*:audio/x-flac:*", "http-get:*:audio/mpeg:DLNA.ORG_PN=MP3",
                 "http-get:*:audio/mp4:DLNA.ORG_PN=AAC_ISO_320", "http-get:*:audio/L16;rate=44100;channels=2:DLNA.ORG_PN=LPCM",
                 "http-get:*:audio/x-mpegurl:*"] + (["http-get:*:text/xml:DLNA.ORG_PN=DIDL_S"] if DIDLS else []))
AVT_ACTIONS = ["SetAVTransportURI", "SetNextAVTransportURI", "GetMediaInfo", "GetTransportInfo", "GetPositionInfo",
               "Stop", "Play", "Pause", "Seek", "Next", "Previous", "GetCurrentTransportActions"]
SCPD = ('<?xml version="1.0"?><scpd xmlns="urn:schemas-upnp-org:service-1-0"><actionList>'
        + "".join(f"<action><name>{a}</name></action>" for a in AVT_ACTIONS) + "</actionList></scpd>")

DESC = """<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>SA30</friendlyName>
<serviceList><service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType><controlURL>/rc</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/upnp/control/avt</controlURL><SCPDURL>/avt.xml</SCPDURL>""" + ("<eventSubURL>/upnp/event/avt</eventSubURL>" if EVENTS != "0" else "") + """</service>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><controlURL>/upnp/control/cm</controlURL><SCPDURL>/cm.xml</SCPDURL></service>
</serviceList></device></root>"""

lock = threading.Lock()
R = {"uri": "", "dur": 0.0, "state": "NO_MEDIA_PRESENT", "base": 0.0, "t0": 0.0, "next": "", "nextdur": 0.0, "title": "",
     "pl": [], "pli": 0, "plsuri": "", "mime": "", "meta": ""}


def mime_of(meta):
    m = re.search(r'protocolInfo="[^:]*:[^:]*:([^:"]*)', html.unescape(meta))
    return m.group(1) if m else ""


def load_playlist(uri):
    """Wie Rygel: HEAD, bei text/xml + DIDL_S die DIDL-Liste lesen; M3U zusätzlich. Sonst None."""
    try:
        h = urllib.request.urlopen(urllib.request.Request(uri, method="HEAD"), timeout=5)
        ct, feats = h.headers.get("Content-Type", ""), h.headers.get("contentFeatures.dlna.org", "")
        if not (ct == "text/xml" and "DIDL_S" in feats) and "mpegurl" not in ct:  # Rygel 0.38.3: wörtlich
            return None
        body = urllib.request.urlopen(uri, timeout=5).read().decode()
    except Exception as e:
        print("Playlist nicht lesbar:", e, flush=True)
        return None
    out = []
    if "mpegurl" in ct:
        title, dur = "", 0.0
        for line in body.splitlines():
            if line.startswith("#EXTINF:"):
                d, _, title = line[8:].partition(",")
                dur = float(d or 0)
            elif line and not line.startswith("#"):
                out.append((line.strip(), dur, title, "")); title, dur = "", 0.0
    else:
        for item in re.findall(r"<item.*?</item>", body, re.S):
            res = re.search(r"<res[^>]*>(.*?)</res>", item, re.S)
            if res:
                out.append((html.unescape(res.group(1)), dur_of(item), title_of(item), mime_of(item)))
    print("PLAYLIST", ct, len(out), "Titel", flush=True)
    return out


def pl_go(i):
    u, d, t, m = R["pl"][i]
    R.update(pli=i, uri=u, dur=d, title=t, base=0.0, t0=time.time())
    if STRICT and m != R["mime"]:
        R.update(state="TRANSITIONING")  # Player kann den Typ nicht dekodieren
        print("PLAYLIST Titel", i + 1, t, "hängt (Typ", m, "statt", R["mime"] + ")", flush=True)
        return
    if R["state"] == "TRANSITIONING":
        R.update(state="PLAYING")
    print("PLAYLIST Titel", i + 1, t, flush=True)


def dur_of(meta):
    m = re.search(r'duration="(\d+):(\d+):(\d+(?:\.\d+)?)"', html.unescape(meta))
    return int(m.group(1)) * 3600 + int(m.group(2)) * 60 + float(m.group(3)) if m else 0.0


def title_of(meta):
    m = re.search(r"<dc:title>(.*?)</dc:title>", html.unescape(meta))
    return html.unescape(m.group(1)) if m else ""


def pos():
    if R["state"] == "PLAYING":
        return R["base"] + (time.time() - R["t0"]) * SPEED
    return R["base"]


def advance():
    """Titelende: vorab übergebenen Titel spielen oder stoppen."""
    if R["state"] == "PLAYING" and R["dur"] > 0 and pos() >= R["dur"]:
        if R["pl"]:
            if R["pli"] + 1 < len(R["pl"]):
                pl_go(R["pli"] + 1)
            else:
                print("PLAYLIST ENDE", flush=True)
                R.update(state="STOPPED", base=0.0)
        elif R["next"]:
            print("GAPLESS ->", R["nexttitle"], flush=True)
            R.update(uri=R["next"], dur=R["nextdur"], title=R["nexttitle"], base=0.0, t0=time.time(), next="")
        else:
            print("ENDE", R["title"], flush=True)
            R.update(state="STOPPED", base=0.0)


def hms(s):
    s = int(s)
    return f"{s // 3600}:{s // 60 % 60:02d}:{s % 60:02d}"


def ticker():
    while True:
        time.sleep(0.2)
        with lock:
            advance()


class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def do_GET(self):
        self.path = self.path.split("?")[0]
        if self.path == "/desc.xml":
            b = DESC.encode(); ct = "text/xml"
        elif self.path == "/avt.xml":
            b = SCPD.encode(); ct = "text/xml"
        elif self.path == "/station.pls":
            b = b"[playlist]\nNumberOfEntries=1\nFile1=http://127.0.0.1:8099/live.mp3\n"; ct = "audio/x-scpls"
        elif self.path == "/live.mp3":
            self.send_response(200); self.send_header("Content-Type", "audio/mpeg"); self.end_headers()
            self.wfile.write(b"\xff\xfb" * 100); return
        else:
            self.send_response(404); self.end_headers(); return
        self.send_response(200); self.send_header("Content-Type", ct); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)

    def reply(self, action, inner="", code=200):
        if code != 200:
            b = (f'<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError>'
                 f'<errorCode>{inner}</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>').encode()
        else:
            b = (f'<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:{action}Response '
                 f'xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">{inner}</u:{action}Response></s:Body></s:Envelope>').encode()
        self.send_response(code); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)

    def do_SUBSCRIBE(self):
        sid = self.headers.get("SID")
        with lock:
            if sid:
                ok = sid in SUBS
                print("SUBSCRIBE verlängert" if ok else "SUBSCRIBE unbekannte SID", flush=True)
            else:
                cb = re.findall(r"<([^>]+)>", self.headers.get("CALLBACK", ""))
                ok = bool(cb)
                if ok:
                    sid = "uuid:fake-" + str(time.time())
                    SUBS[sid] = cb[0]
                    print("SUBSCRIBE", cb, flush=True)
        self.send_response(200 if ok else 412)
        if ok:
            self.send_header("SID", sid); self.send_header("TIMEOUT", "Second-300")
        self.send_header("Content-Length", "0"); self.end_headers()

    def do_UNSUBSCRIBE(self):
        with lock:
            SUBS.pop(self.headers.get("SID", ""), None)
        print("UNSUBSCRIBE", flush=True)
        self.send_response(200); self.send_header("Content-Length", "0"); self.end_headers()

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        action = self.headers["SOAPACTION"].split("#")[1].strip('"')
        if action == "GetProtocolInfo":
            print("SOAP GetProtocolInfo", flush=True)
            return self.reply(action, f"<Source></Source><Sink>{html.escape(SINK)}</Sink>")
        tag = lambda t: (re.search(f"<{t}>(.*?)</{t}>", body, re.S) or [None, ""])[1]
        with lock:
            advance()
            if action == "SetAVTransportURI":
                meta = tag("CurrentURIMetaData")
                R["meta"] = html.unescape(meta)
                R.update(uri=html.unescape(tag("CurrentURI")), dur=dur_of(meta), title=title_of(meta), state="STOPPED", base=0.0, next="",
                         pl=[], pli=0, plsuri="")
                if "DIDL_S" not in html.unescape(meta) and "mpegurl" not in html.unescape(meta):
                    R["mime"] = mime_of(meta)  # nur Einzeladressen setzen den Typ (wie Rygel 0.38.3)
                pl = load_playlist(R["uri"]) if "DIDL_S" in html.unescape(meta) or "mpegurl" in html.unescape(meta) else None
                if pl:
                    R.update(plsuri=R["uri"], pl=pl)
                    pl_go(0)
                print("SOAP", action, R["uri"], "meta-ok" if "audioBroadcast" in body else "", "musicTrack" if "musicTrack" in body else "",
                      R["title"], f"{R['dur']:.0f}s" if R["dur"] else "", flush=True)
            elif action == "SetNextAVTransportURI":
                if not GAPLESS:
                    print("SOAP SetNext abgelehnt", flush=True)
                    return self.reply(action, "401", 500)
                meta = tag("NextURIMetaData")
                R.update(next=html.unescape(tag("NextURI")), nextdur=dur_of(meta), nexttitle=title_of(meta))
                print("SOAP SetNext", R["nexttitle"] or "(leer)", flush=True)
            elif action == "Play":
                if R["uri"] and R["state"] != "PLAYING":
                    R.update(state="PLAYING", t0=time.time())
                print("SOAP Play", R["title"], flush=True)
            elif action == "Pause":
                if R["state"] == "PLAYING":
                    R.update(base=pos(), state="PAUSED_PLAYBACK")
                print("SOAP Pause", flush=True)
            elif action == "Stop":
                R.update(state="STOPPED" if R["uri"] else "NO_MEDIA_PRESENT", base=0.0)
            elif action == "Seek" and tag("Unit") == "TRACK_NR":
                i = int(tag("Target")) - 1
                if not R["pl"] or not 0 <= i < len(R["pl"]):
                    return self.reply(action, "711", 500)
                pl_go(i)
                print("SOAP Seek TRACK_NR", i + 1, flush=True)
            elif action == "Seek":
                h, m, s = tag("Target").split(":")
                R.update(base=int(h) * 3600 + int(m) * 60 + float(s), t0=time.time())
                print("SOAP Seek", tag("Target"), flush=True)
            elif action in ("Next", "Previous") and R["pl"]:
                i = R["pli"] + (1 if action == "Next" else -1)
                if not 0 <= i < len(R["pl"]):
                    return self.reply(action, "711", 500)
                pl_go(i)
            elif action == "GetMediaInfo":
                return self.reply(action, f"<NrTracks>{len(R['pl']) or (1 if R['uri'] else 0)}</NrTracks>"
                                          f"<CurrentURI>{html.escape(R['plsuri'] or R['uri'])}</CurrentURI>"
                                          f"<CurrentURIMetaData>{html.escape(R['meta'])}</CurrentURIMetaData>")
            elif action == "GetTransportInfo":
                return self.reply(action, f"<CurrentTransportState>{R['state']}</CurrentTransportState>"
                                          "<CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>")
            elif action == "GetPositionInfo":
                return self.reply(action, f"<Track>{R['pli'] + 1}</Track><TrackDuration>{hms(R['dur']) if R['dur'] else '0:00:00'}</TrackDuration>"
                                          f"<TrackMetaData>{html.escape('<DIDL-Lite><item><dc:title>' + html.escape(R['title']) + '</dc:title></item></DIDL-Lite>')}</TrackMetaData>"
                                          f"<TrackURI>{html.escape(R['uri'])}</TrackURI><RelTime>{hms(pos())}</RelTime>")
            else:
                print("SOAP", action, flush=True)
        self.reply(action)


def notify(cb, sid, seq):
    lc = (f'<Event xmlns="urn:schemas-upnp-org:metadata-1-0/AVT/"><InstanceID val="0"><TransportState val="{R["state"]}"/>'
          f'<CurrentTrackURI val="{html.escape(R["uri"])}"/></InstanceID></Event>')
    b = (f'<?xml version="1.0"?><e:propertyset xmlns:e="urn:schemas-upnp-org:event-1-0"><e:property><LastChange>{html.escape(lc)}'
         f'</LastChange></e:property></e:propertyset>').encode()
    req = urllib.request.Request(cb, data=b, method="NOTIFY", headers={"Content-Type": 'text/xml; charset="utf-8"',
                                 "NT": "upnp:event", "NTS": "upnp:propchange", "SID": sid, "SEQ": str(seq)})
    try:
        urllib.request.urlopen(req, timeout=3).read()
        print("NOTIFY", R["state"], "->", cb.split("/upnp/")[0], flush=True)
    except Exception as e:
        print("NOTIFY fehlgeschlagen:", e, flush=True)


def eventer():
    last, seq = None, {}
    while True:
        time.sleep(0.2)
        with lock:
            cur = (R["state"], R["uri"])
            subs = dict(SUBS)
        for sid, cb in subs.items():
            if sid not in seq:  # erste Meldung mit dem ganzen Zustand
                seq[sid] = 0
                notify(cb, sid, 0)
            elif cur != last:
                seq[sid] += 1
                notify(cb, sid, seq[sid])
        last = cur


def ssdp():
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("127.0.0.1", 1900))
    while True:
        d, a = s.recvfrom(4096)
        if b"M-SEARCH" in d:
            s.sendto(b"HTTP/1.1 200 OK\r\nST: x\r\nLOCATION: http://127.0.0.1:8099/desc.xml\r\n\r\n", a)


threading.Thread(target=ssdp, daemon=True).start()
threading.Thread(target=ticker, daemon=True).start()
if EVENTS == "1":
    threading.Thread(target=eventer, daemon=True).start()
ThreadingHTTPServer(("127.0.0.1", 8099), H).serve_forever()
