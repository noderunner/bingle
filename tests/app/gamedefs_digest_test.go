// The list of games says a digest of each game's description, which is also
// the description's ETag: a client that keeps something made from one (the 3D
// client its pictures of the games) asks for it again only when it is another.

package app_test

import (
	"io"
	"net/http"
	"testing"
)

func digests(t *testing.T, base string) map[string]string {
	t.Helper()
	var defs []struct{ ID, Digest string }
	if code := doJSON(t, "GET", base+"/api/game-defs", nil, &defs); code != 200 {
		t.Fatalf("status %d", code)
	}
	out := map[string]string{}
	for _, d := range defs {
		out[d.ID] = d.Digest
	}
	return out
}

func TestGameDefs_TheListSaysEachDescriptionsDigest(t *testing.T) {
	base := newRESTTestServer(t)
	get := func(id, have string) (int, string, int) {
		req, err := http.NewRequest("GET", base+"/api/game-defs/"+id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if have != "" {
			req.Header.Set("If-None-Match", have)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, res.Header.Get("ETag"), len(body)
	}

	// Before the list is asked for, as after it.
	_, before, _ := get("tak-5x5", "")
	listed := digests(t, base)
	if len(listed) == 0 {
		t.Fatal("no games")
	}
	if before != `"`+listed["tak-5x5"]+`"` {
		t.Errorf("tak-5x5's ETag was %s before the list was asked for, its digest is %s", before, listed["tak-5x5"])
	}
	seen := map[string]string{}
	for id, digest := range listed {
		if len(digest) != 64 {
			t.Fatalf("%s: digest %q", id, digest)
		}
		if other := seen[digest]; other != "" {
			t.Errorf("%s and %s have one digest", id, other)
		}
		seen[digest] = id
		status, etag, size := get(id, "")
		if status != 200 || etag != `"`+digest+`"` || size == 0 {
			t.Errorf("%s: status %d, ETag %s, %d bytes; its digest is %s", id, status, etag, size, digest)
		}
		if status, _, size := get(id, etag); status != http.StatusNotModified || size != 0 {
			t.Errorf("%s asked for with its ETag: status %d, %d bytes", id, status, size)
		}
	}

	// A game made with options is described as itself.
	if status, etag, _ := get("hex-7~nopie", ""); status != 200 || seen[etag[1:len(etag)-1]] != "" {
		t.Errorf("hex-7~nopie: status %d, ETag %s", status, etag)
	}

	// Another start of the server says the same.
	for id, digest := range digests(t, newRESTTestServer(t)) {
		if listed[id] != digest {
			t.Errorf("%s: digest %s, and %s from another server", id, listed[id], digest)
		}
	}
}
