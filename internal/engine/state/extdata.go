package state

import (
	"encoding/json"
	"fmt"
)

// ExtData reads a ruleset's data of type T from st: the *T the ruleset stored with SetExt, or the
// JSON of a position read from a document, decoded on every call and never kept on the shared
// position. A ruleset whose redacted positions hold another type looks for that first. game starts
// an error's text.
func ExtData[T any](st *BoardState, game string) (*T, error) {
	switch v := st.Ext().(type) {
	case *T:
		return v, nil
	case json.RawMessage:
		d := new(T)
		if err := json.Unmarshal(v, d); err != nil {
			return nil, fmt.Errorf("%s: bad position payload: %w", game, err)
		}
		return d, nil
	case nil:
		return nil, fmt.Errorf("%s: position has no game payload", game)
	default:
		return nil, fmt.Errorf("%s: position payload has type %T", game, v)
	}
}
