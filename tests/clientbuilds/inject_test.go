package clientbuilds_test

// A copy of an archive with a player's setup file added (issue #475).

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const setupName = "bingle-3d-setup.toml"

var setup = []byte("format = 1\nserver = \"https://games.example.com\"\nsign_in_code = \"bgc_x\"\n")

// release is what a made-up release holds, by path in the archive.
func release(top string) map[string][]byte {
	program := bytes.Repeat([]byte("the program "), 50_000)
	return map[string][]byte{
		top + "/bingle-3d":                 program,
		top + "/LICENSE":                   []byte("MIT\n"),
		top + "/lib/libopenxr_loader.so.1": bytes.Repeat([]byte{1, 2, 3, 4, 5, 6, 7}, 9_000),
	}
}

// tarGz writes files as GNU tar and gzip write a release: folders first, the
// end, and the record padded to 10 KiB.
func tarGz(t *testing.T, top string, files map[string][]byte) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, dir := range []string{top + "/", top + "/lib/"} {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir, Mode: 0o755, Format: tar.FormatGNU}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range sortedKeys(files) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o755, Size: int64(len(files[name])), Format: tar.FormatGNU}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	for raw.Len()%10240 != 0 {
		raw.WriteByte(0)
	}
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	_, _ = gz.Write(raw.Bytes())
	_ = gz.Close()
	return out.Bytes()
}

func zipOf(t *testing.T, top string, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	if _, err := zw.Create(top + "/"); err != nil {
		t.Fatal(err)
	}
	for _, name := range sortedKeys(files) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(files[name])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

// readTarGz returns what a gzipped tar holds, by path, with each file's mode.
func readTarGz(t *testing.T, b []byte) (map[string][]byte, map[string]int64) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	files, modes := map[string][]byte{}, map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name], modes[h.Name] = body, h.Mode
	}
	// The gzip trailer is read and checked only at the end of the stream.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatalf("the gzip stream: %v", err)
	}
	return files, modes
}

func readZip(t *testing.T, b []byte) (map[string][]byte, map[string]os.FileMode) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files, modes := map[string][]byte{}, map[string]os.FileMode{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r) // checks the CRC-32 at its end
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		files[f.Name], modes[f.Name] = body, f.Mode()
	}
	return files, modes
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// A copy of each kind holds every published file as it was, and the setup file beside the
// program, the owner's alone; the archive, its hash and its signature are what they were.
func TestWriteWith_TheCopyHoldsTheReleaseAndTheSetupFile(t *testing.T) {
	dir := t.TempDir()
	linuxTop, windowsTop := "bingle-3d-linux-x86_64", "bingle-3d-windows-x86_64"
	linuxFiles, windowsFiles := release(linuxTop), release(windowsTop)
	tgz, zp := tarGz(t, linuxTop, linuxFiles), zipOf(t, windowsTop, windowsFiles)
	sig := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA==\n"
	put(t, dir, map[string]string{
		"0.0.20/" + linux:          string(tgz),
		"0.0.20/" + linux + ".sig": sig,
		"0.0.20/" + windows:        string(zp),
	})
	set := load(t, dir, "1.39.0")
	before := set.Builds()
	set.Prepare(t.TempDir())

	var copied bytes.Buffer
	if err := set.WriteWith(&copied, linux, setupName, setup, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, modes := readTarGz(t, copied.Bytes())
	for name, body := range linuxFiles {
		if !bytes.Equal(got[name], body) {
			t.Errorf("tar: %s is not the published file", name)
		}
	}
	if !bytes.Equal(got[linuxTop+"/"+setupName], setup) || modes[linuxTop+"/"+setupName] != 0o600 {
		t.Errorf("tar: the setup file: %q, mode %o", got[linuxTop+"/"+setupName], modes[linuxTop+"/"+setupName])
	}
	if len(got) != len(linuxFiles)+1 {
		t.Errorf("tar: %d files", len(got))
	}

	copied.Reset()
	if err := set.WriteWith(&copied, windows, setupName, setup, time.Now()); err != nil {
		t.Fatal(err)
	}
	zgot, zmodes := readZip(t, copied.Bytes())
	for name, body := range windowsFiles {
		if !bytes.Equal(zgot[name], body) {
			t.Errorf("zip: %s is not the published file", name)
		}
	}
	if !bytes.Equal(zgot[windowsTop+"/"+setupName], setup) || zmodes[windowsTop+"/"+setupName].Perm() != 0o600 {
		t.Errorf("zip: the setup file: %q, mode %v", zgot[windowsTop+"/"+setupName], zmodes[windowsTop+"/"+setupName])
	}

	// The published archives, and what is listed of them, are as they were.
	after := set.Builds()
	if len(after) != len(before) {
		t.Fatal(after)
	}
	for i := range after {
		if after[i] != before[i] {
			t.Errorf("listed: %+v, was %+v", after[i], before[i])
		}
	}
	for file, body := range map[string][]byte{linux: tgz, windows: zp} {
		disk, _ := os.ReadFile(filepath.Join(dir, "0.0.20", file))
		if hashOf(disk) != hashOf(body) {
			t.Errorf("%s changed on disk", file)
		}
	}
	if after[0].Signature == "" {
		t.Error("the signature is no longer listed")
	}

	// A second start finds the prefix made, and a second copy is the same.
	set2 := load(t, dir, "1.39.0")
	prefixDir := t.TempDir()
	set2.Prepare(prefixDir)
	var a, b bytes.Buffer
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	if err := set2.WriteWith(&a, linux, setupName, setup, at); err != nil {
		t.Fatal(err)
	}
	set3 := load(t, dir, "1.39.0")
	set3.Prepare(prefixDir)
	if err := set3.WriteWith(&b, linux, setupName, setup, at); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the prefix made before gives another copy")
	}
}

