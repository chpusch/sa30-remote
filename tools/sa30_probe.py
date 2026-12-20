#!/usr/bin/env python3
"""
SA30-Erkundung: sammelt, wie der Streaming-Teil des Arcam SA30 im Netz ansprechbar ist
(UPnP-Dienste, Weboberfläche, API-Pfade), um die Radio-Favoriten auslesen zu können.

Aufruf:   python3 sa30_probe.py 192.168.1.50
Ergebnis: sa30_probe.txt im selben Ordner

Das Skript liest nur – es schaltet, speichert oder ändert nichts am Gerät.
Tipp: Starte vorher einen Favoriten-Sender am SA30 (Fernbedienung: NET → Favoriten),
dann sieht man auch, wie dessen Stream-Adresse aussieht.
"""
import html
import os
import re
import socket
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from xml.sax.saxutils import escape

HOST = sys.argv[1] if len(sys.argv) > 1 else input("IP-Adresse des SA30: ").strip()
OUT = []
CTX = ssl.create_default_context()
CTX.check_hostname = False
CTX.verify_mode = ssl.CERT_NONE


def log(*a):
    line = " ".join(str(x) for x in a)
    print(line)
    OUT.append(line)


def get(url, timeout=5, maxb=3_000_000, data=None, headers=None, method=None):
    req = urllib.request.Request(url, data=data, method=method,
                                 headers={"User-Agent": "SA30Probe/1.0", **(headers or {})})
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=CTX) as r:
            return r.status, dict(r.headers), r.read(maxb)
    except urllib.error.HTTPError as e:
        try:
            body = e.read(20000)
        except Exception:
            body = b""
        return e.code, dict(e.headers or {}), body
    except Exception as e:
        return None, {}, str(e).encode()


def short(b, n=700):
    t = b.decode("utf-8", "replace") if isinstance(b, bytes) else str(b)
    t = re.sub(r"\s+", " ", t)
    return t[:n] + (" …" if len(t) > n else "")


# ---------- 1. offene Ports ----------
log(f"=== SA30-Erkundung {HOST}  {time.strftime('%Y-%m-%d %H:%M:%S')} ===\n")
log("--- Offene Ports ---")
PORTS = [80, 443, 1400, 5000, 7000, 8000, 8008, 8009, 8060, 8080, 8443, 8888, 9000, 10000,
         49152, 49153, 49154, 49155, 49156, 49200, 50000, 50001, 55000, 59152]
open_ports = []
for p in PORTS:
    try:
        with socket.create_connection((HOST, p), timeout=0.6):
            open_ports.append(p)
    except OSError:
        pass
log("offen:", open_ports or "keine")

# ---------- 2. SSDP ----------
log("\n--- UPnP/SSDP-Antworten ---")
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_UDP)
s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 2)
s.settimeout(0.3)
msg = 'M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: "ssdp:discover"\r\nMX: 3\r\nST: ssdp:all\r\n\r\n'.encode()
for dest in ((HOST, 1900), ("239.255.255.250", 1900), ("239.255.255.250", 1900)):
    try:
        s.sendto(msg, dest)
    except OSError:
        pass
locations, seen, end = [], set(), time.time() + 4
while time.time() < end:
    try:
        data, addr = s.recvfrom(65535)
    except socket.timeout:
        continue
    except OSError:
        break
    if addr[0] != HOST:
        continue
    hdr = {}
    for line in data.decode("utf-8", "replace").split("\r\n")[1:]:
        if ":" in line:
            k, v = line.split(":", 1)
            hdr[k.strip().upper()] = v.strip()
    key = (hdr.get("LOCATION"), hdr.get("ST"))
    if key in seen:
        continue
    seen.add(key)
    log(f"ST={hdr.get('ST')}  LOCATION={hdr.get('LOCATION')}  SERVER={hdr.get('SERVER')}")
    if hdr.get("LOCATION") and hdr["LOCATION"] not in locations:
        locations.append(hdr["LOCATION"])
s.close()
if not seen:
    log("keine Antwort (Multicast evtl. blockiert)")

