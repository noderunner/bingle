# Contributing to bingle

Thank you for helping. Bingle should be easy to download, build, test and change; if something
here does not work for you, that is a bug in the project, so please say so.

## Set up

```sh
git clone https://github.com/noderunner/bingle.git && cd bingle
make build         # bin/bingle (needs only Go: see go.mod for the version)
make test          # the whole suite
make lint          # gofmt, and golangci-lint if it is installed
```

The browser-driven tests (`tests/app`) need Chrome or Chromium on your `PATH`, or `BINGLE_BROWSER`
set to its path; without one they are skipped. `make test-short` skips the slowest tests.
[docs/test.md](docs/test.md) says what each group of tests covers.

## Making a change

1. **Open an issue first** for anything big (a new game, a change to the API or the database),
   so we can agree on the shape before you spend time on it.
2. **Write the test first** where you can: a failing test that shows the bug or the rule, then the
   change that makes it pass. Tests live in `tests/<package>/` and use only the exported API of the
   package they test. UI behaviour is tested in a real browser in `tests/app`.
3. **Keep to the shape of the code around you**: comments say *why*, not what, and the naming
   and layout of the neighbouring files is the style guide. `gofmt` and `make lint` must pass.
4. **Document it**: a user-visible change goes in the relevant file under `docs/`; a decision that
   was hard or that someone will ask about later gets an ADR in `docs/decisions/`
   (copy the newest one for the shape, and add it to the index).
5. **Version it**: change a game's definition or Go code and you raise its `version` in its definition
   (patch for a fix, minor for a new rule or option; a game stays below 1.0.0 until its owner
   calls it finished). A change to the engine or platform raises `internal/version`. A change
   to what the API sends or reads regenerates `docs/api.schema.json` (`go run ./scripts/genschema`)
   and, judged by the schema's diff, raises `version.API`: major for what can break a client (a
   field or endpoint removed or renamed, a type or meaning changed, a new event or status a client
   must handle), minor for an addition a client may ignore, patch for descriptions alone (ADR 0134).
6. **Say it in the changelog**: add what changed, for players, to the newest entry of
   [CHANGELOG.md](CHANGELOG.md), or start a new entry (`## 0.4.0 - 2026-10-26`, the engine's
   version) when you raise `internal/version`. The help window of the game shows that entry
   under *Recent changes*, so write it for the people who play. Add the same entry, in each
   language, to the changelogs in [docs/changelog/](docs/changelog) (a test checks that each has it).
7. Open a pull request that says what changed and why, and how you checked it.

## Adding a game

Most games are one YAML file: board, pieces, actions, win rules. Start from
`tests/testdata/tictactoe.yaml` (Tic-Tac-Toe, kept as a test fixture) and read
[docs/dsl.md](docs/dsl.md); a game can also carry tutorials
([docs/tutorials.md](docs/tutorials.md)). Games with chance, hidden information or rules a
definition cannot say are a Go `state.Ruleset` behind the same API (ADR 0025; Courtfall and Fist are
good examples). Every game needs:

- a definition with `version`, `designers`, `publisher` (when known) and a short `description`;
- a rules guide: one `rules.md` that teaches a newcomer the whole game, with diagrams where a
  picture helps (`scripts/guide_diagrams.py` draws the SVGs in the existing guides);
- registration: a file of its own in `internal/games/all`, `<package>.go`, with the build tag
  `//go:build !no_<package>` and an `init` that calls `registry.Register` (see `internal/games/registry`);
- a place in the cross-game test battery (`tests/allgames` picks up every registered game by itself).

In a Go ruleset, mind what a selection names in `Piece`. Where a client finds a `piece` with a `to` and no
`from`, it may show that piece at `to` before the move is sent. So:

- for a piece put down, name its kind, by its id in the definition's `pieces`;
- for a card, an ability or anything else used on a position, name that by an id which no kind of piece has:
  a client shows nothing for it.

## Conduct

Be kind and assume good faith. Disagree about the code, not the person.

By contributing you agree that your contribution is released under the project's [MIT license](LICENSE).
