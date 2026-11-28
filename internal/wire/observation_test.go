package wire

import (
	"encoding/json"
	"testing"

	"github.com/noderunner/bingle/internal/session"
)

func TestObservationFromSession(t *testing.T) {
	seat := 2
	o := session.Observation{RoomCode: "ABCD", Seat: 1, ImpulseSeat: &seat, State: []byte(`{"a":1}`), MoveTimeLimit: 30}
	b, err := json.Marshal(ObservationFromSession(o))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["room_code"] != "ABCD" || m["impulse_seat"] != 2.0 || m["move_time_seconds"] != 30.0 || m["last_move"] != nil {
		t.Fatalf("unexpected observation: %s", b)
	}
	if _, ok := m["state"].(map[string]any); !ok {
		t.Fatalf("state is not sent as JSON: %s", b)
	}
}
