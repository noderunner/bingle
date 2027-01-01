# Scripts

Helper programs. None is needed to build, run or test bingle.

| Script | What it does |
|---|---|
| `ghapp/` | `go run ./scripts/ghapp token\|api\|push`: acts on GitHub as the repository's GitHub App, for agent work; `push` recreates a branch's commits through the API so that GitHub signs them (CLAUDE.md). |
| `smoke-test.sh` | Builds the binary, runs it on a real port and checks `/healthz` (CI runs it). |
| `run.example.sh` | An example of starting bingle with HTTPS, email and a TURN relay. Copy it to `run_bingle.sh` (git ignores that name) and edit. |
| `gendocs/` | `go run scripts/gendocs/main.go > docs/games.md` regenerates the game catalog. |
| `genpuzzles/` | `go run scripts/genpuzzles/main.go` regenerates and re-proves `internal/puzzles/puzzles.json`. Its bots search each game with the game's own `bots:` settings (ADR 0181). |
| `tune/` | Plays bots against each other to tune the guide weights of a game whose practice study has knobs (ADR 0126). Its bots play with the game's own `bots:` settings, as a batch's do (ADR 0181). |
| `botreport/` | `go run scripts/botreport/main.go meridians` says what each bot's search does in a game, and what of it is out of line (ADR 0183): the look before a batch, in about two minutes of one CPU. `-json` prints JSON, `-seed N` another seed's games, `-cpus N` searches at once, `-deep` steadiness at 16 times the playouts, `-packs DIR` a pack's game, `-iterations N` a count of playouts in place of MCTS's second. |
| `cardsheet/` | `go run scripts/cardsheet/main.go <url> <game> internal/games/<package>/guide/cards.svg` draws every card of a card game as one picture for its rules, with the page's own card drawing in headless Chrome. Run it again when the cards or the suits change. |
| `selections/` | `go run ./scripts/selections -o played.json [game...]` plays random games and writes down which kinds of selection each offered (the action, the piece, whether it has a place to start and to end, its choices), for a client's test that it can draw all of them: bingle-3d reads the file against its looks. Every game takes a few seconds. |
| `shot/` | Takes screenshots of a running server with headless Chrome, for reviewing UI changes (the images in `docs/screenshots`). |
| `audit/` | `go run ./scripts/audit` measures sizes, function lengths, comments, churn, coupling, unused names and duplication for the code audit; `ci-logs.sh` and `ci-report.sh` download and summarise recent CI runs through the GitHub App (docs/history/code-and-architecture-audit-findings.md). |
| `bingle_env.py` | A Gym-style Python client for the training environments (docs/mcp.md); standard library only. |
| `guide_diagrams.py`, `guide_lib.py` | Draw the SVG diagrams of the rules guides (`python3 scripts/guide_diagrams.py [game...]`). |