// A tar whose prefix cannot be made is offered as published, and no copy of it is made.
func TestWriteWith_ATarThatCannotBeCopiedIsStillOffered(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string]string{"0.0.20/" + linux: "not a gzip at all"})
	set := load(t, dir, "1.39.0")
	if len(set.Builds()) != 1 {
		t.Fatal(set.Builds())
	}
	set.Prepare(t.TempDir())
	if err := set.WriteWith(io.Discard, linux, setupName, setup, time.Now()); err == nil {
		t.Error("a copy of a tar that is not one")
	}
	if set.Copyable(linux) || set.Copyable("bingle-3d-nothing.zip") {
		t.Error("said to be copyable")
	}
	if len(set.Builds()) != 1 {
		t.Error("the build is no longer offered")
	}
}

// The system's own tools read the copies: GNU tar, and unzip or 7-Zip.
func TestWriteWith_TheSystemsToolsReadTheCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no tar here")
	}
	dir := t.TempDir()
	top := "bingle-3d-linux-x86_64"
	put(t, dir, map[string]string{
		"0.0.20/" + linux:   string(tarGz(t, top, release(top))),
		"0.0.20/" + windows: string(zipOf(t, "bingle-3d-windows-x86_64", release("bingle-3d-windows-x86_64"))),
	})
	set := load(t, dir, "1.39.0")
	set.Prepare(t.TempDir())
	out := t.TempDir()
	for _, file := range []string{linux, windows} {
		f, err := os.Create(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := set.WriteWith(f, file, setupName, setup, time.Now()); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	if _, err := exec.LookPath("tar"); err == nil {
		into := t.TempDir()
		if msg, err := exec.Command("tar", "-xzf", filepath.Join(out, linux), "-C", into).CombinedOutput(); err != nil {
			t.Fatalf("tar: %v %s", err, msg)
		}
		if body, _ := os.ReadFile(filepath.Join(into, top, setupName)); !bytes.Equal(body, setup) {
			t.Errorf("tar unpacked the setup file as %q", body)
		}
		if info, err := os.Stat(filepath.Join(into, top, setupName)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("tar: its mode: %v %v", info, err)
		}
	}
	for _, tool := range [][]string{{"unzip", "-tq"}, {"7z", "t"}} {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		if msg, err := exec.Command(tool[0], append(tool[1:], filepath.Join(out, windows))...).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", tool[0], err, msg)
		}
	}
}

// What the release workflow publishes, timed (BINGLE_RELEASE_DIR: a folder holding a release's
// two archives, as GitHub has them).
func TestWriteWith_ARealRelease(t *testing.T) {
	rel := os.Getenv("BINGLE_RELEASE_DIR")
	if rel == "" {
		t.Skip("BINGLE_RELEASE_DIR is not set")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "0.0.19"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{linux, windows} {
		if err := os.Link(filepath.Join(rel, file), filepath.Join(dir, "0.0.19", file)); err != nil {
			t.Fatal(err)
		}
	}
	set := load(t, dir, "1.39.0")
	started := time.Now()
	prefixes := t.TempDir()
	set.Prepare(prefixes)
	out := os.Getenv("BINGLE_RELEASE_OUT")
	for _, file := range []string{linux, windows, linux} {
		w := io.Writer(io.Discard)
		if out != "" {
			f, err := os.Create(filepath.Join(out, file))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			w = f
		}
		t0 := time.Now()
		if err := set.WriteWith(w, file, setupName, setup, time.Now()); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: written in %v (%v after the start)", file, time.Since(t0), time.Since(started))
	}
	matches, _ := filepath.Glob(filepath.Join(prefixes, "*.deflate"))
	for _, m := range matches {
		info, _ := os.Stat(m)
		t.Logf("prefix %s: %d bytes", filepath.Base(m), info.Size())
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("heap in use at the end: %d MB, most the process asked the system for: %d MB", mem.HeapInuse>>20, mem.Sys>>20)
}
