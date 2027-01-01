# 0188. A player's statistics are added up from a summary of each game

Status: accepted (2027-01-01). Builds on [ADR 0126](0126-a-game-describes-its-own-practice.md) (a game describes
its own practice), [0130](0130-badges.md) (badges) and [0162](0162-fair-cpu-for-bots.md) (the CPU's shares).

## Context

Players want to know how they do in a game: how often they win and as what, and in a game of dice, whether the
dice are against them. A practice batch already measures such things, by a study the game brings, over games of bots.
The games of people are in the database with every position, but a long game is many megabytes of positions, a
report over all of them cannot read them while somebody waits, and retention deletes them in the end.

## Decision

**A finished game is read once, and a small summary is kept of each seat an account played in it.** A report adds the
summaries up, and reads no position.

- **The game's study says what is kept and what the report holds** (`batch.PlayerStudy`, two functions more than a
  `batch.Study`): the observer that watches a batch's game watches the saved positions, `Summary` keeps what one
  seat did, and `PlayerReport` adds a player's summaries up. What any game has (games won, by faction, number of
  players, opponent and ending, and winning streaks) the platform adds up itself. A game without one has no tab.
- **Reading is the background's work**: one game at a time, in the bots' background share of the CPU, as a game ends
  and once a minute for those that are left. A game that ended before there were statistics is one not read
  yet, so nothing is migrated. One that cannot be read is logged, counted
  (`bingle_game_summaries_total{outcome="failed"}`) and set aside until the server starts again.
- **Retention waits** for a finished game to be read. The summaries then stay (`game_summaries`), without the room,
  when the game goes: a report does not change because a game was deleted.
- **The whole record of a seat is kept, not only what today's report shows**, so that a later report covers
  the games deleted meanwhile. It holds numbers and ids, and nobody's name.
- **What counts**: a finished game in which the account held exactly one seat and made a move of its own. Not a
  tutorial, a practice batch, a game called off, or a table where one person held several seats. A seat a bot took
  over counts for nobody. A game still being played never counts, since a report could tell what its view hides.
- **Anybody may read a report**, a guest too, as they may a listed rating. So it says nothing that a reader may not know: only
  the player themselves are given the rooms of their games, and opponents who are people are counted together and never named. Bots
  are named.
- **A game's page script draws the game's part** (`playerStats(report, info)`), and the platform's script gives it the
  tables, the charts and the platform's words.

Deleting an account deletes its summaries, and with them its statistics (`DeletePlayerStatsOf`).

## Consequences

- API 1.55.0: `GET /players/{handle}/stats`. The game's own part of a report (`stats`) is for its page script, and its
  fields are not in the schema.
- A change to what `Summary` keeps covers only games read after it. Those read before keep what was kept of them.
- A study that reads an older game must know its older positions: what the rules note in a position today is not in
  one saved last year.
- The first start on a server with many finished games reads them all, slowly, behind everything else; a report
  fills up as it does.
