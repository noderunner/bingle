package state

// SeatDetail is one detail of a seat in a ruleset's view, under
// ext.view.seats["<seat>"].details: something about the seat that is not a
// number, which describes itself, so a client that has never heard of the game
// can show it (ADR 0172). Numbers are the seat's counters.
//
// Kind says what the value is, and the value is the member named after the
// kind. A client shows the kinds it knows and leaves out any other detail
// whole, so a new kind breaks no client.
type SeatDetail struct {
	// ID names the detail within the game, the same in every position.
	ID string `json:"id"`
	// Label is what the game calls the detail, in its own words.
	Label string `json:"label"`
	// Kind is "seat", "pieces" or "rows": which of the members below is the
	// value.
	Kind string `json:"kind"`
	// Seat is the value of a detail of kind "seat": another seat, which a
	// client shows as it shows that seat (its label, and its colors' key).
	Seat int `json:"seat,omitempty"`
	// Pieces is the value of a detail of kind "pieces": pieces that stand by
	// the seat and not on the board (a pool still to be placed, pieces it has
	// taken), each kind of piece with how many, in the order to show them.
	Pieces []DetailPieces `json:"pieces,omitempty"`
	// Rows is the value of a detail of kind "rows": lines in the game's own
	// words, in the order to show them, each perhaps marked done or not yet (a
	// checklist, such as what a seat has earned and what it may still earn).
	Rows []DetailRow `json:"rows,omitempty"`
}

// DetailPieces is one kind of piece in a detail of kind "pieces".
type DetailPieces struct {
	// Piece is a piece type of the game's definition.
	Piece string `json:"piece"`
	// Color is the color the pieces are: the seat's own, or another seat's
	// for pieces taken from it.
	Color string `json:"color"`
	// Count is how many there are, none included: a kind with none left is
	// still worth showing beside how many there are in all.
	Count int `json:"count"`
	// Of is how many there are in all, when that is worth saying ("4 of 6").
	Of int `json:"of,omitempty"`
}

// DetailRow is one line of a detail of kind "rows".
type DetailRow struct {
	// Text is the line, in the game's own words.
	Text string `json:"text"`
	// Done marks the line done (true) or not yet (false); a line without it
	// has no mark.
	Done *bool `json:"done,omitempty"`
	// Note says more about the line, for a client to show when asked (a hover
	// card, a screen reader).
	Note string `json:"note,omitempty"`
}

// The kinds of SeatDetail. SeatDetailKind is the first, "seat".
const (
	SeatDetailKind   = "seat"
	PiecesDetailKind = "pieces"
	RowsDetailKind   = "rows"
)
