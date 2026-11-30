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
	// Kind is "seat", the only kind so far: the value is a seat, which a
	// client shows as it shows that seat (its label, and its colors' key).
	Kind string `json:"kind"`
	// Seat is the value of a detail of kind "seat".
	Seat int `json:"seat,omitempty"`
}

// SeatDetailKind is the one kind of SeatDetail so far.
const SeatDetailKind = "seat"
