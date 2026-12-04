# Scripts

Helper programs. None is needed to build, run or test bingle.

| Script | What it does |
|---|---|
| `ghapp/` | `go run ./scripts/ghapp token\|api\|push`: acts on GitHub as the repository's GitHub App, for agent work; `push` recreates a branch's commits through the API so that GitHub signs them (CLAUDE.md). |
| `smoke-test.sh` | Builds the binary, runs it on a real port and checks `/healthz` (CI runs it). |
| `run.example.sh` | An example of starting bingle with HTTPS, email and a TURN relay. Copy it to `run_bingle.sh` (git ignores that name) and edit. |
| `gendocs/` | `go run scripts/gendocs/main.go > docs/games.md` regenerates the game catalog. |
| `genpuzzles/` | `go run scripts/genpuzzles/main.go` regenerates and re-proves `internal/puzzles/puzzles.json`. Its bots search each game with the game's own `bots:` settings (ADR 0181). |
| `tune/` | Plays bots against each other to tune the numbers of a game whose practice study has knobs (ADR 0126, 0186): a guide's, or a heuristic's and weights' that the whole of a seat's search reads. Its bots play with the game's own `bots:` settings, as a batch's do (ADR 0181). See below. |
| `botreport/` | `go run scripts/botreport/main.go meridians` says what each bot's search does in a game, and what of it is out of line (ADR 0183): the look before a batch, in about two minutes of one CPU. `-json` prints JSON, `-seed N` another seed's games, `-cpus N` searches at once, `-deep` steadiness at 16 times the playouts, `-packs DIR` a pack's game, `-iterations N` a count of playouts in place of MCTS's second. |
| `cardsheet/` | `go run scripts/cardsheet/main.go <url> <game> internal/games/<package>/guide/cards.svg` draws every card of a card game as one picture for its rules, with the page's own card drawing in headless Chrome. Run it again when the cards or the suits change. |
| `shot/` | Takes screenshots of a running server with headless Chrome, for reviewing UI changes (the images in `docs/screenshots`). |
| `audit/` | `go run ./scripts/audit` measures sizes, function lengths, comments, churn, coupling, unused names and duplication for the code audit; `ci-logs.sh` and `ci-report.sh` download and summarise recent CI runs through the GitHub App (docs/history/code-and-architecture-audit-findings.md). |
| `bingle_env.py` | A Gym-style Python client for the training environments (docs/mcp.md); standard library only. |
| `guide_diagrams.py`, `guide_lib.py` | Draw the SVG diagrams of the rules guides (`python3 scripts/guide_diagrams.py [game...]`). |

## Tuning a game's numbers

**A game gets knobs** from its practice study (`batch.Study`, registered beside the game in
`internal/games/all`): `Knobs` lists each number with the range worth searching and the `Step` it
moves by, and `Shipped` is what the game plays with. A study whose numbers are its rules' (a
heuristic's terms, a guide's margins, the weights of ADR 0179) is also a `batch.Tuner`: `Tuned(game,
t)` returns a copy of the game whose ruleset reads `t`, which a batch hands to the tuned seat's bot
alone. Chess's study (`internal/games/chess/study.go`) is the example: knobs and nothing else.

**A tuning is found** by `tune`. In a game without picks the tuned player plays the shipped one, the
seats rotated, and a draw scores half. Search at a small budget, validate at the shipped one:

```sh
nice go run scripts/tune/main.go -base chess -bot minimax \
    -player minimax_nodes=5000 -validate-player minimax_nodes=30000 \
    -knobs knight,bishop,rook,queen,pawn_advance \
    -generations 8 -pop 4 -games 100 -confirm 200 -validate 400 -out /tmp/tune-chess.json
```

Each generation keeps the best mutation only when its confirmation games put it ahead of the parent
by more than a standard error. The run ends with the tuned player against the shipped one on 400
games nothing was fitted to, and its z-score: 400 games have a standard error of at most 0.025.
`-resume` continues from `-out`.

**A tuning is shipped** only when that validation clears z ≥ 2. A pick's tuning goes into the game's
file of tunings with `-ship FILE` (Cthulhu Wars' `tuned.json`); a game whose numbers are its rules'
takes them as its Go defaults (Chess's `shipped` in `weights.go`) and raises its minor `version`, since
its bots play differently. The pull request carries the run and the validation.

