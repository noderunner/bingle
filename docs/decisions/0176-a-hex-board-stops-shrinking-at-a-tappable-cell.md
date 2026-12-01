# 0176. A hex board stops shrinking at a cell that can be tapped

Status: accepted (2026-11-30). It makes an exception to [ADR 0092](0092-a-game-page-that-fits-the-screen.md), whose
board shrinks to fit.

## Context

Hex gained boards of 15, 17 and 19 (#453). A board is drawn to fit its room, so the more cells it has, the smaller
each is: on a phone 360px wide a cell of 19×19 was 12px wide and its coordinates 2px high. WCAG 2.5.8 asks 24px of a
target. Other hex boards were already near that.

## Decision

- **On the game page a cell of a hex board is never drawn narrower than 24 CSS pixels.** Where the whole board does
  not fit at that size, it **scrolls in its own box**, both ways. The page itself still does not scroll, and the cards
  stay where ADR 0092 puts them. The fitted layout gives the box the room the board needs where the page has it.
- It opens on the board's middle, and keeps the player's place when a move redraws the page.
- **Coordinates** are 13 units of the picture, as on other boards, and grow where that would draw them under 9px.
- It applies to every hex board, not to Hex alone. Free boards (Hive) are fitted to their tiles. Square and point
  boards, Go 19×19 among them, are as before.
- Pictures of a board (the list, the setup page, the tour) are always whole.

Pinch zoom, which the map of one private game has, was not chosen: it takes the page's touch scrolling over, and a
player has to learn where it leaves them. Scrolling is the browser's own.

## Consequences

A player on a small screen does not see the whole of a large board at once, and may have to scroll to see an
opponent's move. On a phone 360px wide that is Hex 11×11 and larger, Havannah and Blooms of 8 or more a side,
Tumbleweed of 8 or more a side and Meridians of 7: the usual sizes of Hex, Havannah and Tumbleweed among them. At
412px it is Hex 11×11 and larger, Havannah 10, Blooms 10 and Tumbleweed 11.
