package session_test

import (
	"errors"
	"testing"

	"github.com/noderunner/bingle/internal/session"
)

// A real-time tournament's start can be given as a wall time and a zone (ADR 0171), and the start
// is the moment it is there, across a clock change too; a name that is not a zone is refused.
func TestRealTimeTournament_AStartTypedInAZone(t *testing.T) {
	w := newRatedWorld(t)
	org := w.account("org")
	for _, c := range []struct{ zone, wall, want string }{
		{"Europe/Paris", "2026-03-29T02:30", "2026-03-29T01:30:00Z"},
		{"Australia/Sydney", "2026-04-05T02:30", "2026-04-04T15:30:00Z"},
		{"America/New_York", "2026-07-04T20:00", "2026-07-05T00:00:00Z"},
	} {
		s := w.realTimeSettings("swiss", 1)
		s.StartsAt, s.Zone, s.LocalStartsAt = "", c.zone, c.wall
		made, err := w.m.CreateTournament(org.ctx, s)
		if err != nil {
			t.Fatalf("%s in %s: %v", c.wall, c.zone, err)
		}
		if made.StartsAt != c.want {
			t.Errorf("%s in %s: %s, want %s", c.wall, c.zone, made.StartsAt, c.want)
		}
	}
	for name, change := range map[string]func(*session.TournamentSettings){
		"not a zone": func(s *session.TournamentSettings) {
			s.StartsAt, s.Zone, s.LocalStartsAt = "", "Mars/Olympus_Mons", "2026-03-29T02:30"
		},
		"a path": func(s *session.TournamentSettings) {
			s.StartsAt, s.Zone, s.LocalStartsAt = "", "../../etc/localtime", "2026-03-29T02:30"
		},
		"both ways": func(s *session.TournamentSettings) { s.Zone, s.LocalStartsAt = "Europe/Paris", "2026-03-29T02:30" },
		"no time":   func(s *session.TournamentSettings) { s.StartsAt, s.Zone = "", "Europe/Paris" },
	} {
		s := w.realTimeSettings("swiss", 1)
		change(&s)
		if _, err := w.m.CreateTournament(org.ctx, s); !errors.Is(err, session.ErrInvalidTournament) {
			t.Errorf("%s: %v, want ErrInvalidTournament", name, err)
		}
	}
}
