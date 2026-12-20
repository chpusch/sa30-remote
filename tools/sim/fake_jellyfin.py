"""Simulierter Jellyfin-Server (nur die Teile der REST-API, die SA30 Remote nutzt), HTTP 127.0.0.1:8096.

Start:  python3 tools/sim/fake_jellyfin.py
Dann:   SA30_JELLYFIN_URL=http://127.0.0.1:8096 SA30_JELLYFIN_KEY=testkey go run . --host 127.0.0.1
Erfundene Bibliothek mit verschiedenen Formaten (FLAC 24/96 und 24/192, FLAC 24/352.8, MP3, OGG, M4A/AAC),
Cover als SVG. FAKE_JF_SLOW=1 verzögert jede Antwort um 0,8 s.
Anmeldung in der App: Benutzer "musik", Passwort "test" (normaler Benutzer) oder "admin"/"admin". Benutzer-Tokens
dürfen /Users nicht lesen (wie bei Jellyfin ohne Admin-Rechte).
"""
import json, os, re, time, hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

KEY = os.environ.get("FAKE_JF_KEY", "testkey")
LOGINS = {"musik": ("test", "u1"), "admin": ("admin", "u0")}
TOKENS = {}  # Benutzer-Token -> Benutzer-ID
SLOW = os.environ.get("FAKE_JF_SLOW") == "1"
# FAKE_JF_PARENT=direct: ParentId liefert nur ohne Recursive etwas (wie beim Nutzer beobachtet),
# FAKE_JF_PARENT=none: ParentId liefert nie etwas, nur AlbumIds
PARENT = os.environ.get("FAKE_JF_PARENT", "")

def iid(*parts):
    return hashlib.md5("/".join(parts).encode()).hexdigest()

ARTISTS = {}
ALBUMS = []
TRACKS = []
PLAYLISTS = []

FMT = {
    "flac96": dict(Container="flac", Codec="flac", SampleRate=96000, BitDepth=24, BitRate=2800000),
    "flac192": dict(Container="flac", Codec="flac", SampleRate=192000, BitDepth=24, BitRate=5200000),
    "flac352": dict(Container="flac", Codec="flac", SampleRate=352800, BitDepth=24, BitRate=9000000),
    "flac44": dict(Container="flac", Codec="flac", SampleRate=44100, BitDepth=16, BitRate=900000),
    "mp3": dict(Container="mp3", Codec="mp3", SampleRate=44100, BitDepth=0, BitRate=320000),
    "ogg": dict(Container="ogg", Codec="vorbis", SampleRate=44100, BitDepth=0, BitRate=256000),
    "m4a": dict(Container="m4a", Codec="aac", SampleRate=44100, BitDepth=0, BitRate=256000),
}

LIB = [
    ("Nordlicht Quartett", [("Fjordlinien", 2021, "flac96", ["Morgen am Wasser", "Fjordlinien", "Kaltes Glas", "Leuchtfeuer", "Heimweg"]),
                            ("Winterbilder", 2018, "flac44", ["Erster Schnee", "Stille Straßen", "Eisblumen", "Tauwetter"])]),
    ("Mara Velden", [("Salz & Kupfer", 2023, "flac192", ["Kupfer", "Salz", "Gezeiten", "Treibholz", "Leuchtturm", "Ebbe"]),
                     ("Late Night Sessions", 2020, "m4a", ["Blue Hour", "Small Rooms", "Midnight Tram"])]),
    ("The Paper Lanterns", [("Paper Skies", 2016, "mp3", ["Paper Skies", "Glow", "Hometown Static", "Runaway Kite", "Last Train"]),
                            ("Live at the Old Mill", 2019, "ogg", ["Intro", "Glow (Live)", "Ember", "Hometown Static (Live)"])]),
    ("Elias Brandt", [("Klavierstücke", 2022, "flac352", ["Nr. 1 Andante", "Nr. 2 Allegretto", "Nr. 3 Lento"])]),
    ("Sonar Garden", [("Tidal", 2024, "flac96", ["Undertow", "Coral", "Deep Blue", "Surface"]),
                      ("Seedlings EP", 2015, "mp3", ["Sprout", "Moss", "Fern"])]),
    ("Ana Lima", [("Céu Aberto", 2017, "flac44", ["Céu Aberto", "Maré", "Saudade Leve", "Vento Sul", "Areia"])]),
]

