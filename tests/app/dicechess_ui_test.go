package app_test

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

// gdcPieces is a start position for Grand Dice Chess: pieces as "wNb1", by
// square.
func gdcPieces(pieces ...string) map[string]any {
	kinds := map[byte]string{'K': "king", 'Q': "queen", 'R': "rook", 'B': "bishop", 'N': "knight", 'P': "pawn"}
	out := map[string]any{}
	for _, p := range pieces {
		color := map[byte]string{'w': "white", 'b': "black"}[p[0]]
		out[p[2:]] = []any{map[string]any{"piece": kinds[p[1]], "color": color}}
	}
	return out
}

// Grand Dice Chess's turn in the page: the dice are shown with the piece
// each moves, a piece moved for one marks that die used, and End turn leaves
// the others unused and sends the move. Each click waits on what only that
// click brings about.
func TestWebGrandDiceChess_ATurnWithTheDice(t *testing.T) {
	baseURL := newRESTTestServer(t)
	start := map[string]any{"v": 2,
		"cells": gdcPieces("wNb1", "wRa1", "wKf1", "bKl12", "bRk12", "bPl8"),
		"ext":   map[string]any{"turn": 1, "rng": 7, "dice": []any{map[string]any{"value": 2}, map[string]any{"value": 4}, map[string]any{"value": 4}, map[string]any{"value": 6}}},
	}
	var created struct {
		RoomCode string `json:"room_code"`
	}
	body := map[string]any{"game_def_id": "grand-dice-chess", "player_name": "Alice", "opponent": "random", "start_state": start, "start_seat": 1}
	if code := doJSON(t, "POST", baseURL+"/api/games", body, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	ctx, cancel := newChromedpContext(t, 120*time.Second)
	defer cancel()
	var mu sync.Mutex
	var jsErrors []string
	collectJSErrors(ctx, &mu, &jsErrors)
	openGameAs(t, ctx, baseURL, created.RoomCode, "grand-dice-chess", "Alice")

	used := `document.querySelectorAll('#dice .dice-face[data-used="1"]').length`
	waitJS(t, ctx, "144 squares", `document.querySelectorAll('#board .cell').length === 144`, 15*time.Second)
	waitJS(t, ctx, "White's four dice, none used", `document.querySelector('#impulse-card.acting') && [...document.querySelectorAll('#dice .dice-face')].map((d) => d.dataset.value).join() === '2,4,4,6' && `+used+` === 0`, 10*time.Second)
	waitJS(t, ctx, "each die names its piece", `document.querySelector('#dice .dice-face[data-value="2"]').getAttribute('aria-label') === '2: Knight'`, 5*time.Second)
	// The piece beside each die is drawn large enough to tell apart at a glance.
	waitJS(t, ctx, "each die's piece is 66 pixels", `[...document.querySelectorAll('#dice .dice-face svg')].every((s) => Math.round(s.getBoundingClientRect().width) === 66)`, 5*time.Second)

	// The knight, then c3: the knight's squares are offered only once it is
	// chosen, and the 2 is used only once it has moved.
	clickCellUntil(t, ctx, "b1", `document.querySelector('#board .cell[data-position="c3"].clickable') !== null`, 10*time.Second)
	knightOnC3 := `(function () { var p = document.querySelector('#board .cell[data-position="c3"] .piece'); return p && /knight/.test(p.getAttribute('class') + ' ' + (p.getAttribute('data-piece') || '')); })()`
	clickCellUntil(t, ctx, "c3", knightOnC3+` && `+used+` === 1 && document.querySelector('#dice .dice-face[data-value="2"]').dataset.used === '1'`, 10*time.Second)
	if n := twSeq(t, baseURL, created.RoomCode); n != 0 {
		t.Fatalf("the knight's move was sent before the turn ended: %d selections", n)
	}

	// End turn: the rooks' and the king's dice stay unused, and the move goes.
	waitJS(t, ctx, "End turn", `(document.getElementById('action-done') || {}).textContent === 'End turn'`, 10*time.Second)
	clickSel(t, ctx, "#action-done")
	deadline := time.Now().Add(15 * time.Second)
	for twSeq(t, baseURL, created.RoomCode) < 2 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	var moves []struct {
		Seat     int    `json:"seat"`
		Notation string `json:"notation"`
	}
	if code := doJSON(t, "GET", baseURL+"/api/games/"+created.RoomCode+"/moves", nil, &moves); code != 200 || len(moves) == 0 {
		t.Fatalf("moves: %d, %d", code, len(moves))
	}
	if moves[0].Seat != 1 || moves[0].Notation != "Nb1-c3; done" {
		t.Errorf("White's move is %d %q", moves[0].Seat, moves[0].Notation)
	}
	// The history keeps each position's dice: White's at the start, Black's
	// after White's move, and never the generator.
	for ply, want := range map[int]int{0: 1, 1: 2} {
		var snap struct {
			State struct {
				Ext struct {
					RNG  uint64 `json:"rng"`
					View struct {
						ImpulseSeat int `json:"impulse_seat"`
						Dice        []struct {
							Value int  `json:"value"`
							Used  bool `json:"used"`
						} `json:"dice"`
					} `json:"view"`
				} `json:"ext"`
			} `json:"state"`
		}
		if code := doJSON(t, "GET", baseURL+"/api/games/"+created.RoomCode+"/state?at_ply="+strconv.Itoa(ply), nil, &snap); code != 200 {
			t.Fatalf("state at ply %d: %d", ply, code)
		}
		ext := snap.State.Ext
		if ext.RNG != 0 || ext.View.ImpulseSeat != want || len(ext.View.Dice) != 4 {
			t.Errorf("at ply %d: generator %d, seat %d, %d dice", ply, ext.RNG, ext.View.ImpulseSeat, len(ext.View.Dice))
		}
		if ply == 0 && (ext.View.Dice[0].Value != 2 || ext.View.Dice[3].Value != 6) {
			t.Errorf("the start's dice are %+v", ext.View.Dice)
		}
	}
	// The bot plays Black's turn, and White has four new dice.
	waitJS(t, ctx, "White's next turn", `document.querySelector('#impulse-card.acting') && document.querySelectorAll('#dice .dice-face').length === 4 && `+used+` === 0`, 20*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(jsErrors) > 0 {
		t.Errorf("uncaught JS exceptions: %v", jsErrors)
	}
}
