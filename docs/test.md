# Testing bingle

## Prerequisites

- Go (matching `go.mod`)
- `golangci-lint`, for `make lint` (optional locally — CI always runs it; `make lint` skips it gracefully if it's not installed and just does the `gofmt` check)
- A Chrome or Chromium binary on `$PATH` (as `google-chrome`, `chromium`, or similar), or `BINGLE_BROWSER=/path/to/it`, for the browser-driven web UI tests. Without one those tests are skipped and the rest still runs; `make test-short` (or `go test -short ./...`) skips them on purpose, with the slowest simulations, and takes under a minute

## Running the tests

```sh
make test
```

This runs `go test ./...` — the entire suite, across every package, in one command. It's the single thing to run before opening a PR.

```sh
make lint
```

Runs `gofmt -l .` (fails if anything's unformatted — fix with `make fmt`) and `golangci-lint run` if it's installed.

## What's actually being tested

The suite has these kinds of tests, all driven by the one `go test ./...` command:

- **Unit tests** — small, isolated packages (`internal/engine/...`, `internal/session/roomcode`, etc.), no I/O.
- **Integration tests** — most of `tests/*`. These build a real `*app.App` (with a real, temp-file-backed SQLite database) and drive it in-process via `httptest`, exercising the real REST, WebSocket, and MCP handlers without binding an actual network port. This is the bulk of the suite.
- **Browser-driven tests** — `tests/app/web_*.go`. These use [`chromedp`](https://github.com/chromedp/chromedp) to drive a real headless Chrome instance against the running app, so they verify what actually renders and updates in the DOM (SVG board rendering, live WebSocket updates across two tabs, etc.), not just what the server returns.
- **Rules/engine tests** — `tests/tak` and `tests/classics` drive the engine directly: rule-by-rule Tak tests built from TPS positions, a perft check against the published Tak node counts, and randomized consistency tests that cross-check `LegalSelections` against `Apply`, mutated moves, notation and TPS round trips and piece conservation.
- **Engine hardening** — `tests/tak/fuzz_test.go` holds native Go fuzz targets (move and TPS parsers, structured-move application, the definition compiler: none may panic); run one with `go test ./tests/tak -run xxx -fuzz FuzzParseMove -fuzztime 30s`. `tests/allgames` adds `FuzzApplyAnyMoveToAnyGame`: arbitrary structured moves (including `aim`) against a mid-game position of every game, asserting that anything `Apply` accepts is one `LegalSelections` lists. `tests/board/limits_test.go` checks the board-size cap. `tests/classics/amazons_test.go` brute-forces every from/to/aim triple against the slide enumerator, and `tests/tak/completeness_test.go` does the same for stack moves.
- **Cross-game invariants** — `tests/allgames` runs one battery over every shipped game and variant (every enumerated move applies and round-trips through notation to the same position, the position document and planes keep their shape, action IDs exist, the start is playable); a new game JSON is covered the moment it is registered.
- **Two implementations of one game** — `tests/difftest` plays a reference and a candidate side by side from the same seeds, and reports the first selection where their legal selections, positions, notation, results or the end of an impulse (ADR 0114) differ, with the seed and the moves that led there. It is what a game converted from a Go ruleset to a declaration is checked against (see [dsl.md](dsl.md#converting-a-go-ruleset)); its own tests play every shipped game against a second compiled copy of itself, which also holds every ruleset to being deterministic for a seed.
- **Rules as a WebAssembly module** — `tests/wasmrules` tests the host of ADR 0147 (`internal/engine/wasmrules`) on the Draughts fixture, which the test itself builds into a module with `go build` (`GOOS=wasip1 GOARCH=wasm -buildmode=c-shared`), so no binary is committed and the first run compiles the standard library for `wasip1`. The same seed gives the same game to the byte on a used instance, a single one and a new module; a module that panics, never returns, wants too much memory or names a seat the game lacks fails its call alone, each method answering as it promises, and leaves the pool usable; a module of another ABI or with another import does not load; many games share a small pool (worth a run with `-race`); the three games are played to the end over HTTP; and the guest's JSON, which it reads and writes by hand, is held to `encoding/json`'s (`go test ./tests/wasmrules -run xxx -fuzz FuzzTheGuestsDecoder -fuzztime 30s`). `tests/difftest` plays the fixture's linked rules against the module over a random battery, and `tests/draughts` holds the fixture's own rules. The benchmark of what the boundary costs is `go test ./tests/wasmrules -run xxx -bench . -benchmem`. `tests/pack` loads the fixture as an install pack (`testdata.DraughtsPack`, which copies `tests/testdata/draughts/pack` and builds its `rules.wasm`) and refuses it made bad in each way [packs.md](packs.md) lists, one way at a time, the faulty rules among them; it also restarts a server without the pack and with it again, and its games stay readable and then play on. Its client's files (`clients/made-up`) are listed with their hashes, downloaded whole, by range and not again with `If-None-Match`, a 48 MiB one without the server holding it in memory, and refused in each way a client folder can be bad. `tests/apiplay` and one browser test (`TestWebPack_*`) play the pack's games through `BINGLE_PACKS`, and `scripts/smoke-test.sh` starts the binary with it.
- **What a selections query costs** — `tests/selections` is benchmarks only: one `selections` query through the server at the opening, in the middle and late in a few games, a rules pack among them, and each of its parts. `go test ./tests/selections -run xxx -bench . -benchmem` runs them in under ten minutes; the pack's TinyGo build is measured when `BINGLE_TINYGO` names TinyGo or it is on the `PATH`. Time them on a quiet machine.
- **The 3D client for download** — `tests/clientbuilds` reads directories of builds as an operator might keep them: the newest version of each platform, a release left out because its `release.json` names an API this server cannot serve or another version, a link not followed, and a file changed after the start not sent. `tests/app/client_downloads_test.go` serves them (whole, by range, not again with `If-None-Match`), asks for the setup file as nobody, a guest, a browser and an account, spends its sign-in code once and then finds it spent, a day old, or ended with the account's other sessions, and is refused it by each of a sign-in's gates; `TestWebClientMenu_*` opens the logo's menu in a browser, by click and by key, on a computer and a phone, and downloads a copy with the player's setup file from it. `tests/app/client_link_test.go` mints a link's code (ADR 0163) for an account and a guest and trades it once, within a minute, never merging the client's own guest, and is refused it as an administrator, a token or another site; neither the log nor the metrics hold a code. `TestWebClientLink_*` clicks *Join with Bingle3D* and *Watch with Bingle3D*, catches the page's navigation and reads the link, sees the download offered when the page keeps the focus and not when it loses it, and finds no link on a phone. `scripts/smoke-test.sh` starts the binary with `BINGLE_CLIENT_BUILDS`.
- **API-only play** — `tests/apiplay` plays every game in `GET /game-defs` to a finish over HTTP, with no browser and no knowledge of any game: random moves from `GET /moves/legal`, played by notation and by their fields in turn. A new game is covered the moment it is registered. A withdrawn game (ADR 0177) is skipped, since none can be made, and the full run leaves out Hex 15×15, 17×17 and 19×19, of which one scripted 19×19 game stands for the three. Patience games, which random play need not win, play 500 moves and then resign. Every preset in a game's setup catalog plays out as well, and the game must really be the one the options asked for. `-short` plays one game of each family and no presets.
- **Training support** — `tests/envs` (planes, fixed action IDs, batch stepping, recorded matches) and `tests/puzzles` (solver correctness and a re-proof of every shipped puzzle; `go run scripts/genpuzzles` regenerates them).
- **The bots' searches** — `tests/bots` holds the bots to what they promise, among it that a search decides the same with a record of what it did (ADR 0183) as without one; `go test ./tests/bots -run xxx -bench Search -benchmem -count 6` times one decision of each, with and without. `tests/botreport` makes the bot report of a small game and holds its shape, and that a seed repeats it but for times. `internal/botreport/runner` tests the reports of a server (ADR 0184): the turn, the limits, stopping, a fault; `tests/app/bot_reports_test.go` and `TestWebBotReport_*` make one over HTTP and in a browser, at a budget of a moment (`Manager.SetSearch`).
- **Load** — `tests/load` measures a person's move, and a bot's reply in a room, while a batch runs on every CPU (ADR 0162). It is not in the default suite: `BINGLE_LOAD=1 go test ./tests/load -run TestPeopleFirst -v` takes about 100 seconds and loads the machine; `BINGLE_LOAD_SECONDS`, `BINGLE_LOAD_PLAYERS`, `BINGLE_LOAD_SEARCHERS` and `BINGLE_LIVE_CPUS` change it. Its test file builds alone on an older checkout, for a before-and-after. `internal/cpu`'s own tests, the budget's, are worth a run with `-race`.
- **A call through a TURN relay** — `TestVoiceUI_CallThroughTURNRelay` in `tests/app` runs coturn in a container and two browsers in a call through it with relay-only ICE, checks from their statistics that the call is relayed and audio flows, and that the relay refuses an expired credential and one of another secret. It is not in the default suite: `BINGLE_TURN_RELAY=1 go test ./tests/app -run TestVoiceUI_CallThroughTURNRelay -v` takes about 12 seconds and needs `podman` (or `docker`), the image `docker.io/coturn/coturn:4.18.0` (pulled on the first run, skipped if the pull fails), free ports on `127.0.0.1` between 24000 and 26000, and a browser. [voice.md](voice.md#a-call-through-a-real-relay) says how the relay is set up.
- **Spelling** — `tests/spelling` fails when a tracked file, its name included, spells *color* the British way (ADR 0154). Its short list of exceptions holds the two tests that feed that spelling to the loader on purpose.
- **Smoke test** — `scripts/smoke-test.sh`, or `make smoke`. `make test` runs it after the Go
  suites, because it is the only check that exercises `main.go` and so the only one that would
  notice a start-up rule the Go tests never reach (the secure-connection rule of ADR 0065 broke it
  without a single Go test failing). Builds the real binary, runs it as a real OS process bound to a real port, and curls `/healthz`. This is the only check that exercises `main.go` and `internal/httpserve`'s actual `net.Listen` path end to end; everything else in `internal/app` is deliberately built to never bind a real listener itself, so it can be tested in-process (see `docs/history/plan.md` section 6.7).

### The fixture games

`tests/testdata` holds games only the tests play: the server never registers them, and
`testdata.Fixtures()` adds them to a test's server. They are there so that every shared feature
is tested through a public game, now that the commercial games are built apart (ADR 0127). Each
has its own tests (`tests/council`, `tests/tricks`, `tests/table`), so the tests that lean on it
lean on something sound.

- **Council** (`test-council`, a Go ruleset): a table of four, reactions, a choice of house per
  seat with a pool and a derived game per table, a setup catalog, tutorials, a map of areas, a
  page script and a stylesheet, and a practice study.
- **Tricks** (`test-tricks`, `-3`, `-5`; a Go ruleset): tables of three to five, hands only their
  owner sees, a board of choices crossed off in turn, tricks, and a plain deck that can wear a set
  of cards. Its page script draws the board's pictures and its players (`choiceIcon`,
  `seatIcon`).
- **Table** (`test-table`, a declaration): tiles laid from a hand onto a free board that grows,
  and the ring and marker shapes.
- **Freeplay**, **Tic-Tac-Toe** and **Connect Four**: the smallest games, kept for the tests that
  play one to the end.
- **Draughts** (`test-draughts`, `-6`, `-ballot`; `tests/testdata/draughts`): English draughts,
  the fixture for rules that run as a WebAssembly module (ADR 0147). Its rules are written against
  `wasmrules/guest` and import nothing of the engine, so the same package is linked in
  (`testdata.Draughts()`) and built into a module (`testdata.BuildWasm`). A capture must be made,
  and each jump of a chain is a selection of its own, so a chain is one impulse of several
  selections. Its variants are a second board and a start drawn by lot from the seed. It is not
  one of `testdata.Fixtures()`: the tests that want it register it. `draughts/faulty` is the same
  rules made to panic, loop, take memory or answer nonsense when a call asks, and is only ever run
  as a module.

### Courtfall

`tests/courtfall` pins the Go ruleset: the draft and its constraints (every
random draft places all ten tiles), turn structure, movement against an
independent reference implementation on random boards, exchanges with
fixed dice (`courtfall.RollDice` finds a generator state that rolls what a
scenario needs), shots and shoves, pushes and chains, every Court, secrecy
(public/own views, move-list masking, determinization) and a random-play
contract check of `Legal`/`Apply`/notation/planes/action space. REST-level
secrecy and the undo guard are in `tests/app/courtfall_rest_test.go`.

## CI's test timings

Each `go test` of CI's unit, browser and sims jobs writes its `-json` event stream to a file, and the run keeps it for seven days as an artifact (`gotest-unit`, `gotest-browser-1` to `-7`, `gotest-sims`, each a few megabytes) on the run's page, even when the job fails. The job's log still shows what a plain `go test` prints: the package lines and the output of each failed test (`scripts/ci-gotest.sh`). To rank tests by elapsed time from a downloaded file:

```sh
jq -r 'select(.Action=="pass" and .Test) | "\(.Elapsed) \(.Package) \(.Test)"' gotest-unit.json | sort -rn | head -20
```

A test that failed in some runs and passed in others shows as `fail` and `pass` events in different runs' files.

## Running a subset

Standard `go test` flags all work:

```sh
go test ./tests/session/...              # just one package
go test ./... -run TestMakeMove           # by test name, across all packages
go test ./tests/session/... -race -v      # race detector + verbose output
```

The concurrency-sensitive tests (`tests/session/make_move_concurrency_test.go`, `tests/app/ws_disconnect_test.go`) are worth running with `-race` after touching `internal/session/manager.go` or `internal/session/hub.go`.

## Tests run side by side

The tests of `tests/app` run at the same time, as many as `go test -parallel` allows (one for each
CPU). Each has a server and a database of its own, and a browser context of its own: cookies, storage
and cache that no other test sees, in the one Chrome they share. A test joins in by itself:
`newTestConfig` and `newChromedpContext`, which give it its server and its page, call `sideBySide`.
What that asks of a test:

- **Change nothing the process shares**: the environment, a package's variable, the CPUs all bots
  share. A test that has to calls `alone(t)` first, and nothing runs while it does.
- **Never sleep and then look, and never look once for what comes a moment later.** With others
  beside it a page may need longer, and by itself it needs less. Wait for what should be there
  (`waitJS`), or for the page to have drawn all it has to (`settled`, in a page given `countFetches`).
- **Leave a limit room.** A clock that a test runs down starts once the page is open, and a limit that
  something must keep within is a second, not thirty milliseconds.
- A test that makes its servers only in subtests calls `skipOtherShards(t)` and `sideBySide(t)` itself.

In the other packages the long tests that play every game do the same with `t.Parallel()` in their
subtests.

**A new database is a copy.** `testdb.Path(t)` (`tests/testdb`) is the file of a new, empty one, copied
from a schema the process makes once. Making it anew with `store.Open` takes about 50 ms, and hundreds
of tests start with one. Only a test of the schema itself opens an empty file.

## Browser tests

The browser-driven tests need a real Chrome/Chromium binary. `chromedp`'s default allocator looks for common names (`chromium`, `google-chrome`, etc.) on `$PATH`.

If you don't have one of those directly on `$PATH` — for example, if your Chromium is installed as a Flatpak (`org.chromium.Chromium`) rather than a native package, as on some immutable-OS setups — a small wrapper script makes it discoverable:

```sh
mkdir -p ~/.local/bin
cat > ~/.local/bin/chromium <<'EOF'
#!/bin/bash
exec flatpak run org.chromium.Chromium "$@"
EOF
chmod +x ~/.local/bin/chromium
```

Make sure `~/.local/bin` is on your `$PATH`. This is local machine setup only — it's not part of the repo, and CI runners have a real Chrome/Chromium on `PATH` already with no wrapper needed.

The shared helper `newChromedpContext` (`tests/app/browser_test.go`) opens a page in a browser context of its own, in the one browser the tests share: starting a browser for each cost more than most of the tests do. The first test that wants it starts it, and the last one done with it stops it, kills any leftover process holding its profile directory and deletes the directory — so the quirk below no longer accumulates across runs on its own. A test that needs the browser started in a way of its own (`newChromedpContextWith` with flags: the voice tests' made-up microphone) gets one of its own.

### Writing a browser test

`tests/app/browser_test.go` is the only file of the package that imports `chromedp` or `cdproto`. A test
runs *steps* with `runSteps(ctx, stepNavigate(url), stepWaitVisible("#id"), ...)`, evaluates JavaScript with
`stepEval` and `stepEvalTo` (or the helpers `evalString`, `evalInt`, `evalBool` and `waitJS`), and listens
with `collectJSErrors`; a thing no helper does yet is a new `step*` function there, not a `chromedp` call in
the test. A new release of `chromedp` is then a change to that one file.

A request that changes something, sent from a page that has no guest yet, goes through the page's own
`api.js` (`import("/static/js/api.js").then(m => m.api.startTutorial(...))`), not a `fetch` of the test's
own. The guest comes from the answer to the page's first such request, and `api.js` holds back the page's
others until that answer arrives. A `fetch` sent at the same time gets a guest of its own, and if its cookie
lands first, the page's guest replaces it (#382).

`chromedp` and `cdproto` are test-only (`go list -deps .` names neither) and move together. The browser is
started with `remote.WebSocket`: since `chromedp` 0.21 the default is a pipe handed to the browser as file
descriptors 3 and 4, which the wrapper script of a Flatpak Chromium above does not pass on.

The helper starts the browser before the test's timeout begins, under a start deadline of its own
(`browserStartTimeout`, 90 seconds): a slow start spends none of the test's budget, and a browser that
never starts fails with "starting the browser" and chromedp's own error (#396).

### Looking at the UI

`scripts/shot/main.go` (build-tagged `ignore`, run with `go run`) drives a running server with headless Chrome and saves screenshots of the lobby and a mid-game Tak position (desktop, mobile, dark, history, mid-move):

```sh
BINGLE_ADDR=127.0.0.1:18099 BINGLE_DB_PATH=/tmp/shot.db ./bin/bingle &
go run scripts/shot/main.go http://127.0.0.1:18099 /tmp/shots
```

### Known quirk: orphaned Chrome processes filling `/tmp`

On at least one Flatpak-Chromium setup we hit during development, killing the browser at the end of a test (via context cancellation) didn't reliably terminate the real Chrome process tree underneath the `flatpak run`/`bwrap` sandbox layer — the kill signal doesn't always propagate through that extra layer of indirection. Left unchecked, this silently accumulates orphaned headless-Chrome processes across many test runs and can fill `/run/user/<uid>` (a tmpfs), which then makes *every* subsequent browser test fail with a confusing "no space left on device" error that has nothing to do with your code.

If browser tests start failing that way, check before assuming it's a real regression:

```sh
pgrep -c chromedp-runner
df -h /run/user/$(id -u)
```

If there's a large process count or high disk usage, clean it up (safe — this is disposable per-run browser profile data, not project or user data):

```sh
pkill -9 -f 'chromedp-runne[r]'   # the [r] keeps pkill from matching its own command line
find /run/user/$(id -u)/.flatpak/org.chromium.Chromium/tmp -maxdepth 1 -name 'chromedp-runner*' -exec rm -rf {} +
```

This is purely a local-dev-machine concern with this specific Flatpak setup — CI runners start clean every time and never see it.

### The store's wrapper contract

`tests/store/measure_test.go` reads `internal/store`'s own source and fails if a statement reaches
for the database directly instead of going through the wrapper in `measure.go` — so every
statement stays named and counted. If it fails on code you have just written, the fix is to call
`s.exec` / `s.query` / `s.queryRow` / `s.begin` (or `tx.exec` / `tx.queryRow`) with a statement
name; [observability.md](observability.md) says how names are chosen.

### Known quirk: the ports `tests/httpserve` binds

`httpserve.Config` names a listen address, and `httpserve.Serve` binds it — there is no way to
hand it a listener that is already open, which is deliberate (only `main` binds; see
`internal/app`'s doc comment). So a test there has to name a port *before* the server binds it,
and the usual trick — listen on `:0`, read the port, close the listener, pass the address on —
is a race these tests lose. The port comes out of the kernel's ephemeral range, and between
the close and the bind the kernel can hand that very port to one of the many outgoing
connections the ACME tests make. That is not theoretical: it is what made this package fail in
CI, as `bind: address already in use` on the redirect listener or as a listener that never came
up.

`freeAddr` therefore takes ports from a fixed window (`portWindowBase`, `portWindowSize` in
`tests/httpserve/serve_test.go`) **below** the ephemeral range, one at a time, binding each
candidate once to check it is free. A test asserts the window really is below this machine's
`/proc/sys/net/ipv4/ip_local_port_range`, so a tuned-down range is reported rather than left to
flake. **A new test in this package should call `freeAddr` and never `net.Listen` on `:0`.**

The other half of that flake was the shutdown budget. `net/http`'s `Server.Shutdown` waits a
little over five seconds before it will abandon a connection that was accepted but never sent a
request header (Go issue 22682), and these tests leave exactly those behind — the certificate
warm-up handshakes against the TLS port, and the refusal test's dials. `shutdownBudget` allows
30 seconds for that, where it used to allow 5.

## CI

`.github/workflows/ci.yml` runs on every push and pull request, and nightly at 06:17 UTC. The
commands are the same ones described above; they are split across jobs that run at the same time,
because a runner has few cores and the suite is dominated by two packages:

| Job | What it runs | About |
|---|---|---|
| `lint` | `gofmt -l`, `go vet ./...`, `golangci-lint run` | |
| `unit` | `go build ./...`, every package the next two jobs leave, then the smoke test | 2 min |
| `browser` | `tests/app`, split seven ways by `$BINGLE_TEST_SHARD` | 1½ min a shard |
| `sims` | whole games: `tests/apiplay`, `tests/bots`, `tests/botreport`, and `tests/batch`, short on a pull request, in full on main and nightly | 1 min on a pull request |
| `container` | the container image and `/healthz` against it | |
| `ci` | nothing: it is green only when all of the above are | |

A pull request finishes in the time of its slowest job rather than the sum of all of them. The browser
suite is by far the longest, and its tests fill a runner's processors however many run at once, so it is
split over seven. More than that would gain little: a runner needs half a minute before its first test,
and GitHub runs twenty jobs of an account at once.

Two things follow from this that are worth knowing:

- **A pull request does not play the long bot simulations.** `tests/batch` runs with `-short`, which
  keeps the batch machinery, determinism and metrics tests and skips the tuning search on the Council
  fixture (`TestATuningSearchOnAStudy`). They measure throughput rather than
  correctness, and they run in full on every push to main and every night. Run them yourself with
  `make test-sims` when touching the bots, the batch runner or the tuner.
- **Chrome does not compete with the bot simulations.** Each browser shard has a runner to itself,
  and the simulations one of their own.

Pushing again to a pull request cancels the run in progress.

### The private overlay

Games built apart from the public repository live in the private overlay (ADR 0127), a checkout at
`internal/games/private` compiled in with `-tags private`. Without the tag nothing of it is
compiled, and CI here never sees it. With it checked out:

```sh
make test-private     # the whole suite with the overlay's games, and their own tests
```

Its browser tests share the public helpers of `tests/app`, so `make test-private` copies them in as
`private_*_test.go` (which git ignores) while it runs. Its own CI does the same against this
repository.

### Sharding tests/app

`$BINGLE_TEST_SHARD` is `i/n`: the run keeps the tests whose name hashes into bucket `i` of `n` and
skips the others. The check lives where a test gets its server or its page (`newTestConfig`,
`newChromedpContext`), so a new test joins a shard on its own and the buckets stay even —
`tests/app/shard_test.go` asserts that they do, and prints the distribution:

```sh
make test-browser SHARD=2/4            # one shard, as CI runs it
make test-browser                      # all of them
go test ./tests/app -run TestShardOfIsStableAndBalanced -v
```

A test's subtests travel with it, and a malformed spec fails the tests rather than quietly running
everything. A test of `tests/app` with neither a server nor a browser is not sharded: those are quick,
and every shard runs them.
