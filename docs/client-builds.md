# Offering the 3D client

A server can hand out [bingle-3d](https://github.com/noderunner/bingle-3d), the native 3D client, to its own
players: the builds its operator keeps on its disk, and a setup file that connects a client to this server as the
player who asked for it. [ADR 0151](decisions/0151-the-server-offers-the-3d-client-and-a-setup-file.md) says why
it is built as it is.

This is the client itself. A game's own files for a client (its 3D look) come from its install pack, or are built in with the game,
and are another thing: see [packs.md](packs.md#clients).

## The builds

Name a directory in `BINGLE_CLIENT_BUILDS`. It holds a folder for each version, named for it, with that release's
archives as they were published:

```
BINGLE_CLIENT_BUILDS=/srv/bingle/client ./bin/bingle

/srv/bingle/client/
  0.0.2/
    bingle-3d-windows-x86_64.zip
    bingle-3d-linux-x86_64.tar.gz
    bingle-3d-steam-frame.tar.gz
  0.0.3/
    bingle-3d-windows-x86_64.zip
    bingle-3d-linux-x86_64.tar.gz
    release.json
```

- A folder is named `0.0.3`, or `v0.0.3` as the release is tagged. An archive is named
  `bingle-3d-<platform>.zip` or `.tar.gz`, and its platform is read from that name. Anything else in the directory
  is left alone, and a folder that is not named for a version is logged at start.
- **For each platform the server offers the newest version that has an archive for it.** Above, Windows and Linux
  are 0.0.3 and Steam Frame is 0.0.2.
- **`release.json` says which API the builds were made for**: `{"version": "0.0.3", "api": "1.17.0"}`. A release
  that has one is offered only by a server it can use, by the client's own rule: the same major version of the API
  (`GET /api`'s `api_version`), and a minor the server has reached. A release without one is offered as it is, and
  the client's own light on its login screen is the check. A `release.json` that cannot be read, or that names
  another version than its folder, leaves the folder out.
- The directory is read once, at start: each archive on offer is hashed then, and sent from the disk afterwards.
  The server fetches nothing and never changes an archive (a player's copy with a setup file is written as it is
  sent: *A build with the player's setup file*, below). An archive may be up to 1 GiB, must be a plain
  file (a link is not followed), and is not sent if it was written to after the server started: restart the server
  after changing the directory.
- **A signature, if the folder has one.** Beside an archive, `<archive>.sig` (`bingle-3d-linux-x86_64.tar.gz.sig`)
  is the project's signature of that build, as bingle-3d's `docs/releases.md` defines it: exactly 89 bytes, the
  Ed25519 signature in 88 characters of padded base64 and one line feed. It is read once, at start, with the
  rest, and `GET /api/client` carries it as the build's `signature` (the 88 characters). **The field is not the
  server's word**: the server holds no key, checks nothing and passes on what the folder holds; only a client
  that has the project's public key can tell whether it is genuine. A file that is not a plain file (a link, a
  folder), is not 89 bytes or is in another form leaves the field out, with a line in the log that names the
  file and why and never what was in it. The build is offered all the same, and the page's downloads do not
  change.
- A directory that cannot be read stops the start. An empty one offers no builds, and still offers the setup file.

Unset, `BINGLE_CLIENT_BUILDS` changes nothing: the logo stays the link home it has always been, and the calls below
answer `404`.

## What a player sees

The logo in the top bar opens a menu: *Home*, then under *Download Game Client* a button for each platform (its icon
and version) and *Client Quick Setup Guide*, which opens the page at
`/client`: three numbered steps for Windows and Linux (download, unpack, run), the platform of the browser first. The
download is the player's own, with their setup file in it (*A build with the player's setup file*, below), so neither
offers that file by itself. The page is there only while the server offers builds, and its path is
stable, so an announcement can link to it. The name beside the logo stays the link home; the phone layout and a game fitted to the screen show the
logo alone, which is why the menu starts with *Home*. The menu names neither Bingle nor an instance's own name
([ADR 0110](decisions/0110-branding.md)), and a platform is shown by its name: Windows, Linux, Steam Frame, or the
name in its archive's for one the page does not know.

## The setup file

The page doesn't offer this file by itself. The call stays, for scripts and for clients that ask for it.

`POST /api/client/setup` answers with `bingle-3d-setup.toml`, made for the server and for whoever asks:

```toml
# Setup for the bingle-3d client. Put this file beside the program, or start it with
# --setup <this file>. The client reads it once and then deletes it.
format = 1
server = "https://games.example.com"
name = "ana"
sign_in_code = "bgc_…"
```

| Key | When | What it is |
|---|---|---|
| `format` | always | `1`. A client refuses a file whose format it does not know |
| `server` | always | The address the request came to: the one known to work from that player's machine, not `BINGLE_PUBLIC_URL` |
| `name` | a signed-in account | The account's name |
| `sign_in_code` | a signed-in account | A code that signs a client in once: `POST /auth/login {"code": "bgc_…"}` answers with a session token as a native sign-in does (ADR 0138) |
| `guest_key` | a guest | The guest's own key (`bgg_…`). The browser and the client are then one guest, so the client sits in the browser's seats |
| `certificate_sha256` | `BINGLE_TLS_SELFSIGNED` | The fingerprint of the certificate the server made for itself, `AB:CD:…`, so the client's first run does not stop to ask about it |

Somebody who is neither signed in nor a guest gets `format` and `server` alone.

**The file never carries a session.** It lands in a downloads folder and stays there, so for an account it carries
a sign-in code instead:

- it works **once**, and for **24 hours**;
- the session it makes is the client's own: listed in the account's sessions under the client's name, and ended
  without ending the browser's;
- no second factor is asked for when it is spent: the session that asked for the file had given it;
- it is made by a `POST` from the page (`X-Bingle-Session`), never cached, refused to an API token, and refused to
  an account whose password must be changed and to an administrator who has no second factor yet, as every other
  thing a sign-in does is;
- a new password, a password reset and *sign out everywhere else* end the codes not yet spent;
- an account is given ten files an hour.

A guest's key is all a guest is, so the file carries it as it is. Whoever has the file is that guest, as whoever
has the browser is.

What the client does with the file (where it looks for it, and what it writes to its own `config.toml` and
`keys.toml`) is bingle-3d's, and is described there.

## A link that opens the client

Beside *Join* and *Watch*, a page that has a build for the browser's platform (Windows or Linux, not in the phone
layout) offers *Join with Bingle3D* and *Watch with Bingle3D*. A click asks the server for a one-time code and hands
the system a link in the client's own scheme, which the client registers (bingle-3d #77); if the page still has focus
a moment later, *Download Game Client* appears beside it. [ADR 0163](decisions/0163-a-link-opens-the-3d-client-at-a-game.md)
says why it is built as it is. This is the contract a client keeps.

```
bingle-3d://join?server=https%3A%2F%2Fgames.example.com&room=K7MQ2X&code=bgc_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8
bingle-3d://watch?server=http%3A%2F%2F127.0.0.1%3A8080&room=K7MQ2X
```

| Part | What it is |
|---|---|
| `bingle-3d:` | the scheme |
| `//join`, `//watch` | the action, as the host: `join` sits (an open seat, or the one the player holds) else watches, as `--join` does; `watch` watches, as `--watch` does |
| `server` | required. The page's own origin: `https://host[:port]`, or `http://` only to this machine (`localhost`, `127.0.0.0/8`, `[::1]`). No path, not even `/`, and no query, fragment or user info |
| `room` | required. The room's code: 4 to 16 of `A-Z0-9` (the server writes six) |
| `code` | optional. `^bg[cj]_[A-Za-z0-9_-]{43}$`: good once, for a minute |

Each value is percent-encoded as `encodeURIComponent` does, and the page writes them in the order above; a client
percent-decodes each one and depends on no order. **A client rejects the whole link** for another scheme or action,
user info or a port or a path after the action (but for a lone `/` directly before the `?`, which a system may put
there as it hands the link over: Windows does; `join//?`, `join/x?` and `join/` with no parameters are still refused),
a fragment, a parameter not in the table or one given twice, a
missing `server` or `room`, a value that fails its pattern, or more than 1024 characters, and nothing in a link
becomes a command-line option. Any page can make such a link, to any server: the client shows which server it is
about to connect to, asks before one it has never used, and sends nothing it holds for one server to another. A
link carries no certificate fingerprint, and a client takes none from one.

**The code.** A link without one joins as whoever the client already is on that server. With one, the client trades
it with the server the link names, after its usual checks of that server, before it joins:

```
POST https://games.example.com/auth/client
Content-Type: application/json

{"code": "bgc_…"}
```

- An account's code (`bgc_…`) answers `{token, expires, me}`, as `POST /auth/login {code}` does (ADR 0138): a session
  of the client's own, listed in the account's sessions under the client's name.
- A guest's code (`bgj_…`) answers `{guest_key}`: a new key of the browser's guest, so the client sits in its seats.
  It is not the browser's own key.
- **Nothing is merged**, whatever the client sends as its bearer: the identity it already held for that server
  keeps its games. A link can come from anybody, with a code its maker minted for themselves, so a client that
  already holds an identity for that server says who it is and who the link would make it, and asks before trading;
  for a server it has never used, it trades nothing until the player has agreed to the server.
- `401`: the code was spent, is over a minute old, or was never one. The client joins as whoever it is, says so,
  and does not try the code again. `429`: too many from this address.
- The code is never written to a log, and nor is the link.

An administrator gets no code: the link opens without one, and the client signs in with the password and second
factor. The browser and the client may hold the same seat at once, as two tabs may.

## A build with the player's setup file

The page's download buttons give a player a copy of the archive with their own setup file in it, beside the program
(`bingle-3d-<platform>/bingle-3d-setup.toml`, mode 0600): unpack it, run the program, and it starts on this server
as them ([ADR 0174](decisions/0174-a-downloaded-client-carries-its-players-setup-file.md)). The button asks
`POST /api/client/download` with the archive's name, which makes the setup file as `POST /api/client/setup` does (the same
gates, counted against the same ten an hour) and answers with an address good once, within a minute; the browser
downloads from it. Where that cannot be had, the button downloads the published archive.