PALETTE = [("#2b2621", "#c7944f"), ("#14202b", "#5aa0c8"), ("#2a1620", "#d0688a"), ("#18241a", "#7bc47f"),
           ("#221a2e", "#a58ae0"), ("#2b2414", "#e2bc78"), ("#102428", "#4fc7c0"), ("#2b1a14", "#e08a5a")]

for ai, (artist, albums) in enumerate(LIB):
    aid = iid("artist", artist)
    ARTISTS[aid] = dict(Id=aid, Name=artist, Type="MusicArtist", ImageTags={"Primary": "x"} if ai % 3 != 2 else {}, AlbumCount=len(albums))
    for bi, (title, year, fmt, tracks) in enumerate(albums):
        bid = iid("album", artist, title)
        created = 1700000000 + (ai * 7 + bi * 13) % 40 * 86400
        ALBUMS.append(dict(Id=bid, Name=title, Type="MusicAlbum", ProductionYear=year, AlbumArtist=artist,
                           AlbumArtists=[{"Id": aid, "Name": artist}], ArtistItems=[{"Id": aid, "Name": artist}],
                           ChildCount=len(tracks), ImageTags={"Primary": "x"}, _created=created, _pal=(ai * 2 + bi) % len(PALETTE),
                           UserData={"IsFavorite": (ai + bi) % 3 == 0}))
        f = FMT[fmt]
        for n, t in enumerate(tracks, 1):
            tid = iid("track", artist, title, t)
            dur = 25 + (n * 37 + ai * 11) % 30  # kurz, damit Titelwechsel schnell testbar sind
            TRACKS.append(dict(Id=tid, Name=t, Type="Audio", Album=title, AlbumId=bid, AlbumArtist=artist,
                               AlbumArtists=[{"Id": aid, "Name": artist}], ArtistItems=[{"Id": aid, "Name": artist}],
                               IndexNumber=n, ParentIndexNumber=1, ProductionYear=year, RunTimeTicks=dur * 10_000_000,
                               AlbumPrimaryImageTag="x", ImageTags={}, Container=f["Container"], _parent=bid,
                               UserData={"IsFavorite": False},
                               MediaSources=[{"Container": f["Container"], "Size": dur * f["BitRate"] // 8, "Bitrate": f["BitRate"],
                                              "MediaStreams": [{"Type": "Audio", "Codec": f["Codec"], "SampleRate": f["SampleRate"],
                                                                "BitDepth": f["BitDepth"], "Channels": 2, "BitRate": f["BitRate"]}]}]))

# Gastauftritt: ein Titel von Mara Velden auf dem Album von Sonar Garden
for t in TRACKS:
    if t["Name"] == "Coral":
        mv = iid("artist", "Mara Velden")
        t["ArtistItems"] = [t["ArtistItems"][0], {"Id": mv, "Name": "Mara Velden"}]
        for a in ALBUMS:
            if a["Id"] == t["AlbumId"]:
                a["ArtistItems"] = a["ArtistItems"] + [{"Id": mv, "Name": "Mara Velden"}]

def tracks_by_name(*names):
    return [t["Id"] for n in names for t in TRACKS if t["Name"] == n]

PLAYLISTS.append(dict(Id=iid("pl", "Sonntag"), Name="Sonntagmorgen", Type="Playlist", ImageTags={"Primary": "x"}, _pal=5,
                      _items=tracks_by_name("Morgen am Wasser", "Blue Hour", "Céu Aberto", "Nr. 1 Andante", "Coral", "Glow")))
PLAYLISTS.append(dict(Id=iid("pl", "Hires"), Name="Hi-Res Test", Type="Playlist", ImageTags={"Primary": "x"}, _pal=1,
                      _items=tracks_by_name("Kupfer", "Nr. 2 Allegretto", "Undertow", "Ember", "Small Rooms")))
for p in PLAYLISTS:
    p["ChildCount"] = len(p["_items"])

ALL = {x["Id"]: x for x in list(ARTISTS.values()) + ALBUMS + TRACKS + PLAYLISTS}

