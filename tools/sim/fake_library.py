"""Erfundene Musikbibliothek für die Simulatoren (Subsonic, DLNA). Gleiche Daten wie im Jellyfin-Simulator."""
import hashlib, re

FMT = {
    "flac96": dict(suffix="flac", mime="audio/flac", codec="flac", rate=96000, bits=24, kbps=2800),
    "flac192": dict(suffix="flac", mime="audio/flac", codec="flac", rate=192000, bits=24, kbps=5200),
    "flac352": dict(suffix="flac", mime="audio/flac", codec="flac", rate=352800, bits=24, kbps=9000),
    "flac44": dict(suffix="flac", mime="audio/flac", codec="flac", rate=44100, bits=16, kbps=900),
    "mp3": dict(suffix="mp3", mime="audio/mpeg", codec="mp3", rate=44100, bits=0, kbps=320),
    "ogg": dict(suffix="ogg", mime="audio/ogg", codec="vorbis", rate=44100, bits=0, kbps=256),
    "m4a": dict(suffix="m4a", mime="audio/mp4", codec="aac", rate=44100, bits=0, kbps=256),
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


def sid(*parts):
    return hashlib.md5("/".join(parts).encode()).hexdigest()[:16]


ARTISTS, ALBUMS, TRACKS = [], [], []
for ai, (artist, albums) in enumerate(LIB):
    a = dict(id="ar" + sid("artist", artist), name=artist, albums=[])
    ARTISTS.append(a)
    for bi, (title, year, fmt, tracks) in enumerate(albums):
        al = dict(id="al" + sid("album", artist, title), name=title, artist=artist, artistId=a["id"], year=year, fmt=FMT[fmt],
                  pal=(ai * 2 + bi) % len(PALETTE), created=(ai * 7 + bi * 13) % 40, starred=(ai + bi) % 3 == 0, tracks=[])
        a["albums"].append(al)
        ALBUMS.append(al)
        for n, t in enumerate(tracks, 1):
            dur = 25 + (n * 37 + ai * 11) % 30
            tr = dict(id="tr" + sid("track", artist, title, t), title=t, album=title, albumId=al["id"], artist=artist,
                      artistId=a["id"], track=n, disc=1, year=year, duration=dur, fmt=FMT[fmt])
            al["tracks"].append(tr)
            TRACKS.append(tr)

BY_ID = {x["id"]: x for x in ARTISTS + ALBUMS + TRACKS}


def tracks_by_name(*names):
    return [t for n in names for t in TRACKS if t["title"] == n]


PLAYLISTS = [dict(id="pl" + sid("pl", "Sonntag"), name="Sonntagmorgen", pal=5,
                  tracks=tracks_by_name("Morgen am Wasser", "Blue Hour", "Céu Aberto", "Nr. 1 Andante", "Coral", "Glow")),
             dict(id="pl" + sid("pl", "Hires"), name="Hi-Res Test", pal=1,
                  tracks=tracks_by_name("Kupfer", "Nr. 2 Allegretto", "Undertow", "Ember", "Small Rooms"))]
for p in PLAYLISTS:
    BY_ID[p["id"]] = p


def cover_svg(name, pal_index, person=False):
    pal = PALETTE[pal_index % len(PALETTE)]
    initials = "".join(w[0] for w in re.findall(r"\w+", name)[:2]).upper()
    if person:
        return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 300"><defs><radialGradient id="g" cx=".3" cy=".25" r="1">
<stop offset="0" stop-color="{pal[1]}"/><stop offset="1" stop-color="{pal[0]}"/></radialGradient></defs><rect width="300" height="300" fill="url(#g)"/>
<circle cx="150" cy="120" r="52" fill="rgba(0,0,0,.25)"/><path d="M50 300c10-70 55-105 100-105s90 35 100 105z" fill="rgba(0,0,0,.25)"/></svg>'''
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
<stop offset="0" stop-color="{pal[1]}"/><stop offset="1" stop-color="{pal[0]}"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/>
<circle cx="230" cy="70" r="120" fill="rgba(255,255,255,.08)"/><circle cx="60" cy="260" r="90" fill="rgba(0,0,0,.18)"/>
<text x="24" y="270" font-family="Georgia,serif" font-size="64" fill="rgba(255,255,255,.85)">{initials}</text></svg>'''