- **The copy is not the published build.** It claims no hash and no signature, and is never cached or sent in
  ranges. What `GET /api/client` lists, and what a client fetches to update itself, is still the published archive,
  byte for byte. Every published file in the copy is the published one.
- **A zip's copy** is the published bytes up to the zip's directory, the setup file, and a new directory: a copy of
  the file. **A tar.gz's copy** starts from the tar compressed again up to its end, which the server makes once per
  archive in the background at start and keeps in `bingle/client-builds/` in the user's cache folder (by the
  archive's hash, so a restart finds it made). For a 60 MB release that takes about two seconds; each copy then
  takes a few tens of milliseconds and no memory to speak of. A copy asked for before its prefix is made waits for
  it, up to 30 seconds.
- **Nothing for an operator to do**, but leave room in the cache folder for one more file about the size of each
  `.tar.gz` on offer. Files there for archives no longer offered can be deleted.

## The API

| Method & path | Response |
|---|---|
| `GET /api/client` | `{builds: [{platform, version, file, size, sha256, api?}]}`, in the order of their platforms |
| `GET /api/client/files/{file}` | one build's archive, sent from the disk. Its `sha256` is its strong `ETag`: `If-None-Match` answers `304`, and `Range` and `If-Range` are served. Anyone who can reach the server may fetch it |
| `POST /api/client/setup` | the setup file, `application/toml`, `Cache-Control: no-store` |
| `POST /api/client/download` | with `{file}`: `{url, setup}`, where to download that build with the asker's setup file in it (`setup` true, good once within a minute), or the published archive for somebody the file would not name. The same gates as the setup file; `404` for a build not on offer |
| `GET /api/client/download/{ticket}` | the build with the setup file in it, an attachment, `Cache-Control: no-store`, no ETag and no ranges; `404` once used or after a minute; `503` while a tar's prefix is still being made after 30 seconds |
| `POST /auth/login` | with `{code}`: `{token, expires, me}`; `401` for a code that was spent, is too old or was never one |
| `POST /api/client/code` | `{code}`: a link's one-time code, for the player who asks, from the page; `403` for an administrator and an API token, `429` past 30 an hour |
| `POST /auth/client` | with `{code}`: `{token, expires, me}` for an account's code, `{guest_key}` for a guest's; `401` for a code that was spent, is too old or was never one |