def public(x):
    return {k: v for k, v in x.items() if not k.startswith("_")}

def page(items, q):
    start = int(q.get("StartIndex", ["0"])[0] or 0)
    limit = int(q.get("Limit", ["1000"])[0] or 1000)
    return {"Items": [public(x) for x in items[start:start + limit]], "TotalRecordCount": len(items), "StartIndex": start}

def sort(items, q):
    keys = (q.get("SortBy", ["SortName"])[0]).split(",")
    k = keys[0]
    desc = q.get("SortOrder", ["Ascending"])[0] == "Descending"
    if k == "Random":
        import random
        items = items[:]; random.shuffle(items); return items
    f = {"SortName": lambda x: x["Name"].lower(), "DateCreated": lambda x: x.get("_created", 0),
         "ProductionYear": lambda x: x.get("ProductionYear", 0), "AlbumArtist": lambda x: x.get("AlbumArtist", "").lower(),
         "ParentIndexNumber": lambda x: (x.get("ParentIndexNumber", 0), x.get("IndexNumber", 0)),
         "Album": lambda x: x.get("Album", "")}.get(k, lambda x: x["Name"].lower())
    return sorted(items, key=f, reverse=desc)

def cover_svg(x):
    pal = PALETTE[x.get("_pal", hash(x["Id"]) % len(PALETTE))]
    name = x["Name"]
    initials = "".join(w[0] for w in re.findall(r"\w+", name)[:2]).upper()
    if x["Type"] == "MusicArtist":
        return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 300"><defs><radialGradient id="g" cx=".3" cy=".25" r="1">
