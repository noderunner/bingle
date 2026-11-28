# 0165. MCP has rate limits of its own

Status: accepted (2026-11-28), for issue #379. Builds on [ADR 0071](0071-capabilities-modes-and-tokens.md) (capabilities and
per-class limits) and #376's table of each tool's REST twin (`internal/mcpserver/guard.go`).

## Context

REST counts three kinds of action per caller per minute, by class: chat lines (`chat`), games made (`create_game`)
and direct messages (`dm`), plus sign-ins (`login`) and chat translation (`translate`). MCP's tools call the session
layer directly, so none of that applied: an agent could make games and write chat lines without limit. Giving the
tools REST's own limits would have held an agent that makes games in bulk to the page's three games a minute for a
guest. The question was put to the maintainer, who chose a separate, configurable set of limits for MCP.

## Decision

- **Two limits of MCP's own**, the kinds of the REST limits its tools have a twin of: `mcp_create_game` (`create_game`
  and `import_game`) and `mcp_chat` (`send_chat`). `dm`, `login` and `translate` have no tool of their own to count.
  A tool's twin in `guard.go` says which: `auth.LimitOf` reads the REST route table's limit for the twin and maps it to
  its MCP kind. A twin that is limited with no MCP kind refuses the call, and a test fails for it.
- **The same limiter, the same key, apart.** They are rows of the same `cap_limits` table, per class and per minute,
  counted by the one `Caps` limiter under their own names, so MCP's calls take nothing from REST's count and REST's
  take nothing from MCP's. A caller is keyed as REST keys it: the principal's ID (an account, a token of it, a guest
  key), and an anonymous caller by its address (the transport policy's `PeerIP`, carried into the call's context by
  the resolver's middleware). The administrator group is not limited, as over REST.
- **Configuration is REST's:** the capabilities file (`BINGLE_CAPS_FILE`), read by a fresh database, then the
  database, changed with `bingle caps reset`, shown on `/admin`. There is no new environment variable: a second place
  to set the same kind of thing would be the wrong saving ([ADR 0071](0071-capabilities-modes-and-tokens.md) kept the file for this). A database made before these limits
  gains their rows the next start, as a new capability does, and keeps any it has. A file that does not name them (one
  written before this) gets the defaults below, so that an old file never leaves MCP unlimited; a limit of 0 turns one
  off.
- **Defaults**, per class and per minute: guest 30 games and 30 chat lines, user 120 games and 60 chat lines. They are ten
  times the page's for a guest and twelve times for an account at games: enough for an agent that plays and makes
  games in bulk (a game a few seconds is far under it), and finite, so that a runaway loop is held after a minute's
  work. They are a first choice and the operator's to change.
- **A refusal** is an error result like MCP's other refusals, with `{error, status: 429, limit, per_minute,
  retry_after_seconds}` in its structured content, and in words: `auth: slow down: over 30 a minute of
  mcp_create_game; try again in 12s`. It is made in the guard, at the front door: `Legal`, `Apply` and the session
  layer know nothing of it.
- **Evading it.** An anonymous MCP caller never gets a guest of its own (only a page's request makes one, and
  `POST /api/guest` is limited per address), so it shares one count per address and cannot dodge by changing a header.
  A caller with guest keys has a count each, as over REST, and making keys is limited per address. Behind a proxy
  the address is the real one only with `BINGLE_TRUST_PROXY`, as for every other limit. The two doors' limits add up,
  not share: a caller that uses both has both.

## Consequences

The tests' capability files set the new limits high, like the others. The admin page lists the two new rows without a
change. The batch limits of [ADR 0161](0161-limits-on-batch-jobs.md) are their own and unchanged.
