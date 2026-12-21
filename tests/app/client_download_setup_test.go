package app_test

// A build of the client downloaded from the page with the player's own setup file beside the
// program (ADR 0174, issue #475).

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noderunner/bingle/internal/app"
	"github.com/noderunner/bingle/internal/auth"
)

// releaseFiles are what a made-up release holds beside its top folder.
var releaseFiles = map[string][]byte{
	"bingle-3d":                 bytes.Repeat([]byte("the program "), 20_000),
	"LICENSE":                   []byte("MIT\n"),
	"lib/libopenxr_loader.so.1": bytes.Repeat([]byte{1, 2, 3, 4, 5}, 5_000),
}

// realBuildsDir is a directory of builds whose archives are real ones: a gzipped tar and a zip,
// each with its top folder, as the release workflow writes them.
func realBuildsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "builds")
	if err := os.MkdirAll(filepath.Join(dir, "0.0.20"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"LICENSE", "bingle-3d", "lib/libopenxr_loader.so.1"}

	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	top := "bingle-3d-linux-x86_64/"
	for _, d := range []string{top, top + "lib/"} {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d, Mode: 0o755, Format: tar.FormatGNU})
	}
	for _, n := range names {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: top + n, Mode: 0o755, Size: int64(len(releaseFiles[n])), Format: tar.FormatGNU})
		_, _ = tw.Write(releaseFiles[n])
	}
	_ = tw.Close()
	for raw.Len()%10240 != 0 {
		raw.WriteByte(0)
	}
	var tgz bytes.Buffer
	gz := gzip.NewWriter(&tgz)
	_, _ = gz.Write(raw.Bytes())
	_ = gz.Close()

	var zp bytes.Buffer
	zw := zip.NewWriter(&zp)
	_, _ = zw.Create("bingle-3d-windows-x86_64/")
	for _, n := range names {
		w, _ := zw.Create("bingle-3d-windows-x86_64/" + n)
		_, _ = w.Write(releaseFiles[n])
	}
	_ = zw.Close()

	for name, body := range map[string][]byte{linuxBuild: tgz.Bytes(), windowsBuild: zp.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, "0.0.20", name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// realClientServer serves an app offering realBuildsDir's builds, and returns a browser signed
// in as ana.
func realClientServer(t *testing.T) (*app.App, string, *browser) {
	t.Helper()
	alone(t) // it names its own cache in the environment
	cfg := newTestConfig(t)
	cfg.ClientBuilds = realBuildsDir(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registerFixtures(t, a)
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	given, err := a.Accounts().Create(context.Background(), "ana", "ana@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, srv.URL)
	if code := b.login("ana", given); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code := b.do("POST", "/auth/password", map[string]any{"old": given, "new": anaPassword}, nil); code != 200 {
		t.Fatalf("password: %d", code)
	}
	return a, srv.URL, b
}

type downloadAnswer struct {
	URL   string `json:"url"`
	Setup bool   `json:"setup"`
	Error string `json:"error"`
}

// askDownload asks where to download file, as the page does when page is set.
func askDownload(t *testing.T, c *http.Client, base, file string, page bool, bearer string) (int, downloadAnswer) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/api/client/download", strings.NewReader(`{"file":"`+file+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if page {
		req.Header.Set(auth.PageHeader, "1")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out downloadAnswer
	_ = jsonDecode(resp.Body, &out)
	if resp.StatusCode == 200 && resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("the answer may be cached: %v", resp.Header)
	}
	return resp.StatusCode, out
}

func jsonDecode(r io.Reader, out any) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// fetchBuild GETs base+path, with a range when one is given.
func fetchBuild(t *testing.T, base, path, rng string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", base+path, nil)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

// unpack returns the files of a gzipped tar or a zip, by path.
func unpack(t *testing.T, name string, body []byte) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	if strings.HasSuffix(name, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			r, _ := f.Open()
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
			out[f.Name] = b
		}
		return out
	}
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			out[h.Name], _ = io.ReadAll(tr)
		}
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatalf("the gzip stream: %v", err)
	}
	return out
}

// An account's download of each kind holds every published file as it was and its setup file
// beside the program, whose code signs a client in once; the address works once, is never
// cached and takes no range; and what GET /api/client lists, and its files, are as they were.
func TestClientDownload_HoldsTheSetupFileOfWhoAsked(t *testing.T) {
	_, base, ana := realClientServer(t)
	_, listedBefore := fetchBuild(t, base, "/api/client", "")
	published := map[string][]byte{}
	for _, file := range []string{linuxBuild, windowsBuild} {
		_, published[file] = fetchBuild(t, base, "/api/client/files/"+file, "")
	}

	for _, file := range []string{linuxBuild, windowsBuild} {
		top := strings.TrimSuffix(strings.TrimSuffix(file, ".zip"), ".tar.gz")
		status, where := askDownload(t, ana.c, base, file, true, "")
		if status != 200 || !where.Setup || !strings.HasPrefix(where.URL, "/api/client/download/") {
			t.Fatalf("%s: %d %+v", file, status, where)
		}
		// A range asked for is not given: the whole file, made for this download.
		resp, body := fetchBuild(t, base, where.URL, "bytes=0-99")
		h := resp.Header
		if resp.StatusCode != 200 || h.Get("Cache-Control") != "no-store" || h.Get("ETag") != "" || h.Get("Content-Range") != "" ||
			!strings.Contains(h.Get("Content-Disposition"), "filename="+file) {
			t.Fatalf("%s: %d %v", file, resp.StatusCode, h)
		}
		files := unpack(t, file, body)
		for name, want := range releaseFiles {
			if !bytes.Equal(files[top+"/"+name], want) {
				t.Errorf("%s: %s is not the published file", file, name)
			}
		}
		setup := setupOf(t, string(files[top+"/"+auth.SetupFileName]))
		if setup["server"] != base || setup["name"] != "ana" || !strings.HasPrefix(setup["sign_in_code"], auth.SignInCodePrefix) {
			t.Errorf("%s: its setup file: %v", file, setup)
		}
		if len(files) != len(releaseFiles)+1 {
			t.Errorf("%s: %d files", file, len(files))
		}
		if status, _ := spend(t, base, setup["sign_in_code"]); status != 200 {
			t.Errorf("%s: its code: %d", file, status)
		}
		if status, _ := spend(t, base, setup["sign_in_code"]); status != http.StatusUnauthorized {
			t.Errorf("%s: its code, again: %d", file, status)
		}
		// The address is good once.
		if resp, _ := fetchBuild(t, base, where.URL, ""); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: the address again: %d", file, resp.StatusCode)
		}
	}

	if _, listed := fetchBuild(t, base, "/api/client", ""); !bytes.Equal(listed, listedBefore) {
		t.Errorf("GET /api/client changed:\n%s\n%s", listedBefore, listed)
	}
	for file, before := range published {
		if _, now := fetchBuild(t, base, "/api/client/files/"+file, ""); !bytes.Equal(now, before) {
			t.Errorf("%s is no longer the published archive", file)
		}
	}
}

// A guest's download holds its key; an API token gets nothing, and a page on another site
// cannot ask; a build not on offer is not found.
func TestClientDownload_WhoGetsWhat(t *testing.T) {
	_, base, ana := realClientServer(t)

	var made struct{ Key string }
	if code := doJSON(t, "POST", base+"/api/guest", nil, &made); code != http.StatusCreated {
		t.Fatalf("a guest: %d", code)
	}
	status, where := askDownload(t, http.DefaultClient, base, windowsBuild, false, made.Key)
	if status != 200 || !where.Setup {
		t.Fatalf("a guest: %d %+v", status, where)
	}
	_, body := fetchBuild(t, base, where.URL, "")
	setup := setupOf(t, string(unpack(t, windowsBuild, body)["bingle-3d-windows-x86_64/"+auth.SetupFileName]))
	if setup["guest_key"] != made.Key || setup["sign_in_code"] != "" {
		t.Errorf("a guest's setup file: %v", setup)
	}

	// Nobody at all: the published archive.
	if status, where := askDownload(t, http.DefaultClient, base, windowsBuild, false, ""); status != 200 || where.Setup || where.URL != "/api/client/files/"+windowsBuild {
		t.Errorf("nobody: %d %+v", status, where)
	}

	var token struct{ Token string }
	if c := ana.do("POST", "/auth/tokens", map[string]any{"name": "a script", "scopes": []string{"play"}}, &token); c != http.StatusCreated {
		t.Fatalf("a token: %d", c)
	}
	if status, _ := askDownload(t, http.DefaultClient, base, linuxBuild, false, token.Token); status != http.StatusForbidden {
		t.Errorf("an API token: %d, want 403", status)
	}
	if status, _ := askDownload(t, ana.c, base, linuxBuild, false, ""); status != http.StatusForbidden {
		t.Errorf("asked for from another site: %d, want 403", status)
	}
	for _, file := range []string{"../" + linuxBuild, "bingle-3d-steam-frame.tar.gz", ""} {
		if status, _ := askDownload(t, ana.c, base, file, true, ""); status != http.StatusNotFound {
			t.Errorf("%q: %d, want 404", file, status)
		}
	}
	if resp, _ := fetchBuild(t, base, "/api/client/download/nothing", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an address never given: %d", resp.StatusCode)
	}
}
