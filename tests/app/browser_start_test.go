package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBrowserStart_ASlowStartSpendsNoneOfTheTestsTimeout holds the browser back for
// longer than the test's whole timeout (a wrapper script that sleeps, then runs the real
// browser, in the way $BINGLE_BROWSER names one). The timeout begins once the browser
// is up (#396), so the test still has its time; started under the timeout, it ran out
// of it while Chrome was starting.
func TestBrowserStart_ASlowStartSpendsNoneOfTheTestsTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("browser tests are skipped with -short")
	}
	real := findBrowser()
	if real == "" {
		t.Skip("no Chrome or Chromium found on $PATH (set BINGLE_BROWSER to its path): skipping the browser tests")
	}
	const delay, timeout = 3 * time.Second, 2 * time.Second
	skipOtherShards(t)
	alone(t) // it names its own browser in the environment

	wrapper := filepath.Join(t.TempDir(), "slow-browser")
	script := fmt.Sprintf("#!/bin/sh\nsleep %d\nexec %q \"$@\"\n", int(delay/time.Second), real)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatalf("writing the wrapper script: %v", err)
	}
	t.Setenv("BINGLE_BROWSER", wrapper)

	began := time.Now()
	ctx, cancel := newChromedpContext(t, timeout)
	defer cancel()
	if took := time.Since(began); took < delay {
		t.Fatalf("the browser was up after %v, before its %v delay: the wrapper did not run", took, delay)
	}
	if got := evalInt(t, ctx, "1 + 1"); got != 2 {
		t.Fatalf("1 + 1 = %d in the browser", got)
	}
}
