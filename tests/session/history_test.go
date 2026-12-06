package session_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"testing"

	"github.com/noderunner/bingle/internal/session"
)

// A game that narrates each move in its position's events, and keeps no log of
// them, has its whole story told (ADR 0103), not only what the latest move did.
func TestHistory_EventsOfEveryMoveAreTold(t *testing.T) {
	m, _ := newLoggedManager(t, slog.LevelInfo, session.DebugOptions{})
	ctx := context.Background()
	room := play(t, m, "courtfall", 6)

	hist, err := m.History(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) < 2 {
		t.Fatalf("the story of six moves has %d entries: %+v", len(hist), hist)
	}
	for i, e := range hist {
		if len(e.Lines) == 0 || e.Seat < 1 || e.Seat > 2 {
			t.Errorf("entry %d is empty or by no seat: %+v", i, e)
		}
		if i > 0 && (e.Ply < hist[i-1].Ply || e.Ply == hist[i-1].Ply && e.Seat == hist[i-1].Seat) {
			t.Errorf("entry %d is out of order or not joined to its move: %+v after %+v", i, e, hist[i-1])
		}
	}

	snap, err := m.GetState(ctx, room, nil)
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Ext struct {
			Events []string `json:"events"`
		} `json:"ext"`
	}
	if err := json.Unmarshal([]byte(snap.State), &st); err != nil {
		t.Fatal(err)
	}
	last := hist[len(hist)-1]
	if len(st.Ext.Events) == 0 || len(last.Lines) < len(st.Ext.Events) || !slices.Equal(last.Lines[len(last.Lines)-len(st.Ext.Events):], st.Ext.Events) {
		t.Errorf("the story ends %q, the position narrates %q", last.Lines, st.Ext.Events)
	}
}
