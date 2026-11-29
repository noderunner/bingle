package zone

import (
	"errors"
	"testing"
	"time"
)

func TestLoad_NamesAndWhatIsNotOne(t *testing.T) {
	for _, name := range []string{"Europe/Paris", "America/Argentina/Buenos_Aires", "Australia/Sydney", "UTC", "Etc/GMT+5", "America/Port-au-Prince"} {
		if _, err := Load(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "Local", "Mars/Olympus_Mons", "../../etc/passwd", "/etc/localtime", "Europe\\Paris", "Europe/../Paris",
		"Europe//Paris", "Europe/", "europe paris", "Europe/Paris\n", "<script>", "Europe/Paris%00", string(make([]byte, 100))} {
		if _, err := Load(name); !errors.Is(err, ErrNotAZone) {
			t.Errorf("%q should not be a zone: %v", name, err)
		}
	}
	if Or("nowhere") != time.UTC || Or("") != time.UTC || Or("Asia/Tokyo").String() != "Asia/Tokyo" {
		t.Error("Or")
	}
}

func TestLabel_AShortNameOrAnOffset(t *testing.T) {
	winter := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	summer := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		zone string
		at   time.Time
		want string
	}{
		{"Europe/Paris", winter, "CET"},
		{"Europe/Paris", summer, "CEST"},
		{"America/New_York", winter, "EST"},
		{"UTC", winter, "UTC"},
		{"Asia/Dubai", winter, "UTC+4"},
		{"Asia/Kathmandu", winter, "UTC+5:45"},
		{"America/Sao_Paulo", winter, "UTC-3"},
	} {
		if got := Label(c.at, Or(c.zone)); got != c.want {
			t.Errorf("%s at %s: %q, want %q", c.zone, c.at, got, c.want)
		}
	}
	if Label(winter, nil) != "UTC" {
		t.Error("nil is UTC")
	}
}

// A wall time across the clock changes, north and south: the hour the clocks skip is read with the
// offset before it, and the hour they repeat is its first time.
func TestWall_AcrossClockChanges(t *testing.T) {
	for _, c := range []struct {
		zone, wall, want string
	}{
		// Paris, an ordinary day in winter and in summer.
		{"Europe/Paris", "2026-01-10T18:00", "2026-01-10T17:00:00Z"},
		{"Europe/Paris", "2026-07-10T18:00", "2026-07-10T16:00:00Z"},
		// Paris goes forward at 02:00 on 29 March 2026: 02:30 never happens, and is 03:30 summer time.
		{"Europe/Paris", "2026-03-29T01:30", "2026-03-29T00:30:00Z"},
		{"Europe/Paris", "2026-03-29T02:30", "2026-03-29T01:30:00Z"},
		{"Europe/Paris", "2026-03-29T03:30", "2026-03-29T01:30:00Z"},
		// Paris goes back at 03:00 on 25 October 2026: 02:30 happens twice, and is the first.
		{"Europe/Paris", "2026-10-25T02:30", "2026-10-25T00:30:00Z"},
		{"Europe/Paris", "2026-10-25T03:30", "2026-10-25T02:30:00Z"},
		// Sydney goes back at 03:00 on 5 April 2026 (02:30 twice: the first, still summer time) and
		// forward at 02:00 on 4 October 2026 (02:30 never: 03:30 summer time).
		{"Australia/Sydney", "2026-04-05T02:30", "2026-04-04T15:30:00Z"},
		{"Australia/Sydney", "2026-04-05T03:30", "2026-04-04T17:30:00Z"},
		{"Australia/Sydney", "2026-10-04T02:30", "2026-10-03T16:30:00Z"},
		{"Australia/Sydney", "2026-10-04T03:30", "2026-10-03T16:30:00Z"},
		// With seconds, as a field may send them.
		{"Asia/Tokyo", "2026-05-01T09:00:00", "2026-05-01T00:00:00Z"},
	} {
		got, err := Wall(c.wall, Or(c.zone))
		if err != nil {
			t.Fatalf("%s %s: %v", c.zone, c.wall, err)
		}
		if s := got.UTC().Format(time.RFC3339); s != c.want {
			t.Errorf("%s %s: %s, want %s", c.zone, c.wall, s, c.want)
		}
	}
	for _, bad := range []string{"", "tomorrow", "2026-03-29", "2026-03-29T02:30Z", "2026-03-29T02:30+01:00", "2026-13-01T00:00"} {
		if _, err := Wall(bad, time.UTC); err == nil {
			t.Errorf("%q is not a wall time", bad)
		}
	}
}
