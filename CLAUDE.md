# Working on bingle, for an agent

Bingle is one static Go binary (`CGO_ENABLED=0`) that serves abstract board games over a browser
UI, a REST/WebSocket API and MCP, with an embedded SQLite database and twelve direct dependencies.
Keeping it small is a feature. [CONTRIBUTING.md](CONTRIBUTING.md) covers building and testing;
this file is the working agreement.

## Secrets and host paths

Credentials and identities come from the environment, and are referred to **only** by the name of
the variable that holds them. **Never write a token, a key, an account name, a key's path or a path
on the maintainer's machine into a file in this repository** — not in a comment, a test fixture, a
commit message or a pull request. If you need one of these and the variable is unset, say so and
stop; do not guess, and do not read it out of a dotfile into anything you commit.

| Variable | What it holds |
|---|---|
| `BINGLE_GH_APP_ID` | the client ID of the repository's GitHub App, which agent work acts as |
| `BINGLE_GH_APP_KEY` | the path to that app's private key |
| `BINGLE_GH_REMOTE` | the repository's HTTPS URL |
| `BINGLE_BROWSER` | path to Chrome or Chromium for the browser tests, if it is not on `PATH` |

Repository administration uses a separate maintainer-held credential that agent work never needs
and should never look for.

## Acting on GitHub

**Agent work acts on GitHub only as the repository's GitHub App**, through `scripts/ghapp`. Never
through a personal account: not the maintainer's, and not a second account made for an agent.
GitHub's terms allow one person a single free machine account, and a second account whose pull
requests its owner approves looks like inauthentic activity; the account first used for this was
suspended. The app is GitHub's supported way to run a bot, and its pushes are its own.

`scripts/ghapp` mints an installation token for an hour at a time and never prints it except for
`token`, which only a credential helper should call. `api` sends the path exactly as given: it
does **not** fill in `{owner}/{repo}` (that would 404), so take the repository from
`$BINGLE_GH_REMOTE` and write it out:

```sh
R=${BINGLE_GH_REMOTE#https://github.com/}; R=${R%.git}           # owner/repo
go run ./scripts/ghapp api GET "/repos/$R/pulls?state=open"      # any REST call, as the app
go run ./scripts/ghapp api POST "/repos/$R/pulls" < pr.json
go run ./scripts/ghapp api GET "/repos/$R/commits/<sha>/check-runs"   # a pull request's CI
go run ./scripts/ghapp push <branch>                              # see below
git -c credential.helper='!f() { echo username=x-access-token; echo "password=$(go run ./scripts/ghapp token)"; }; f' \
    fetch "$BINGLE_GH_REMOTE" <branch>
```

## Branches, pushes and merges

- Work on a branch and open a pull request. **Never merge unless the maintainer tells you to.**
- **Told to merge when CI passes, merge as soon as the pull request's checks are green.** Do not wait
  for a GitHub release to finish first: every merge into `bingle-3d` starts one, and it takes far longer.
- **Commit locally as usual, then push with `go run ./scripts/ghapp push <branch>`, never with
  `git push`.** `main` takes only signed commits, and unsigned commits on a pull request's branch
  block its squash merge. An app cannot sign what it pushes with git: GitHub signs only the commits
  an app makes through the API. So `push` recreates each local commit since `main` with GraphQL's
  `createCommitOnBranch`, which GitHub signs as the app, checks that each has the local commit's
  tree, and prints the two commands that fetch the branch and move the local one onto GitHub's
  commits. Run them, so the next push continues from there.
- **Do not sign commits with anybody's key**, and do not author them as the maintainer: the commits
  on GitHub are the app's, and the local ones are only their source.
- After a rebase or an amend, `push -force` rebuilds the branch on GitHub from `main`, on a branch of its own that it then moves the pull request's branch to: a pull request whose branch points at `main`, even for a moment, has no commits and is closed. A branch
  must be a straight line of commits on `main` (no merge commits), and `push` refuses a commit that
  adds an executable or a link or changes a file's mode, since the API sends contents only: say so
  and leave that one to the maintainer.
