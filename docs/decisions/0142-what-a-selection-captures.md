# 0142. What a selection captures is worked out by applying it to a copy

Status: accepted (2026-11-22), for issue #269.

## Context

A client wants to show which pieces a selection would take off the board while the move waits for its confirming
click (bingle-3d makes them see-through). A selection names only where a piece goes: a draughts chain gives its
landings, a Go stone or a Pente placement its point, a Fist jump its landings and a word per leg. The pieces it takes
follow from the rules, which a client must not re-derive (ADR 0124). The engine already works them out when a move
is played (`MoveResult.Captures`), but a played move sent only `captured`, the first of them.

## Decision

- **Each legal selection carries `captures`**, the positions whose pieces it takes off the board, in the
  selections query, simulate's `legal_moves` and MCP's `list_selections` and `simulate` (API 1.10.0). Absent for none.
- **It is worked out by applying the selection to a copy** (`state.SelectionCaptures`), so it says exactly what
  playing it would: end-of-turn captures and Go rulesets included, with nothing to keep in step. It costs one apply
  per option, on the listings a person's client asks for, not on bots' searches.
- **It is left out where applying would tell the seat too much**: in a game with secrets (a ruleset that only
  attaches a view says it hides nothing, `state.Open`), and for a selection that rolls, draws or turns up a card
  (`CanTakeBack`). That keeps ADR 0114's rule that a query never shows a roll early.
- **A conversion is not a capture**: Fist's ace and Reversi's flips leave a piece where it was, in another color,
  so they are not in `captures`. A field for them can follow.
- **A played move carries `captures` too**, beside `captured` (still the first, for the clients that read it),
  kept in `moves.captures`; a row from before has its `captured` alone. A move of several selections lists all of
  theirs.

## Amended 2026-11-29: the position after a whole move

The same test now decides a second field. The selections query sends `state`, the position after the selections made,
when they are `complete` too (API 1.37.0), as the seat that made them sees it, where the game hides nothing
(`state.Open`) and the selection that ends the impulse is one the seat could take back (`CanTakeBack`: no roll, no
draw, no card turned up). It is the result `NextSelections` already holds from applying that selection, with the
end-of-turn effects in it, so nothing is applied twice; it is absent in a game with secrets and after a selection
that rolls or draws, as before. Grand Dice Chess says `Open` but its last selection of a turn throws the next seat's
dice, which `CanTakeBack` refuses, so a complete turn gets no position there. The page reads its confirm preview from
this instead of asking `simulate` and guessing from the notation; a game with secrets no longer previews, which is the
price of the rule. Tumbleweed, Fendo, Meridians and Mycelium, which only attach a view, say `Open` and so also get
`captures`. A pack (ADR 0147) bridges neither interface, so it always gets the position: a pack's game has no chance.
A ruleset in which no selection takes or turns over a piece (Fendo) says so (`state.TakesNothing`), so that
`captures` does not apply each of its many options to look: that was a search of its own for every query.