# ---------- 3. Gerätebeschreibungen + Dienste ----------
services = []  # (serviceType, controlURL)
for loc in locations:
    log(f"\n--- Beschreibung {loc} ---")
    code, hdr, body = get(loc)
    if code != 200:
        log("Fehler:", code, short(body, 200))
        continue
    try:
        root = ET.fromstring(body)
    except ET.ParseError as e:
        log("XML-Fehler:", e, short(body, 300))
        continue
    base = next((e.text.strip() for e in root.iter() if e.tag.endswith("URLBase") and e.text and e.text.strip()), loc)
    for dev in root.iter():
        if not dev.tag.endswith("}device"):
            continue
        f = {c.tag.split("}")[-1]: (c.text or "").strip() for c in dev}
        log(f"Gerät: {f.get('deviceType')} | {f.get('friendlyName')} | {f.get('manufacturer')} {f.get('modelName')} {f.get('modelNumber')}")
        for svc in dev.iter():
            if not svc.tag.endswith("}service"):
                continue
            sf = {c.tag.split("}")[-1]: (c.text or "").strip() for c in svc}
            ctrl = urllib.parse.urljoin(base, sf.get("controlURL", ""))
            scpd = urllib.parse.urljoin(base, sf.get("SCPDURL", ""))
            if (sf.get("serviceType"), ctrl) in [(a, b) for a, b in services]:
                continue
            services.append((sf.get("serviceType"), ctrl))
            c2, _, sb = get(scpd)
            actions = re.findall(rb"<action>\s*<name>([^<]+)</name>", sb) if c2 == 200 else []
            log(f"  Dienst: {sf.get('serviceType')}\n    control: {ctrl}\n    Aktionen: {', '.join(a.decode() for a in actions) or '?'}")


def soap(ctrl, st, action, args=""):
    body = ('<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" '
            's:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>'
            f'<u:{action} xmlns:u="{st}">{args}</u:{action}></s:Body></s:Envelope>')
    return get(ctrl, data=body.encode(), method="POST",
               headers={"Content-Type": 'text/xml; charset="utf-8"', "SOAPACTION": f'"{st}#{action}"'})


# ---------- 4. Was läuft gerade (zeigt das Format der Favoriten-Streams) ----------
for st, ctrl in services:
    if "AVTransport" in (st or ""):
        log("\n--- AVTransport: aktuelle Wiedergabe ---")
        for action in ("GetMediaInfo", "GetPositionInfo", "GetTransportInfo"):
            code, _, b = soap(ctrl, st, action, "<InstanceID>0</InstanceID>")
            log(f"{action} [{code}]: {short(html.unescape(b.decode('utf-8', 'replace')), 1500)}")

# ---------- 5. ContentDirectory durchsuchen (Favoriten könnten hier liegen) ----------
count = 0


def browse(ctrl, st, oid, depth):
    global count
    if count > 250 or depth > 3:
        return
    args = (f"<ObjectID>{escape(oid)}</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><Filter>*</Filter>"
            "<StartingIndex>0</StartingIndex><RequestedCount>60</RequestedCount><SortCriteria></SortCriteria>")
    code, _, b = soap(ctrl, st, "Browse", args)
    m = re.search(rb"<Result>(.*?)</Result>", b, re.S)
    if not m:
        log("  " * depth + f"[{oid}] Fehler {code}: {short(b, 200)}")
        return
    didl = html.unescape(m.group(1).decode("utf-8", "replace"))
    try:
        root = ET.fromstring(didl)
    except ET.ParseError:
        log("  " * depth + "DIDL: " + short(didl, 500))
        return
    for el in root:
        count += 1
        kind = el.tag.split("}")[-1]
        f = {}
        for c in el:
            f.setdefault(c.tag.split("}")[-1], (c.text or "").strip())
        log("  " * depth + f"{'📁' if kind == 'container' else '♪'} id={el.get('id')} | {f.get('title')} | {f.get('class')} | {f.get('res', '')[:150]}")
        if kind == "container":
            browse(ctrl, st, el.get("id"), depth + 1)