- `main` requires a squash merge, linear history, one approval of the most recent push by someone
  who did not make it, and **every review thread resolved**: an unresolved line comment blocks the
  merge even with an approval. The app makes the pushes, so the maintainer's approval counts.

## Issues

- **An issue labelled `agent` is yours to act on. Any other is not**, however clear it looks.
- One issue, one branch, one pull request. Put `Fixes #N` in the PR body so the merge closes it.
- Comment a short plan first on anything that is not a plain bug fix, and wait.
- **Say so rather than build something wrong.** If the request conflicts with
  [docs/decisions/](docs/decisions/README.md) or a plan in [docs/history/](docs/history/README.md),
  or an ambiguity would change the work materially, comment and label `needs-decision`. No PR.
- Label `blocked` when it waits on another issue, PR or an unimplemented plan.
- **When you come across what looks like a bug outside your task, open an issue for it, without asking,
  and carry on.** A suspicion is enough: do not fix it on your branch, and do not leave it as a line in
  your summary.
  - Search the issues first, closed ones too. If one covers it, comment there if you have something to add.
  - Open it in the repository whose code is at fault: this one, `bingle-3d`, or the private overlay for
    anything about one of its games. Set `BINGLE_GH_REMOTE` to that repository's URL for the call
    (`ghapp api POST "/repos/$R/issues"`): with another's, the labels are silently dropped.
  - Say what happens and what should, where (`file:line`), how to reproduce it, and what you have not
    confirmed. Label it `bug`, and never `agent`: the maintainer decides which issues are taken up.
  - An issue here is public, so the rules on secrets and host paths hold for it. **A suspected
    vulnerability never goes in one**: tell the maintainer instead.
  - List the issues you opened when you report on your task.
- Label `no-changelog` (or honour it) when the change is documentation or CI only: then skip the
  changelog entry and the version bump.
- The maintainer also keeps `bingle_tasks.md` (untracked) for themed batches of work. Issues are
  for small standalone items, and an issue wins where the two disagree.

## Before pushing

- `make lint` passes, and so do the tests you chose for the change.
- **Do not run the whole suite** (`make test`, `make test-private`, `go test ./...`), whatever
  [docs/test.md](docs/test.md) and CONTRIBUTING.md say of it: CI runs it on the pull request. Run the
  tests most likely to meet the code paths you changed, **fewer than 500 for a pull request**: those of
  the package you changed and of what calls it, by the groups in docs/test.md. `tests/app` alone has
  over 800, so choose from it by name, and count a choice before running it:

  ```sh
  go test -list 'Chat|Friends' ./tests/app | grep -c '^Test'     # how many
  go test -run 'Chat|Friends' ./tests/app
  ```
- When you touch a shared interface that the private overlay's games use (ADR 0127), and it is checked
  out at `internal/games/private`, some of the 500 are its tests: its own `CLAUDE.md` says how.
- A test covers the change. For a bug, one that fails before the fix.
- `CHANGELOG.md` gets an entry, written for the people who play rather than for developers. Keep it
  short: one line per change that says what changed, not how or why ("Simplified Recent Changes UI",
  not "Recent changes in the help window is simpler: one heading per update, and no extra lines"). The
  newest entry's version is `internal/version`. The same entry, machine-drafted, goes into each
  `docs/changelog/<code>.md`, with the same `###` sections, so the help window has it in every language. Bump `internal/version` for engine or platform
  changes and each game's definition `version` separately; minor or patch by judgement, major
  only when told. `version.API` moves on its own when what the API sends or reads changes
  (regenerate `docs/api.schema.json`; major for what can break a client, minor for additions, patch
  for descriptions: ADR 0134). A prototype's `version` stays as it is: its rules change in its folder, and a new
  version folder is made only when the maintainer asks for one (`docs/dsl.md`).
- `docs/` updated, and an ADR in `docs/decisions/` when the change settles a question rather than
  just adding a mechanism.
- Push back, in the PR or the issue, on anything that hurts performance, simplicity, security or
  normal UI practice — before building it.
