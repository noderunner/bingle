package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestSelectionsAreWrittenOnceEachAndAlike(t *testing.T) {
	file := func() (Played, string) {
		// Courtfall's rules roll dice and a patience is dealt: both start anew each game.
		played, err := play([]string{"tak-3x3", "chess-crazyhouse", "courtfall", "solitaire"}, 3, 40, 1)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := write(&b, played); err != nil {
			t.Fatal(err)
		}
		return played, b.String()
	}
	played, text := file()
	if _, again := file(); again != text {
		t.Error("the same seed wrote two different files")
	}
	var back Played
	if err := json.Unmarshal([]byte(text), &back); err != nil {
		t.Fatalf("the file does not read: %v", err)
	}
	if !reflect.DeepEqual(back, played) {
		t.Errorf("read back as %+v, written from %+v", back, played)
	}

	tak := played.Games["tak-3x3"]
	if want := []string{"cap", "flat", "wall"}; !slices.Equal(tak.Pieces, want) {
		t.Errorf("Tak's pieces are %v, want %v", tak.Pieces, want)
	}
	placed := 0
	for _, o := range tak.Selections {
		if o.To && !o.From && o.Piece == "flat" {
			placed++
		}
	}
	if placed != 1 {
		t.Errorf("a flat stone put down is written %d times, want once whatever its square", placed)
	}
}

func TestAGameIsNamedWithItsOptions(t *testing.T) {
	played, err := play([]string{`courtfall={"standard-arena":true}`}, 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := played.Games["courtfall-1.0.0~arena"]; !ok || len(played.Games) != 1 {
		t.Errorf("played %v, want the game made with the option", played.Games)
	}
	for _, arg := range []string{"no-such-game", "courtfall={", `courtfall={"no-such-option":true}`} {
		if _, err := play([]string{arg}, 1, 1, 1); err == nil {
			t.Errorf("%q was taken for a game", arg)
		}
	}
}
