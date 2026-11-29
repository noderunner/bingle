# Grand Dice Chess

*Designed by Vadrya Pokshtya (2022), and played here with the designer's permission.*

Chess with dice, on a board big enough for them. Each side has four kings, and four dice a turn decide which of
your pieces may move. There is no check: you win by taking all four of the other side's kings.

## The board and the armies

The board is 12×12, files `a` to `l` and ranks `1` to `12`. Each side has **4 kings, 4 queens, 8 rooks, 8
bishops, 8 knights and 24 pawns**, and fills its six nearest ranks. White's, from its own edge:

| Ranks | Pieces |
|---|---|
| 1 and 4 | rooks on a, d, i and l; queens on e and h |
| 2 and 3 | knights on a, b, k and l; bishops on c, d, i and j; kings on f and g |
| 5 and 6 | pawns on every file |

Black's army is the mirror image on ranks 12 to 7, so the two walls of pawns touch from the first move.

## A turn

White moves first. Each turn starts with **four dice**, and each die names a kind of piece:

| Die | 1 | 2 | 3 | 4 | 5 | 6 |
|---|---|---|---|---|---|---|
| Piece | pawn | knight | bishop | rook | queen | king |

For each die you may move one piece of that kind. The moves are made **one after another, in the order you
choose**, and each sees the board the one before it left. Two dice of the same kind may move the same piece twice,
or two different pieces.

You may leave any die unused and **end the turn**, with one exception: **a pawn's die must be used while one of your
pawns can move**. A die with no move to make is simply lost. The turn ends by itself when every die is used or none
of those left has a move.

## Moving and capturing

Pieces move and capture as in chess, with these differences:

- A pawn **never moves two squares**, even from where it starts, so there is no *en passant*.
- A pawn that reaches the far rank becomes a **queen, rook, bishop or knight**, never a king. If a die of its new kind
  is still unused, it may move again as that piece.
- There is **no castling, no check and no checkmate**. A king may move where it can be taken, and is taken like any
  other piece.

## The end

You win the moment you take the **last of the other side's four kings**, whatever dice you have left.

The game is drawn after **20 moves in a row**, White's and Black's turns counted together, in which no piece was
captured and no pawn moved.

## Notation

A move of a piece is its letter (none for a pawn), the square it leaves, `-` or `x` for a capture, and the square
it reaches: `f6-f7`, `Nb2-c4`, `Rd1xd7`. A promotion names the new piece: `g11-g12=Q`. A turn is its moves joined
by `;`, and `done` ends it with the dice left unused: `f6-f7; Nb2-c4; done`.
