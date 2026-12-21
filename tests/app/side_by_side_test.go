package app_test

import (
	"strings"
	"sync"
	"testing"
)

// The tests of this package run side by side. Each has a server and a database
// of its own, and nearly all of their time is spent waiting: for a page, for an
// answer, for a timer. The helpers a test gets its server and its browser from
// (newTestConfig, chromedpContext) call sideBySide, so a test takes part without
// having to remember, and a new one does too.

// placed holds the tests that have been told how to run: side by side with the
// others, or alone.
var placed sync.Map // *testing.T → true

// sideBySide lets the test run at the same time as the others. A subtest runs
// as part of its parent, so it changes nothing there: a test that builds its
// servers in subtests only calls this itself.
func sideBySide(t *testing.T) {
	t.Helper()
	if strings.Contains(t.Name(), "/") {
		return
	}
	if _, told := placed.LoadOrStore(t, true); !told {
		t.Parallel()
	}
}

// alone keeps the test to itself: nothing else runs while it does. It is for a
// test that changes the whole process (its environment, the CPUs its bots
// share), and comes before the test's server or browser.
func alone(t *testing.T) {
	t.Helper()
	if _, told := placed.LoadOrStore(t, true); told {
		t.Fatal("alone comes first: the test has its server or its browser already")
	}
}
