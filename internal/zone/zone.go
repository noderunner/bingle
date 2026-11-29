// Package zone is a player's time zone (ADR 0171): checking a zone's name, which comes from a
// browser or a client and is not to be trusted, saying which zone a time is told in, and reading a
// wall time typed in a zone as the moment it means.
package zone

import (
	"errors"
	"fmt"
	"strings"
	"time"

	// The zones are the binary's own, so that a static build does not depend on its host's.
	_ "time/tzdata"
)

// ErrNotAZone is the answer to a name that is not a time zone's.
var ErrNotAZone = errors.New("not a time zone")

// maxName bounds a zone's name: the longest IANA name is about thirty characters.
const maxName = 64

// Load returns the zone called name, an IANA name such as "Europe/Paris", or ErrNotAZone. The name
// is checked for the form of one before the zone is looked up, since a lookup can read a file: no
// "..", no leading "/", nothing but letters, digits and "/_-+", and neither "" nor "Local".
func Load(name string) (*time.Location, error) {
	if !wellFormed(name) {
		return nil, ErrNotAZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrNotAZone
	}
	return loc, nil
}

// Valid says name is a time zone's.
func Valid(name string) bool {
	_, err := Load(name)
	return err == nil
}

func wellFormed(name string) bool {
	if name == "" || len(name) > maxName || name == "Local" || strings.Contains(name, "..") || strings.Contains(name, "//") {
		return false
	}
	if !isLetter(name[0]) || strings.HasSuffix(name, "/") {
		return false
	}
	for _, c := range name {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '/', c == '_', c == '-', c == '+':
		default:
			return false
		}
	}
	return true
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// Or is the zone called name, or UTC when name is not one ("" included).
func Or(name string) *time.Location {
	if loc, err := Load(name); err == nil {
		return loc
	}
	return time.UTC
}

// Label is what a time in loc says of its zone: its short name ("CET", "EST", "UTC") where the
// zone has one, else its offset from UTC ("UTC+3", "UTC+5:30", "UTC-3"). A nil loc is UTC.
func Label(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	name, off := t.In(loc).Zone()
	if name != "" && (name[0] >= 'A' && name[0] <= 'Z') {
		return name
	}
	if off == 0 {
		return "UTC"
	}
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	h, m := off/3600, off%3600/60
	if m == 0 {
		return fmt.Sprintf("UTC%s%d", sign, h)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, h, m)
}

// wallForms are the forms a wall time is typed in: a datetime-local field's value.
var wallForms = []string{"2006-01-02T15:04", "2006-01-02T15:04:05"}

// Wall reads a wall time typed with no zone ("2026-03-29T02:30") as the moment it is in loc. Where a
// clock change makes a wall time ambiguous, it is read as RFC 5545 reads a calendar's local time: a
// time that happens twice, when the clocks go back, is the first of the two (the one still in summer
// time); a time that never happens, in the hour the clocks skip going forward, is read with the
// offset in force before the change, so it falls as far after the change as the time typed is after
// the hour skipped (02:30 in Paris on the last Sunday of March is 03:30 summer time, 01:30 UTC).
func Wall(value string, loc *time.Location) (time.Time, error) {
	var w time.Time
	var err error
	for _, f := range wallForms {
		if w, err = time.ParseInLocation(f, value, time.UTC); err == nil {
			break
		}
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("not a wall time: want YYYY-MM-DDTHH:MM")
	}
	return wallIn(w, loc), nil
}

// wallIn is the moment the wall time w (its fields, read in UTC) is in loc.
func wallIn(w time.Time, loc *time.Location) time.Time {
	// A clock change is never closer than days to another, so the offsets a day and a half either
	// side of the wall time are those that can apply to it.
	_, before := w.Add(-36 * time.Hour).In(loc).Zone()
	_, after := w.Add(36 * time.Hour).In(loc).Zone()
	shows := func(t time.Time) bool {
		l := t.In(loc)
		y, mo, d := l.Date()
		wy, wmo, wd := w.Date()
		return y == wy && mo == wmo && d == wd && l.Hour() == w.Hour() && l.Minute() == w.Minute() && l.Second() == w.Second()
	}
	early := w.Add(-time.Duration(before) * time.Second)
	late := w.Add(-time.Duration(after) * time.Second)
	if early.After(late) {
		early, late = late, early
	}
	switch {
	case shows(early):
		return early
	case shows(late):
		return late
	}
	// The hour skipped: the offset in force before the change.
	return w.Add(-time.Duration(before) * time.Second)
}
