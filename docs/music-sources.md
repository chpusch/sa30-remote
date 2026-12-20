# Adding a music source

SA30 Remote can play a music library from a server on your home network. Implemented sources:

| Kind | File | Servers |
|---|---|---|
| `jellyfin` | `music_jellyfin.go` | Jellyfin 10.9+ |
| `subsonic` | `music_subsonic.go` | Navidrome, gonic, Airsonic(-Advanced), Ampache, LMS, Funkwhale … (Subsonic/OpenSubsonic API) |
| `dlna` | `music_dlna.go` | UPnP/DLNA media servers: MinimServer, Asset UPnP, Synology/QNAP, Twonky, Serviio … |

Other servers can be added without touching the player or the web interface.

## How it fits together

```
Browser ──/api/music/browse──► Server ──MusicSource.Browse──► music server (REST API)
Browser ──/api/music/play────► Player ──MusicSource.Tracks/Stream──► stream URL
                                  │
                                  └── UPnP (SetAVTransportURI, Play, GetPositionInfo …) ──► SA30
SA30 ──HTTP GET stream URL──► music server
```

- `music.go`: the `MusicSource` interface and the shared types (`MusicItem`, `MusicPage`, `Stream`), format rules (`SA30_MUSIC_DIRECT`, `SA30_MUSIC_MAX_RATE`), the registry `musicKinds` and `envMusicConfig()` (environment variables).
- `music_setup.go`: setup in the app (check address, sign in, save, disconnect). Generic, it only calls the functions of a `musicKind`.
- `music_jellyfin.go`, `music_subsonic.go`, `music_dlna.go`: the implementations. Jellyfin or Subsonic are good templates for servers with a REST API.
- `player.go`: queue, UPnP control, track changes, gapless hand-over. Independent of the source.
- `core/web/index.html`: the library UI. It only knows the generic JSON, never a specific server.

## The interface

```go
type MusicSource interface {
	Kind() string // "jellyfin", "subsonic", "dlna", ...
	Name() string // shown in the UI, e.g. "Navidrome"
	Features() MusicFeatures // tabs (home, albums, artists, playlists) and whether search works
	Browse(ctx context.Context, req BrowseReq) (*MusicPage, error)
	Tracks(ctx context.Context, kind, id string) ([]MusicItem, error)
	Stream(t MusicItem) Stream
	Cover(ctx context.Context, id string, size int) (*http.Response, error)
	Diag(ctx context.Context) string
	Redact(s string) string
}
```

**Browse** gets one of these views (`req.View`):

| View | Returns |
|---|---|
| `home` | `Sections` with keys `latest`, `favorites`, `random`, `playlists` (leave out what the server cannot do). `More` may point to `albums:added` or `playlists`. |
| `albums` | `Items` (albums) and `Total`, paged by `Start`/`Limit`, sorted by `Sort`: `name`, `added`, `artist`, `year`. |
| `artists`, `playlists` | `Items` and `Total`, paged. |
| `search` | `Sections` with keys `artists`, `albums`, `tracks` for `req.Q`. |
| `album`, `playlist` | `Head` (the album/playlist) and `Items` (its tracks, in order). |
| `artist` | `Head` and `Sections` `albums` (own albums) and optionally `appears`. |
| `folder` | `Items` (sub-folders as `folder`/`album`/`playlist`, and tracks), paged. Used by UPnP/DLNA; the UI shows "Play all" for it, which calls `Tracks("folder", id)`. |

`Total` may be `-1` when the server does not tell the total (Subsonic album lists); the UI then keeps loading pages until one is shorter than the limit. For UPnP, `home` returns the top-level folders as `Items` and the current `Features` (the tabs depend on which folders exist).

**Tracks** returns the playable tracks for `kind` = `album`, `playlist`, `artist` (all tracks), `folder` (UPnP) or `track` (`id` is a comma-separated list, keep the order).

**MusicItem**: set `Type` (`artist`, `album`, `track`, `playlist`), `ID`, `Title`, and what you have of `Artist`/`ArtistID`, `Album`/`AlbumID`, `Year`, `No`, `Disc`, `Duration` (seconds), `Count`. `Cover` is the ID passed back to `Cover()`; leave it empty when there is no image. For tracks, fill `Media` (codec, container, sample rate, bit depth, size) and `Format` (`formatName(media)`).

**Stream** builds the URL the **SA30** fetches. The SA30 cannot send headers, so authentication has to be in the URL (token, API key, Subsonic `t`/`s` salt). Use `caps.needsTranscode(t.Media)` to decide between the original file and a FLAC conversion by the server, and set `Transcoded` (no seeking) and `Note` accordingly. Keep the address reachable from the SA30 (offer a separate stream base URL like `SA30_JELLYFIN_STREAM_URL`).