<stop offset="0" stop-color="{pal[1]}"/><stop offset="1" stop-color="{pal[0]}"/></radialGradient></defs><rect width="300" height="300" fill="url(#g)"/>
<circle cx="150" cy="120" r="52" fill="rgba(0,0,0,.25)"/><path d="M50 300c10-70 55-105 100-105s90 35 100 105z" fill="rgba(0,0,0,.25)"/></svg>'''
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
<stop offset="0" stop-color="{pal[1]}"/><stop offset="1" stop-color="{pal[0]}"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/>
<circle cx="230" cy="70" r="120" fill="rgba(255,255,255,.08)"/><circle cx="60" cy="260" r="90" fill="rgba(0,0,0,.18)"/>
<text x="24" y="270" font-family="Georgia,serif" font-size="64" fill="rgba(255,255,255,.85)">{initials}</text></svg>'''


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass

    def send(self, code, body, ct="application/json"):
        if isinstance(body, (dict, list)):
            body = json.dumps(body).encode()
        elif isinstance(body, str):
            body = body.encode()
        self.send_response(code); self.send_header("Content-Type", ct); self.send_header("Content-Length", str(len(body))); self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def token(self, q):
        m = re.search(r'Token="([^"]*)"', self.headers.get("Authorization", ""))
        return (m and m.group(1)) or self.headers.get("X-Emby-Token") or q.get("ApiKey", [""])[0] or q.get("api_key", [""])[0]

    def authed(self, q):
        tok = self.token(q)
        return tok == KEY or tok in TOKENS

    def do_POST(self):
        u = urlparse(self.path)
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if u.path == "/Users/AuthenticateByName":
            if 'DeviceId="' not in self.headers.get("Authorization", ""):
                return self.send(400, {"error": "DeviceId fehlt"})
            d = json.loads(body or b"{}")
            pw, uid = LOGINS.get(d.get("Username", "").lower(), (None, None))
            if pw is None or d.get("Pw") != pw:
                return self.send(401, "")
            tok = "usertoken-" + hashlib.md5(os.urandom(8)).hexdigest()[:12]
            TOKENS[tok] = uid
            print("LOGIN", d.get("Username"), flush=True)
            return self.send(200, {"AccessToken": tok, "User": {"Id": uid, "Name": d.get("Username")}, "ServerId": "sim"})
        if u.path == "/Sessions/Logout":
            tok = self.token({})
            print("LOGOUT", "ok" if TOKENS.pop(tok, None) else "unbekannt", flush=True)
            return self.send(204, "")
        self.send(404, "")

    def do_HEAD(self): self.do_GET()

    def do_GET(self):
        if SLOW: time.sleep(0.8)
        u = urlparse(self.path); q = parse_qs(u.query); path = u.path
        if path == "/System/Info/Public":
            return self.send(200, {"ServerName": "Jellyfin-Simulator", "Version": "10.10.7", "Id": "sim",
                                   "ProductName": "Jellyfin Server", "LocalAddress": "http://127.0.0.1:8096"})
        if not self.authed(q):
            return self.send(401, {"error": "unauthorized"})
        m = re.match(r"^/Audio/([0-9a-f]+)/stream(\.\w+)?$", path)
        if m:
            t = ALL.get(m.group(1))
            if not t: return self.send(404, "")
            print("STREAM", t["Name"], path, "static=" + q.get("static", ["?"])[0], "codec=" + q.get("audioCodec", ["-"])[0],
                  "rate=" + q.get("audioSampleRate", ["-"])[0], flush=True)
            ext = (m.group(2) or ".flac")[1:]
            ct = {"flac": "audio/flac", "mp3": "audio/mpeg", "m4a": "audio/mp4", "ogg": "audio/ogg"}.get(ext, "audio/flac")
            return self.send(200, b"\0" * 4096, ct)
        m = re.match(r"^/Items/([0-9a-f]+)/Images/Primary$", path)
        if m:
            x = ALL.get(m.group(1))
            if not x or not x.get("ImageTags", {}).get("Primary"): return self.send(404, "")
            return self.send(200, cover_svg(x), "image/svg+xml")
        if path == "/Users":
            if self.token(q) != KEY:
                return self.send(403, "")
            return self.send(200, [{"Id": "u1", "Name": "musik", "Policy": {"IsAdministrator": False, "IsDisabled": False}},
                                   {"Id": "u0", "Name": "admin", "Policy": {"IsAdministrator": True, "IsDisabled": False}}])
        if path in ("/Artists/AlbumArtists", "/Artists"):
            items = list(ARTISTS.values())
            st = q.get("searchTerm", [""])[0].lower()
            if st: items = [a for a in items if st in a["Name"].lower()]
            return self.send(200, page(sort(items, q), q))
        m = re.match(r"^/Playlists/([0-9a-f]+)/Items$", path)
        if m:
            p = ALL.get(m.group(1))
            if not p: return self.send(404, "")
            return self.send(200, page([ALL[i] for i in p["_items"]], q))
        if path == "/Items":
            return self.send(200, page(sort(self.filter(q), q), q))
        self.send(404, {"error": "not found " + path})

    def filter(self, q):
        if "Ids" in q:
            return [ALL[i] for i in q["Ids"][0].split(",") if i in ALL]
        types = q.get("IncludeItemTypes", [""])[0].split(",")
        items = []
        for t in types:
            items += {"MusicAlbum": ALBUMS, "Audio": TRACKS, "Playlist": PLAYLISTS, "MusicArtist": list(ARTISTS.values())}.get(t, [])
        if "ParentId" in q:
            rec = q.get("Recursive", ["false"])[0] == "true"
            if PARENT == "none" or (PARENT == "direct" and rec):
                return []
            if not types[0]:  # ohne IncludeItemTypes: direkte Kinder
                items = TRACKS
            items = [x for x in items if x.get("_parent") == q["ParentId"][0]]
        if "AlbumIds" in q:
            items = [x for x in items if x.get("AlbumId") == q["AlbumIds"][0]]
        if "AlbumArtistIds" in q:
            items = [x for x in items if any(a["Id"] == q["AlbumArtistIds"][0] for a in x.get("AlbumArtists", []))]
        if "ArtistIds" in q:
            items = [x for x in items if any(a["Id"] == q["ArtistIds"][0] for a in x.get("ArtistItems", []))]
        if q.get("Filters", [""])[0] == "IsFavorite":
            items = [x for x in items if x.get("UserData", {}).get("IsFavorite")]
        st = q.get("searchTerm", [""])[0].lower()
        if st:
            items = [x for x in items if st in x["Name"].lower()]
        return items


print("Jellyfin-Simulator auf http://127.0.0.1:8096, API-Schlüssel:", KEY, flush=True)
ThreadingHTTPServer(("127.0.0.1", 8096), H).serve_forever()
