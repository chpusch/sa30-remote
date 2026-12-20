"""Simulierter UPnP/DLNA-Medienserver (ähnlich MinimServer): SSDP auf 127.0.0.2:1900, HTTP 127.0.0.2:8200.

Start:  python3 tools/sim/fake_dlna.py
In der App: Einstellungen → Musikserver → UPnP/DLNA → Adresse 127.0.0.2 (oder http://127.0.0.2:8200/desc.xml).
Objekt-IDs enthalten absichtlich $ und = (wie bei MinimServer). Das 352,8-kHz-Album bietet zusätzlich eine
umgewandelte Ressource mit 176,4 kHz an (wie MinimServer-Transcoding), OGG nur das Original.
"""
import socket, threading, re, html
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import fake_library as L

HOST, PORT = "127.0.0.2", 8200
BASE = f"http://{HOST}:{PORT}"
CD = "urn:schemas-upnp-org:service:ContentDirectory:1"

DESC = f"""<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion>
<device><deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType><friendlyName>Musik-NAS</friendlyName>
<manufacturer>minimserver.com</manufacturer><modelName>MinimServer</modelName><modelNumber>2.2 (sim)</modelNumber>
<UDN>uuid:sim-minim</UDN><serviceList>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><controlURL>/cm</controlURL></service>
<service><serviceType>{CD}</serviceType><controlURL>/upnp/control/cd</controlURL><eventSubURL>/ev</eventSubURL><SCPDURL>/cd.xml</SCPDURL></service>
</serviceList></device></root>"""

# Baum: id -> (titel, klasse, kinder | None, extra)
TREE = {}


def add(id, parent, title, cls, extra=None):
    TREE[id] = dict(id=id, parent=parent, title=title, cls=cls, children=[], extra=extra or {})
    if parent in TREE:
        TREE[parent]["children"].append(id)


add("0", "-1", "root", "object.container")
add("0$=Album", "0", "Album", "object.container")
add("0$=Artist", "0", "Artist", "object.container")
add("0$=Genre", "0", "Genre", "object.container")
add("0$playlists", "0", "Playlists", "object.container")
add("0$folders", "0", "Folder", "object.container.storageFolder")



def album_nodes(prefix, al):
    aid = f"{prefix}${L.ALBUMS.index(al)}"
    add(aid, prefix, al["name"], "object.container.album.musicAlbum", dict(album=al))
    for k, t in enumerate(al["tracks"]):
        add(f"{aid}$*t{k}", aid, t["title"], "object.item.audioItem.musicTrack", dict(track=t, album=al))


for al in sorted(L.ALBUMS, key=lambda a: a["name"]):
    album_nodes("0$=Album", al)
for i, a in enumerate(L.ARTISTS):
    arid = f"0$=Artist${i}"
    add(arid, "0$=Artist", a["name"], "object.container.person.musicArtist")
    for al in a["albums"]:
        album_nodes(arid, al)
for j, p in enumerate(L.PLAYLISTS):
    pid = f"0$playlists${j}"
    add(pid, "0$playlists", p["name"], "object.container.playlistContainer")
    for k, t in enumerate(p["tracks"]):
        add(f"{pid}$*p{k}", pid, t["title"], "object.item.audioItem.musicTrack", dict(track=t, album=L.BY_ID[t["albumId"]]))
add("0$=Genre$0", "0$=Genre", "Jazz", "object.container.genre.musicGenre")
add("0$folders$img", "0$folders", "cover.jpg", "object.item.imageItem.photo")

esc = lambda s: html.escape(str(s), quote=True)


def hms(s):
    return f"{s // 3600}:{s // 60 % 60:02d}:{s % 60:02d}.000"


def didl_obj(n):
    e = n["extra"]
    if not n["cls"].startswith("object.item"):
        art = f'<upnp:albumArtURI>{BASE}/art/{e["album"]["id"]}.svg</upnp:albumArtURI>' if "album" in e else ""
        artist = f'<upnp:artist>{esc(e["album"]["artist"])}</upnp:artist><dc:date>{e["album"]["year"]}-01-01</dc:date>' if "album" in e else ""
        return (f'<container id="{esc(n["id"])}" parentID="{esc(n["parent"])}" childCount="{len(n["children"])}" restricted="1">'
                f'<dc:title>{esc(n["title"])}</dc:title><upnp:class>{n["cls"]}</upnp:class>{artist}{art}</container>')
    if "track" not in e:
        return (f'<item id="{esc(n["id"])}" parentID="{esc(n["parent"])}" restricted="1"><dc:title>{esc(n["title"])}</dc:title>'
                f'<upnp:class>{n["cls"]}</upnp:class><res protocolInfo="http-get:*:image/jpeg:*">{BASE}/img.jpg</res></item>')
    t, al, f = e["track"], e["album"], e["track"]["fmt"]
    attrs = f'duration="{hms(t["duration"])}" size="{t["duration"] * f["kbps"] * 125}" bitrate="{f["kbps"] * 125}" nrAudioChannels="2" sampleFrequency="{f["rate"]}"'
    if f["bits"]:
        attrs += f' bitsPerSample="{f["bits"]}"'
    mime = {"audio/flac": "audio/x-flac"}.get(f["mime"], f["mime"])
    res = f'<res protocolInfo="http-get:*:{mime}:DLNA.ORG_OP=01" {attrs}>{BASE}/media/{t["id"]}.{f["suffix"]}</res>'
    if f["rate"] > 192000:  # wie MinimServer mit Transcoding: zusätzlich eine 176,4-kHz-Variante
        res = res + (f'<res protocolInfo="http-get:*:audio/x-flac:*" duration="{hms(t["duration"])}" nrAudioChannels="2" sampleFrequency="176400" '
                     f'bitsPerSample="24">{BASE}/media/{t["id"]}.176k.flac</res>')
    return (f'<item id="{esc(n["id"])}" parentID="{esc(n["parent"])}" restricted="1"><dc:title>{esc(t["title"])}</dc:title>'
            f'<upnp:class>object.item.audioItem.musicTrack</upnp:class><dc:creator>{esc(t["artist"])}</dc:creator>'
            f'<upnp:artist>{esc(t["artist"])}</upnp:artist><upnp:album>{esc(al["name"])}</upnp:album>'
            f'<upnp:originalTrackNumber>{t["track"]}</upnp:originalTrackNumber><dc:date>{al["year"]}-01-01</dc:date>'
            f'<upnp:albumArtURI>{BASE}/art/{al["id"]}.svg</upnp:albumArtURI>{res}</item>')


