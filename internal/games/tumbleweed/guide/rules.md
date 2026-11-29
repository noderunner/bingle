# Tumbleweed

Mike Zapawa's game of stacks that see one another (2020), played here with the designer's leave, as
[Little Golem](https://docs.littlegolem.net/games/tumbleweed/) plays it. Red and White place stacks of
their colour on a hexagon of hexes. A stack is as high as the stacks of yours that see its hex, and it
takes any lower stack it lands on. When neither player will place again, the one who holds more of the
board wins.

## The board

A hexagon of hexes, eight to a side (six and eleven are variants). A **neutral** stack, two high, stands
on the middle hex. It belongs to nobody, blocks sight like any stack, and can be taken.

## Seeing

A stack **sees** a hex along each of the six straight lines from it, up to the first stack on the line:
any stack, of any colour, blocks the line beyond it. A hex is seen by at most six stacks, one along each
line.

## The opening

Red places two stacks one high on any two empty hexes: first a Red one, then a White one. White then
either plays on as White, or **swaps**: the players exchange colours, and the opener plays on as White.
So Red's opening should leave neither side better off.

## A turn

Place a stack of your colour on a hex that **at least one of your stacks sees**. It is **as high as the
number of your stacks that see that hex**. It may go on an empty hex, or replace a **lower** stack:

- an opponent's stack: you capture it;
- your own: you reinforce it;
- the neutral stack: a stack of three or more takes it.

The number on a stack is its height. Instead of placing, you may **pass**.

## The end

Two passes in a row end the game. Each player scores the hexes they occupy, and the empty hexes that
more of their stacks see than the opponent's (a hex both see as much scores for nobody). The higher
score wins, and an equal score is a draw. The board shows the score as it stands, and tints each empty
hex with the colour it would score for.

## Notation

A stack is its hex and its height: `e5=3`. The opening is two stacks one high, Red's first: `e5=1;
k9=1`. A turn passed is `pass`, and White's swap `swap`.