for st, ctrl in services:
    if "ContentDirectory" in (st or ""):
        log(f"\n--- ContentDirectory {ctrl} ---")
        browse(ctrl, st, "0", 0)

# ---------- 6. Weboberfläche + JavaScript nach API-Pfaden durchsuchen ----------
PAT = re.compile(rb"""["'`]([^"'`\s<>]{0,90}(?:api|favo|preset|airable|getRows|getData|setData|radio|station|tunein|vtuner|websocket|ws:)[^"'`\s<>]{0,90})["'`]""", re.I)
for p in open_ports:
    if p in (50000, 8009, 7000, 1400) or 49152 <= p <= 49200:
        continue
    scheme = "https" if p in (443, 8443) else "http"
    root_url = f"{scheme}://{HOST}:{p}/"
    code, hdr, body = get(root_url, maxb=500000)
    log(f"\n--- Web {root_url} [{code}] Server={hdr.get('Server')} Typ={hdr.get('Content-Type')} ---")
    if not code:
        log(short(body, 200))
        continue
    title = re.search(rb"<title>(.*?)</title>", body, re.S | re.I)
    log("Titel:", title.group(1).decode("utf-8", "replace").strip() if title else "–")
    log("Anfang:", short(body, 600))
    refs = sorted(set(re.findall(rb"""(?:src|href)=["']([^"']+)["']""", body)))
    log("Verweise:", ", ".join(r.decode("utf-8", "replace") for r in refs[:60]))
    found = set(m.group(1) for m in PAT.finditer(body))
    for r in refs:
        u = urllib.parse.urljoin(root_url, r.decode("utf-8", "replace"))
        if urllib.parse.urlparse(u).hostname != HOST or not re.search(r"\.(js|json|html?)(\?|$)", u):
            continue
        c, _, jb = get(u)
        log(f"  geladen {u} [{c}] {len(jb)} Bytes")
        found |= set(m.group(1) for m in PAT.finditer(jb))
        # Unterseiten-Skripte (z. B. Chunks) eine Ebene tiefer
        for sub in set(re.findall(rb"""["']([\w./-]+\.js)["']""", jb))[:40]:
            u2 = urllib.parse.urljoin(u, sub.decode())
            if urllib.parse.urlparse(u2).hostname == HOST:
                c2, _, jb2 = get(u2)
                if c2 == 200:
                    found |= set(m.group(1) for m in PAT.finditer(jb2))
    log(f"Gefundene Pfade/Begriffe ({len(found)}):")
    for f in sorted(found)[:400]:
        log("   ", f.decode("utf-8", "replace"))

# ---------- 7. bekannte Lese-Endpunkte typischer Streaming-Module (nur GET) ----------
TRIES = [
    "/api/getData?path=settings:/system/productName&roles=value",
    "/api/getData?path=player:player/data&roles=@all",
    "/api/getRows?path=ui:&roles=@all&from=0&to=40",
    "/api/getRows?path=airable:&roles=@all&from=0&to=40",
    "/api/getRows?path=airable:favorites&roles=@all&from=0&to=40",
    "/api/getRows?path=ui:/favorites&roles=@all&from=0&to=40",
    "/api/getRows?path=presets:&roles=@all&from=0&to=40",
    "/api", "/api/", "/description.xml", "/index.json", "/favorites", "/presets",
]
log("\n--- Bekannte Lese-Endpunkte ---")
for p in [x for x in open_ports if x in (80, 443, 8080, 8443, 8000, 8888)]:
    scheme = "https" if p in (443, 8443) else "http"
    for path in TRIES:
        code, hdr, b = get(f"{scheme}://{HOST}:{p}{path}", timeout=4, maxb=20000)
        if code and code != 404:
            log(f"{scheme}:{p}{path} [{code}] {short(b, 500)}")
        else:
            log(f"{scheme}:{p}{path} [{code}]")

out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "sa30_probe.txt")
with open(out, "w", encoding="utf-8") as f:
    f.write("\n".join(OUT))
print(f"\nFertig. Bitte diese Datei schicken: {out}")