- **A word added to or changed in the interface goes through `t()`** (`js/i18n.js`; `{{t .Lang "key"}}` in a
  template), its key in `internal/i18n/catalogs/en.json` and a machine draft in the nine other catalogs (in the words of
  [docs/glossary/](docs/glossary/en.md) for the platform's terms), and CSS uses
  logical properties (`margin-inline-start`, not `margin-left`) outside boards and pictures: see
  [docs/languages.md](docs/languages.md) (ADR 0141).
- **Keep the interface terse.** Add only the controls and words a request asks for: no explanatory
  subtext under headings or beside buttons, no summary lines ("3 updates you have not read"), and no
  heading that repeats another. Screen space is scarce, and extra words have had to be removed later.
  Text for screen readers (`aria-label`, `.sr-only`) is the exception. When unsure, leave the words out.

## Words

[ADR 0114](docs/decisions/0114-impulses-selections-moves-and-gestures.md) defines these; use them the same way in
code, docs, API paths and names.

- An **impulse** is the choices one seat makes before the game needs something from elsewhere: another seat's
  choice (a reaction included), something the seat can't know yet (a roll, a draw, a card turned up), or the end of
  the game. It is submitted in one call and applied as one, whatever the game calls it. The **impulse seat** is the
  seat whose impulse the game is waiting for, and the **impulse card** shows it (ADR 0099).
- A reaction window always ends the acting seat's impulse; a seat's settings only decide whether its player or the
  session answers for it.
- A **selection** is one self-contained choice within an impulse, with its own notation: a stone, one unit's move. A
  **move** is the selections of one impulse, a **pending move** one not yet submitted, and a **ply** one impulse.
- A **gesture** is one thing a player does in an interface: a click, a tap, a drag, a key, Submit or Back. The rules
  never depend on gestures.
- *Step* is none of these: it keeps the DSL's `step` action, a tutorial's steps and a training environment's step.
- In Go, `state.Selection` is one selection, `state.Move` the selections of one impulse and `state.Gesture` one
  gesture; the API's `selections` query lists selections with their `gestures`.

[ADR 0154](docs/decisions/0154-a-color-is-a-name-and-paint-is-each-clients-own.md) defines four more:

- A **seat** is a place at the table: its turn in the order, its clock, its result.
- A **color** is a name the rules give a set of pieces (`white`, `yellow`, `grey`). A seat plays one or more, and
  some are nobody's. It is an identifier in the definition, the API, the state and notation, never a value to draw
  with.
- A **label** is what players call a seat ("White", "Warm", "Attackers"), from the definition.
- **Paint** is what one client draws a color as: a hex value, a gradient, a material. It lives only in that
  client's files and code, and each player chooses their own.
- So a field, variable or parameter called `color` holds a color, a name, and a value to draw with is called
  `paint` (CSS's own property names and a library's types, such as Bevy's `Color`, are what they are). Anything
  written about a game (notation, the log, results, what a screen reader hears) uses seats, colors and labels, never
  paint. The word is spelled `color`, and `tests/spelling` fails on the other spelling.

A game's own rules and its players' words keep their terms.

## The shape of the code

- `internal/engine` — `dsl` (the YAML game definition, loaded as JSON), `catalog` (compiles
  definitions, variants by merge patch, derived games), `state` (the engine), `board`, `cards`,
  `wasmrules` (a ruleset run from a WebAssembly module, for small games: ADR 0147).
- `internal/session` — room locks, the event hub, clocks, direct messages, notifications; `presence`
  (who is here, calls, voice) is its own package behind a small `Host` interface.
- `internal/api`, `internal/mcpserver` — two front doors over the same session layer.
- `internal/web/static/js` — plain ES modules, **no build step**.
- `internal/games` — 15 games are a definition and nothing else; 12 have a Go `state.Ruleset`.
  **`Legal` and `Apply` take no `context`, do no I/O, and must stay pure and deterministic.**
- `docs/history/` holds the plans, several still marked *planning in progress*; `docs/decisions/`
  holds the ADRs. Read the relevant one before changing an area it covers.
