# 0184. A bot report is made on the server, one at a time, in the batches' turn

Status: accepted (2026-12-03), for issue #520. Builds on the bot report ([ADR 0183](0183-a-bot-report-says-what-the-searches-did.md)),
the limits on batches ([ADR 0161](0161-limits-on-batch-jobs.md)) and the CPU budget ([ADR 0162](0162-games-with-people-go-first.md)).

## Context

The bot report was a script only. A player wants it in the Analysis tab, without a checkout. On a server it is a
few minutes of one CPU beside people's games, and what it says of time depends on what else the machine does.

## Decision

The plan agreed on the issue:

- **`internal/botreport/runner` makes them**, with `run_batch` as for a batch. Reading is anybody's, as a batch's
  report is. Only whoever asked, or an administrator's own session, may stop one.
- **One at a time, on one CPU, in the batches' turn** (`batch.Manager.Hold`, as the ladder): never beside a batch or
  the ladder, so the numbers are of a quieter machine. A report waits for the batch now playing (12 hours at the
  ceiling), and goes before those queued behind it.
- **Behind live play**: it holds one background slot and gives way before each search and each ply
  (`botreport.Options.Shared`), never while something is timed. Nothing gives way inside a search: one minimax decision
  of Fendo took 49 seconds, as it does in a batch. Minimax's second scoring may spend 8 × 30,000 positions, more than a
  batch's spec may ask for; the report decides it, not a player.
- **Limits, as constants**: 8 queued on the server, one queued or running and ten begun in 24 hours a player (an
  administrator's own session has only the queue's), and 30 minutes a report, waits for a slot counted and the wait
  for the turn not. A refusal is `429 {error, limit, max}`. A game already queued or running is answered with as it
  is. Seed 1, and no `-deep`.
- **The newest report of each game is kept** (`bot_reports`, its JSON and its numbers as text), shared by everybody.
  What is queued, running or failed is in memory, and a restart forgets it. The batches' table is not used: a client's
  list, MCP's `list_batches` and the games-a-day allowance would see rows that are no batch. Only listed games are
  reported on, none made with setup options and none withdrawn, so the catalog bounds the table.
- **Out of date** is a label, when the game's or the engine's version is not the one it was made with. A prototype
  changed in place keeps its version, and its old report has no label.
- **What the machine did to it is said.** A report counts at how many of its searches something else was searching,
  and a finding that hangs on a time or on what a second reached says so (`timed`: `few-playouts`, `unsteady`,
  `slow-tactical`, `pieces-back`). The lines of ADR 0183 stay. Left out on a server: allocations (`MemStats` is the whole
  process's, and reading it stops every goroutine), and the processor and the Go version, which no page tells anybody.
- **The report is English**, its words the server's, and marked so; only the interface around it is translated. Each
  finding has its `code`, so wording them later is an addition.
- **A fault is the report's alone.** With one worker the searches run on the runner's goroutine, so a panic in a game's
  rules fails the report. A search whose context ends answers with its best so far and no error, so `botreport.Make`
  checks the context. A number JSON has no form for is written as 0, after the findings have said what it was.
- **No per-player visibility**: a server's games are everybody's who reaches it, private ones too
  ([ADR 0140](0140-the-overlays-games-are-marked-private.md)). A game not in the catalog is not listed.

## Consequences

- A report holds the batches back for its few minutes while the other CPUs idle, 30 minutes at most.
- MCP has no tool for it.
- Any player with `run_batch` may still stop or delete anybody's batch, which reports do not copy.
