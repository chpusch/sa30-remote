"""Simulierter Navidrome/Subsonic-Server (Teil der API, den SA30 Remote nutzt), HTTP 127.0.0.1:4533.

Start:  python3 tools/sim/fake_subsonic.py
Anmeldung: API-Schlüssel "testapikey" (OpenSubsonic apiKeyAuthentication) oder Benutzer "musik" / Passwort "test" (Token + Salz).
FAKE_SS_PLAIN=1  klassischer Subsonic-Server ohne OpenSubsonic-Erweiterungen (wie ältere Server): nur Benutzer/Passwort,
                 keine Formatentscheidung.
"""
import json, os, hashlib, random
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs
import fake_library as L

PLAIN = os.environ.get("FAKE_SS_PLAIN") == "1"
KEY = "testapikey"
USERS = {"musik": "test"}


def album_json(a, songs=False):
    d = dict(id=a["id"], name=a["name"], artist=a["artist"], artistId=a["artistId"], coverArt=a["id"], songCount=len(a["tracks"]),
             year=a["year"], duration=sum(t["duration"] for t in a["tracks"]))
    if a["starred"]:
        d["starred"] = "2026-01-01T00:00:00Z"
    if songs:
        d["song"] = [song_json(t) for t in a["tracks"]]
    return d