def didl(nodes):
    return ('<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" '
            'xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">' + "".join(didl_obj(n) for n in nodes) + "</DIDL-Lite>")


class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def send(self, code, body, ct="text/xml; charset=utf-8"):
        b = body.encode() if isinstance(body, str) else body
        self.send_response(code); self.send_header("Content-Type", ct); self.send_header("Content-Length", str(len(b))); self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        p = self.path.split("?")[0]
        if p == "/desc.xml":
            return self.send(200, DESC)
        m = re.match(r"^/art/(\w+)\.svg$", p)
        if m and m.group(1) in L.BY_ID:
            al = L.BY_ID[m.group(1)]
            return self.send(200, L.cover_svg(al["name"], al.get("pal", 0)), "image/svg+xml")
        if p.startswith("/media/"):
            print("MEDIA", p, flush=True)
            return self.send(200, b"\0" * 4096, "audio/flac")
        self.send(404, "")

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        action = self.headers.get("SOAPACTION", "").split("#")[-1].strip('"')
        tag = lambda t: html.unescape((re.search(f"<{t}>(.*?)</{t}>", body, re.S) or [None, ""])[1])
        if action == "GetSearchCapabilities":
            return self.reply(action, "<SearchCaps>dc:title,upnp:class,upnp:artist,upnp:album</SearchCaps>")
        if action == "Browse":
            oid, flag = tag("ObjectID"), tag("BrowseFlag")
            start, count = int(tag("StartingIndex") or 0), int(tag("RequestedCount") or 0)
            n = TREE.get(oid)
            if not n:
                return self.fault(701)
            if flag == "BrowseMetadata":
                nodes, total = [n], 1
            else:
                kids = [TREE[c] for c in n["children"]]
                total = len(kids)
                nodes = kids[start:start + count] if count else kids[start:]
            return self.reply(action, f"<Result>{esc(didl(nodes))}</Result><NumberReturned>{len(nodes)}</NumberReturned>"
                                      f"<TotalMatches>{total}</TotalMatches><UpdateID>1</UpdateID>")
        if action == "Search":
            crit = tag("SearchCriteria")
            q = (re.search(r'dc:title contains "((?:[^"\\]|\\.)*)"', crit) or [None, ""])[1].replace('\\"', '"').lower()
            want_album = "musicAlbum" in crit
            nodes = [n for n in TREE.values() if q in n["title"].lower() and n["id"].startswith("0$=Album") and
                     (n["cls"].endswith("musicAlbum") if want_album else n["cls"].startswith("object.item.audioItem"))]
            count = int(tag("RequestedCount") or 50)
            nodes = nodes[:count]
            return self.reply(action, f"<Result>{esc(didl(nodes))}</Result><NumberReturned>{len(nodes)}</NumberReturned>"
                                      f"<TotalMatches>{len(nodes)}</TotalMatches><UpdateID>1</UpdateID>")
        self.fault(401)

    def reply(self, action, inner):
        self.send(200, f'<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>'
                       f'<u:{action}Response xmlns:u="{CD}">{inner}</u:{action}Response></s:Body></s:Envelope>')

    def fault(self, code):
        self.send(500, f'<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError>'
                       f'<errorCode>{code}</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>')


def ssdp():
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind((HOST, 1900))
    while True:
        d, a = s.recvfrom(4096)
        if b"M-SEARCH" in d and (b"MediaServer" in d or b"ContentDirectory" in d or b"ssdp:all" in d):
            s.sendto(f"HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:device:MediaServer:1\r\nLOCATION: {BASE}/desc.xml\r\n"
                     f"SERVER: Linux UPnP/1.0 MinimServer/2.2\r\n\r\n".encode(), a)


threading.Thread(target=ssdp, daemon=True).start()
print(f"DLNA-Simulator (MinimServer-ähnlich) auf {BASE}/desc.xml, SSDP {HOST}:1900", flush=True)
ThreadingHTTPServer((HOST, PORT), H).serve_forever()