**Cover** returns the image response of the server; SA30 Remote passes it through to the browser, so the browser never needs credentials for the music server.

**Diag** and **Redact**: the diagnostics are copied into bug reports, so never include secrets. `Redact` removes them from any URL or error.

IDs must match `^[A-Za-z0-9_-]{1,600}$` (`validMusicID`); they end up in URL paths. Encode anything else with `b64id`/`unb64id` (UPnP object IDs) or `encID`/`decID` (Subsonic).

**Stream** is called outside the player's lock and may ask the server (Navidrome's `getTranscodeDecision`), but keep it short (a few seconds at most).

## Registering the source

Add an entry to `musicKinds` in `music.go` (and to `urlKinds` if the setup should recognise the server automatically from an address):

```go
"subsonic": {Name: "Navidrome / Subsonic", Probe: subsonicProbe, Login: subsonicLogin, Logout: nil, Build: ...},
```

- **Probe(ctx, url)** checks without credentials that the address is such a server and returns `Kind`, `KindName`, name, version, the possible sign-ins in `Auth` (`user`, `apikey`, `none`; the first is preselected) and, if the server reports one, its local address (offered as "Address for the SA30"). Return an `ampError` with a code starting with `music_not_` when it is simply another kind of server, so the automatic detection tries the next kind. Use `normalizeServerURL` for the input and `classifyNetErr` for network errors (DNS with the `SA30_DNS` hint, certificate, timeout).
- **Login(ctx, url, input, deviceID)** turns user name/password (or an API key) into a `MusicConfig` with a **token**. Never return or store the password. Return `ampError{Code: "music_login"}` for wrong credentials.
- **Logout(ctx, config, deviceID)** revokes the token when the user disconnects or signs in again (optional).
- **Build(config, caps, deviceID)** creates the `MusicSource`.
- **Discover(ctx, hints)** (optional) finds servers on the home network; `hints` are IP addresses (amplifier, browser) whose /24 may be asked directly.

The setup dialog in `core/web/index.html` has two modes: "Server address" (automatic detection over `urlKinds`) and "UPnP/DLNA" (discovery list or manual address). API: `GET /api/music/setup`, `POST /api/music/setup/check {kind: auto|<kind>, url}`, `POST /api/music/setup/discover`, `POST /api/music/setup {kind, url, auth, username, password, api_key, user, stream_url}`, `POST /api/music/setup/remove`.

Optionally support environment variables in `envMusicConfig()` (they take precedence and lock the setting in the app). Error codes for the UI (`ampError.Code`) are translated in `core/web/index.html` (`L.de.e`, `L.en.e`); reuse `music_unreachable`, `music_dns`, `music_tls`, `music_auth`, `music_login`, `music_error`, `music_not_found` where they fit.

## Notes per server

- **Subsonic / OpenSubsonic** (implemented): `ping` without credentials identifies the server (`type`, `serverVersion`); `getOpenSubsonicExtensions` is public on Navidrome and tells whether `apiKeyAuthentication` and `transcoding` are available. With an API key, send only `apiKey` (never together with `u`/`t`/`s`, Navidrome rejects that with error 43). `getTranscodeDecision` is a POST with the client profile as JSON (names as in Navidrome's `core/stream/types.go`: codec profile type `AudioCodec`, limitations `audioSamplerate`/`audioBitdepth`, comparison `LessThanEqual`); the returned `transcodeParams` is a signed ticket valid for 48 h and still needs authentication on `getTranscodeStream`.
- **UPnP/DLNA** (implemented): SSDP `M-SEARCH` for `MediaServer:1`, device description → `ContentDirectory` control URL, `Browse` (`BrowseDirectChildren`/`BrowseMetadata`) and `Search`. Object IDs are arbitrary strings. Prefer a `res` the SA30 plays directly (format and sample rate); the server cannot be asked to convert. `albumArtURI` is fetched only from the server's own host.
- **Emby**: the API is very close to Jellyfin; `music_jellyfin.go` may work with small changes (header `X-Emby-Token`, `api_key`).
- **Plex**: `X-Plex-Token` in the URL, library sections of type `artist`, `/library/metadata/<id>/children`, part URLs for the files.

## Testing

`tools/sim/fake_jellyfin.py` shows how a simulator for the REST side can look; `tools/sim/fake_upnp.py` plays back what the SA30 would do (positions, track end, `FAKE_GAPLESS=0` for renderers without `SetNextAVTransportURI`, `FAKE_SPEED=10` to run through tracks quickly). Unit tests for format rules and stream URLs are in `music_test.go`.
