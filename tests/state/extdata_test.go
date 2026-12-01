// Tests of reading a ruleset's data from a position.

package state_test

import (
	"encoding/json"
	"testing"

	"github.com/noderunner/bingle/internal/engine/state"
)

type extFixture struct {
	Turn int `json:"turn"`
}

func (f *extFixture) CloneExt() any { c := *f; return &c }

type otherExt struct{ extFixture }

func TestExtData(t *testing.T) {
	st := state.NewBoardState()

	set := &extFixture{Turn: 1}
	st.SetExt(set)
	if d, err := state.ExtData[extFixture](st, "toy"); err != nil || d != set {
		t.Errorf("typed data: %v, %v", d, err)
	}

	doc := json.RawMessage(`{"turn":2}`)
	st.SetExt(doc)
	a, err := state.ExtData[extFixture](st, "toy")
	if err != nil || a.Turn != 2 {
		t.Fatalf("document data: %v, %v", a, err)
	}
	if b, _ := state.ExtData[extFixture](st, "toy"); a == b {
		t.Error("a document's data was kept between calls")
	}
	if _, kept := st.Ext().(json.RawMessage); !kept {
		t.Errorf("the position's payload became %T", st.Ext())
	}

	for _, c := range []struct {
		ext  any
		want string
	}{
		{nil, "toy: position has no game payload"},
		{json.RawMessage(`[1]`), "toy: bad position payload: json: cannot unmarshal array into Go value of type state_test.extFixture"},
		{&otherExt{}, "toy: position payload has type *state_test.otherExt"},
	} {
		st.SetExt(c.ext)
		if d, err := state.ExtData[extFixture](st, "toy"); err == nil || err.Error() != c.want || d != nil {
			t.Errorf("ext %v: %v, %v; want %q", c.ext, d, err, c.want)
		}
	}
}