def song_json(t):
    f = t["fmt"]
    d = dict(id=t["id"], parent=t["albumId"], isDir=False, title=t["title"], album=t["album"], albumId=t["albumId"], artist=t["artist"],
             artistId=t["artistId"], track=t["track"], discNumber=t["disc"], year=t["year"], duration=t["duration"], coverArt=t["albumId"],
             suffix=f["suffix"], contentType=f["mime"], bitRate=f["kbps"], size=t["duration"] * f["kbps"] * 125, type="music")
    if not PLAIN:
        d.update(samplingRate=f["rate"], bitDepth=f["bits"], channelCount=2)
    return d


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a): pass

    def send(self, code, body, ct="application/json"):
        if isinstance(body, (dict, list)):
            body = json.dumps(body)
        if isinstance(body, str):
            body = body.encode()
        self.send_response(code); self.send_header("Content-Type", ct); self.send_header("Content-Length", str(len(body))); self.end_headers()
        self.wfile.write(body)

    def ok(self, **kw):
        r = {"status": "ok", "version": "1.16.1"}
        if not PLAIN:
            r.update(type="navidrome", serverVersion="0.65.0 (sim)", openSubsonic=True)
        else:
            r.update(type="gonic", serverVersion="0.16.4")
        r.update(kw)
        self.send(200, {"subsonic-response": r})

    def err(self, code, msg):
        r = {"status": "failed", "version": "1.16.1", "error": {"code": code, "message": msg}}
        if not PLAIN:
            r.update(type="navidrome", serverVersion="0.65.0 (sim)", openSubsonic=True)
        self.send(200, {"subsonic-response": r})

    def do_GET(self): self.handle_req(None)

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        self.handle_req(self.rfile.read(n) if n else b"")

    def auth(self, q):
        g = lambda k: q.get(k, [""])[0]
        if g("apiKey"):
            if PLAIN:
                return 42, "API keys not supported"
            if any(g(k) for k in ("u", "t", "s", "p")):
                return 43, "Multiple conflicting authentication mechanisms provided"
            return (0, "") if g("apiKey") == KEY else (44, "Invalid API key")
        u, t, s = g("u"), g("t"), g("s")
        if not u:
            return 10, "Required parameter is missing: u"
        pw = USERS.get(u)
        if pw and t and s and hashlib.md5((pw + s).encode()).hexdigest() == t:
            return 0, ""
        return 40, "Wrong username or password"

    def handle_req(self, body):
        u = urlparse(self.path)
        q = parse_qs(u.query)
        g = lambda k, d="": q.get(k, [d])[0]
        ep = u.path.rsplit("/", 1)[-1].replace(".view", "")
        if ep == "getOpenSubsonicExtensions":
            if PLAIN:
                return self.err(0, "unknown endpoint")
            return self.ok(openSubsonicExtensions=[{"name": n, "versions": [1]} for n in
                                                   ("apiKeyAuthentication", "transcoding", "transcodeOffset", "formPost")])
        code, msg = self.auth(q)
        if code:
            return self.err(code, msg)
        if ep == "ping":
            return self.ok()
        if ep == "tokenInfo":
            return self.ok(tokenInfo={"username": "musik"})
        if ep == "getAlbumList2":
            typ, off, size = g("type"), int(g("offset", "0")), int(g("size", "10"))
            al = list(L.ALBUMS)
            if typ == "newest":
                al.sort(key=lambda a: -a["created"])
            elif typ == "random":
                random.shuffle(al)
            elif typ == "alphabeticalByArtist":
                al.sort(key=lambda a: (a["artist"].lower(), a["name"].lower()))
            elif typ == "byYear":
                al.sort(key=lambda a: -a["year"])
            else:
                al.sort(key=lambda a: a["name"].lower())
            return self.ok(albumList2={"album": [album_json(a) for a in al[off:off + size]]})
        if ep == "getStarred2":
            return self.ok(starred2={"album": [album_json(a) for a in L.ALBUMS if a["starred"]], "song": [], "artist": []})
        if ep == "getPlaylists":
            return self.ok(playlists={"playlist": [dict(id=p["id"], name=p["name"], songCount=len(p["tracks"]), coverArt=p["id"])
                                                   for p in L.PLAYLISTS]})
        if ep == "getPlaylist":
            p = L.BY_ID.get(g("id"))
            if not p or not p["id"].startswith("pl"):
                return self.err(70, "not found")
            return self.ok(playlist=dict(id=p["id"], name=p["name"], songCount=len(p["tracks"]), coverArt=p["id"],
                                         entry=[song_json(t) for t in p["tracks"]]))
        if ep == "getArtists":
            idx = {}
            for a in L.ARTISTS:
                idx.setdefault(a["name"][0].upper(), []).append(dict(id=a["id"], name=a["name"], albumCount=len(a["albums"]), coverArt=a["id"]))
            return self.ok(artists={"ignoredArticles": "The", "index": [{"name": k, "artist": v} for k, v in sorted(idx.items())]})
        if ep == "getArtist":
            a = L.BY_ID.get(g("id"))
            if not a or not a["id"].startswith("ar"):
                return self.err(70, "not found")
            return self.ok(artist=dict(id=a["id"], name=a["name"], albumCount=len(a["albums"]), coverArt=a["id"],
                                       album=[album_json(x) for x in a["albums"]]))
        if ep == "getAlbum":
            a = L.BY_ID.get(g("id"))
            if not a or not a["id"].startswith("al"):
                return self.err(70, "not found")
            return self.ok(album=album_json(a, True))
        if ep == "getSong":
            t = L.BY_ID.get(g("id"))
            if not t or not t["id"].startswith("tr"):
                return self.err(70, "not found")
            return self.ok(song=song_json(t))
        if ep == "search3":
            s = g("query").lower().strip('"')
            return self.ok(searchResult3=dict(
                artist=[dict(id=a["id"], name=a["name"], albumCount=len(a["albums"])) for a in L.ARTISTS if s in a["name"].lower()][:int(g("artistCount", "20"))],
                album=[album_json(a) for a in L.ALBUMS if s in a["name"].lower()][:int(g("albumCount", "20"))],
                song=[song_json(t) for t in L.TRACKS if s in t["title"].lower()][:int(g("songCount", "20"))]))
        if ep == "getCoverArt":
            x = L.BY_ID.get(g("id"))
            if not x:
                return self.err(70, "not found")
            return self.send(200, L.cover_svg(x.get("name", "?"), x.get("pal", 3), "albums" in x), "image/svg+xml")
        if ep == "getTranscodeDecision":
            if PLAIN:
                return self.err(0, "unknown endpoint")
            if body is None:
                return self.send(405, "")
            t = L.BY_ID.get(g("mediaId"))
            if not t or "fmt" not in t:
                return self.err(70, "media file not found")
            ci = json.loads(body or b"{}")
            f = t["fmt"]
            src = dict(protocol="http", container=f["suffix"], codec=f["codec"], audioChannels=2, audioBitrate=f["kbps"] * 1000,
                       audioSamplerate=f["rate"], audioBitdepth=f["bits"])
            maxrate = 10**9
            for cp in ci.get("codecProfiles", []):
                if cp.get("name") == f["codec"]:
                    for l in cp.get("limitations", []):
                        if l["name"] == "audioSamplerate" and l["comparison"] == "LessThanEqual":
                            maxrate = int(l["values"][0])
            direct = any(f["suffix"] in p.get("containers", []) and f["codec"] in p.get("audioCodecs", [])
                         for p in ci.get("directPlayProfiles", [])) and f["rate"] <= maxrate
            dec = dict(canDirectPlay=direct, canTranscode=not direct, sourceStream=src, transcodeParams="jwt-" + t["id"])
            if not direct:
                target = ci.get("transcodingProfiles", [{}])[0]
                rate = f["rate"] if f["rate"] <= 192000 else (176400 if f["rate"] % 44100 == 0 else 192000)
                dec["transcodeReason"] = ["audio codec not supported" if f["codec"] not in ("flac",) else "audio samplerate not supported"]
                dec["transcodeStream"] = dict(protocol="http", container=target.get("container", "flac"), codec=target.get("audioCodec", "flac"),
                                              audioChannels=2, audioSamplerate=rate, audioBitdepth=24 if f["bits"] else 16)
            print("DECISION", t["title"], "direkt" if direct else "→ " + dec["transcodeStream"]["codec"], flush=True)
            return self.ok(transcodeDecision=dec)
        if ep in ("stream", "getTranscodeStream"):
            tid = g("id") or g("mediaId")
            t = L.BY_ID.get(tid)
            if not t:
                return self.send(404, "")
            print("STREAM", ep, t["title"], "format=" + g("format", "-"), "params=" + g("transcodeParams", "-"), flush=True)
            return self.send(200, b"\0" * 4096, t["fmt"]["mime"])
        return self.err(0, "unknown endpoint " + ep)


print("Subsonic-Simulator auf http://127.0.0.1:4533 ({})".format("klassisch" if PLAIN else "Navidrome 0.65, API-Schlüssel testapikey"), flush=True)
ThreadingHTTPServer(("127.0.0.1", 4533), H).serve_forever()
