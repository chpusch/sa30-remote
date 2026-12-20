#!/usr/bin/env python3
"""Prüft die Regeln 1 und 2 aus docs/adr/0003-plattformen-gleich-halten.md (Workflow „Test“ von Hand, sonst lokal vor dem Push).

Regel 1: Kein Geräte- oder Netzwerkcode in Swift. Mit dem SA30, dem Webradio und den Musikservern spricht nur der
         Go-Kern; die App redet nur über HTTP auf 127.0.0.1 mit ihm (ios/SA30Remote/Network/Core.swift).
Regel 2: App und Kern tragen dieselbe Version (seit 2.17.0 zeigt die App die Weboberfläche des Kerns,
         Zustandsschlüssel verarbeitet nur noch core/web/index.html).

Aufruf aus dem Repository: python3 tools/check-platforms.py
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
SWIFT = sorted((ROOT / "ios").rglob("*.swift"))
CORE_SWIFT = ROOT / "ios/SA30Remote/Network/Core.swift"

errors = []


def strip(src):
    """Kommentare und Zeichenketten entfernen; Zeichenketten getrennt zurückgeben (Zeilennummern bleiben)."""
    strings = []

    def keep_lines(m, collect=True):
        if collect:
            strings.append((src.count("\n", 0, m.start()) + 1, m.group(0)))
        return "\n" * m.group(0).count("\n")

    src2 = re.sub(r'"""[\s\S]*?"""', keep_lines, src)
    src2 = re.sub(r'"(?:\\.|[^"\\\n])*"', keep_lines, src2)
    src2 = re.sub(r"/\*[\s\S]*?\*/", lambda m: keep_lines(m, False), src2)
    src2 = re.sub(r"//[^\n]*", "", src2)
    return src2, strings


# Regel 1 -----------------------------------------------------------------------------------------------
CODE_FORBIDDEN = [
    (r"\bimport\s+Network\b", "Network-Framework (Verbindungen macht nur der Go-Kern)"),
    (r"\bNW[A-Z]\w*", "Network-Framework (NWConnection, NWBrowser, …)"),
    (r"(?<![.\w])(?<!func )(socket|sendto|recvfrom|getaddrinfo)\s*\(", "Socket-Aufruf (BSD-Sockets)"),
    (r"\b(CFStream|CFSocket|InputStream|OutputStream)\b", "eigene Streams/Sockets"),
    (r"\b50000\b", "Steuerport des SA30"),
    (r"\b1900\b", "SSDP-Port"),
]
ONLY_IN_CORE_SWIFT = [
    (r"\bURLSession\b", "HTTP-Anfragen nur in Network/Core.swift (an den Kern auf 127.0.0.1)"),
    (r"\bURLRequest\b", "HTTP-Anfragen nur in Network/Core.swift (an den Kern auf 127.0.0.1)"),
]
STRING_FORBIDDEN = [
    (r"urn:schemas-upnp-org", "UPnP-Aufruf"),
    (r"(?i)soapaction", "UPnP/SOAP-Aufruf"),
    (r"(?i)M-SEARCH|ssdp:discover", "SSDP-Suche"),
    (r"api\.radio-browser|/json/stations", "Webradio-Verzeichnis direkt abgefragt"),
    (r"/Items\?|/rest/|AuthenticateByName", "Musikserver direkt abgefragt"),
]

for f in SWIFT:
    rel = f.relative_to(ROOT)
    code, strings = strip(f.read_text(encoding="utf-8"))
    for n, line in enumerate(code.split("\n"), 1):
        for pat, why in CODE_FORBIDDEN:
            if re.search(pat, line):
                errors.append(f"{rel}:{n}: {why}: {line.strip()}")
        if f != CORE_SWIFT:
            for pat, why in ONLY_IN_CORE_SWIFT:
                if re.search(pat, line):
                    errors.append(f"{rel}:{n}: {why}: {line.strip()}")
    for n, s in strings:
        for pat, why in STRING_FORBIDDEN:
            if re.search(pat, s):
                errors.append(f"{rel}:{n}: {why}: {s.strip()[:80]}")

# Regel 2 -----------------------------------------------------------------------------------------------
# Seit 2.17.0 zeigt die App die Weboberfläche des Kerns: Zustandsschlüssel verarbeitet nur noch web/index.html.
# Stattdessen: App und Kern tragen dieselbe Versionsnummer (eine Oberfläche, eine Version).
ver = re.search(r'const Version = "([^"]+)"', (ROOT / "core/version.go").read_text(encoding="utf-8")).group(1)
pbx = (ROOT / "ios/SA30Remote.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
for mv in sorted(set(re.findall(r"MARKETING_VERSION = ([^;]+);", pbx))):
    if mv != ver:
        errors.append(f"MARKETING_VERSION {mv} der App ≠ core.Version {ver} (beide gleich halten)")
if re.search(r"func apply\(", CORE_SWIFT.read_text(encoding="utf-8")):
    errors.append("Network/Core.swift verarbeitet wieder Zustand (apply): die Oberfläche der App ist die Weboberfläche")

if errors:
    print("ADR 0003 verletzt:\n" + "\n".join("  " + e for e in errors))
    sys.exit(1)
print(f"ADR 0003: {len(SWIFT)} Swift-Dateien ohne eigenen Netzwerkcode, App und Kern in Version {ver}.")
