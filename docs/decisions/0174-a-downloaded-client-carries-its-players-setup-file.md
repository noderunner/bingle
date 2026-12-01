# 0174. A client downloaded from the page carries its player's setup file

Status: accepted (2026-11-30), for issue #475. Replaces the line "the server ... never looks inside an archive" of
[ADR 0151](0151-the-server-offers-the-3d-client-and-a-setup-file.md); the rest of 0151 stands.

## Context

A player who downloaded the 3D client from the logo's menu made two downloads: the archive for their platform, and
*Profile Configs* (`bingle-3d-setup.toml`), which they then had to put beside the program by hand. The maintainer
asked that the archive itself hold the setup file: unpack, run, and the client starts on this server as that player.

Two things already decided pull against it. ADR 0151 has the server send each archive from the disk as it was
published, never looking inside one. And since bingle-3d #149 (bingle #459) a build may be signed: `GET /api/client`
lists its hash and signature, and the client's own update (bingle-3d #150) checks the signature over that hash
before it installs anything. An archive with a file added has other bytes, so it is not the signed build.

## Decision

- **Two kinds of download.** What `GET /api/client` lists and `GET /api/client/files/{file}` sends, which is what a
  client fetches to update itself, stays the published archive, byte for byte, with its hash and its signature. The
  archive with a setup file is a second kind, from the page only, which claims no hash and no signature. A player
  unpacks it by hand, as before, and the client never checks the program it is running.
- **It is asked for as the setup file is.** `POST /api/client/download {file}` makes the setup file with the same
  code and the same gates as `POST /api/client/setup` (`auth.ClientSetup`): from the page or with a guest's key,
  refused to an API token and to a sign-in that must first change its password or add a second factor, and counted
  against the same ten an hour for an account. Its answer is an address good **once, within a minute**
  (`GET /api/client/download/{ticket}`), so the browser downloads the archive as it does any file, straight to disk.
  That download is never cached and has no ETag and no ranges: it holds a credential, and it is another file each
  time. Somebody the file would not name (a request with nobody behind it) is sent to the published archive.
- **The file goes beside the program**, in the archive's one top folder (`bingle-3d-<platform>/`), readable by its
  owner alone (mode 0600 in both kinds). The client reads it once and deletes it, as it does today; the update
  (bingle-3d #150) moves only the files a new release holds, so it never touches it. The Steam Frame's archive gets
  the file the same way, and it is uploaded with the rest of the folder.
- **Nothing is unpacked, and no archive is held in memory.**
  - A zip is sent as published up to its central directory, then the setup file as one stored entry, then the old
    directory with one more line and a new end record. The work is a copy of the file.
  - A gzipped tar ends with blocks of zeros that a reader stops at, so a file cannot simply be appended. Once for each
    archive, in the background from the start, the server compresses the tar again up to those zeros, ending on a
    sync flush, and keeps the result on disk by the archive's hash (in the user's cache folder). A download is then a
    gzip header, that prefix, a short second deflate stream with the setup file and the tar's end, and a trailer
    whose CRC goes on from the prefix's. A download that comes before its prefix is ready waits for it, up to 30
    seconds.
  - Measured with release v0.0.19 (a 60 MB tar.gz and a 58 MB zip): the tar's prefix takes 1.9 s, once; each
    download then takes about 20 ms of the server's work, and the process stays under 20 MB.
- **The archive on disk is never changed**, and no build is left out for want of a prefix: a tar whose prefix could
  not be made is still offered as published, and only its copy with a setup file is refused.

## Consequences

- *Profile Configs*, the setup file's own download, is gone from the menu and the quick setup page (the maintainer's
  decision, issue #495, once the download and the client's update had been tried): a player who already has the
  client signs in on its login screen. `POST /api/client/setup` stays, for clients and scripts, as does the client's
  reading of the file.
- The page's download buttons ask for the player's own copy, and fall back to the published archive if that cannot
  be had.
- A guest's archive holds the guest's key, which does not expire, as the setup file does today.
- Recompressing changes nothing a player sees: every published file unpacks byte for byte as it was. The copy of a
  tar is a little larger than the published one (about 4% for v0.0.19), as it is compressed at Go's default level.
