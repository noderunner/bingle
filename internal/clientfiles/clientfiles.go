// Package clientfiles checks and hashes the files one client other than the
// web page draws a game with (ADR 0147, "Every client's files"), and opens
// only those it checked. A pack's folder for a client and a module's
// embedded one are held to the same limits, kinds and names, here.
package clientfiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/noderunner/bingle/internal/engine/catalog"
)

// The limits of one client's files, enforced on what is really read.
const (
	MaxFileBytes = 64 << 20  // one file
	MaxBytes     = 512 << 20 // every file of one client
	MaxFiles     = 4096      // files of one client
	maxPath      = 200       // a path inside a client's folder, in bytes
)

// kind is a kind of file a client may have: the type it is sent as,
// and the bytes it starts with, or none for text.
type kind struct {
	contentType string
	signature   []byte
}

// kinds are the kinds of file a client may have, by extension: data,
// models, textures, pictures and sounds, and nothing that runs.
var kinds = map[string]kind{
	".toml": {"application/toml", nil},
	".json": {"application/json", nil},
	".txt":  {"text/plain; charset=utf-8", nil},
	".md":   {"text/markdown; charset=utf-8", nil},
	".glb":  {"model/gltf-binary", []byte("glTF")},
	".ktx2": {"image/ktx2", []byte("\xabKTX 20\xbb\r\n\x1a\n")},
	".png":  {"image/png", []byte("\x89PNG\r\n\x1a\n")},
	".jpg":  {"image/jpeg", []byte("\xff\xd8\xff")},
	".jpeg": {"image/jpeg", []byte("\xff\xd8\xff")},
	".ogg":  {"audio/ogg", []byte("OggS")},
}

// segmentForm is the form of each part of a client's path: one that any
// system can name a file by, in a URL as it is.
var segmentForm = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// read checks and hashes the files of the client whose folder (at,
// for errors) fsys is, and says when each was last written.
func read(fsys fs.FS, at string) (*catalog.ClientFiles, map[string]time.Time, error) {
	files := &catalog.ClientFiles{}
	written := map[string]time.Time{}
	seen := map[string]bool{}
	total := int64(0)
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		where := at + "/" + name
		if strings.HasPrefix(path.Base(name), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !segmentForm.MatchString(path.Base(name)) {
			return fmt.Errorf("%q: a client's files and folders are named in letters, digits, dots, dashes and underscores", where)
		}
		if len(name) > maxPath {
			return fmt.Errorf("%q: a path in a client's folder has at most %d characters", where, maxPath)
		}
		if lower := strings.ToLower(name); seen[lower] {
			return fmt.Errorf("%q is in the client's folder twice", where)
		} else {
			seen[lower] = true
		}
		switch d.Type() {
		case fs.ModeDir:
			return nil
		case 0:
		case fs.ModeSymlink:
			return fmt.Errorf("%q is a link: a client's folder holds plain files only", where)
		default:
			return fmt.Errorf("%q is not a plain file", where)
		}
		if len(files.Files) == MaxFiles {
			return fmt.Errorf("%s: over %d files", at, MaxFiles)
		}
		k, ok := kinds[strings.ToLower(path.Ext(name))]
		if !ok {
			return fmt.Errorf("%q: a client's files are TOML, JSON, text, Markdown, binary glTF, KTX2, PNG, JPEG and Ogg, and no other kind", where)
		}
		file, when, err := hashFile(fsys, name, k, MaxFileBytes)
		if err != nil {
			return fmt.Errorf("%q %w", where, err)
		}
		written[name] = when
		if total += file.Size; total > MaxBytes {
			return fmt.Errorf("%s: its files come to over %d bytes", at, MaxBytes)
		}
		files.Files = append(files.Files, file)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(files.Files) == 0 {
		return nil, nil, fmt.Errorf("%s holds no files", at)
	}
	// WalkDir goes in lexical order of each folder's names, which is not
	// quite the order of the paths ("a-b/x" and "a/x").
	slices.SortFunc(files.Files, func(a, b catalog.ClientFile) int { return strings.Compare(a.Path, b.Path) })
	return files, written, nil
}

// buffer is how much of a client's file is read at a time.
const buffer = 64 << 10

// hashFile reads one file, no more than limit bytes of it whatever its
// size said when it was listed, holds it to its kind and hashes it, and says
// when it was last written. Only a piece of it is in memory at a time. Its
// error follows the file's name.
func hashFile(fsys fs.FS, name string, k kind, limit int64) (catalog.ClientFile, time.Time, error) {
	file, err := hash(fsys, name, k, limit)
	if err != nil {
		return catalog.ClientFile{}, time.Time{}, err
	}
	// When it was written is taken after it was read, so a file written to
	// while it was hashed is not served as the one hashed.
	info, err := fs.Stat(fsys, name)
	if err != nil || info.Size() != file.Size {
		return catalog.ClientFile{}, time.Time{}, errors.New("changed while it was read")
	}
	return file, info.ModTime(), nil
}

func hash(fsys fs.FS, name string, k kind, limit int64) (catalog.ClientFile, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return catalog.ClientFile{}, fmt.Errorf("could not be read: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return catalog.ClientFile{}, errors.New("is not a plain file")
	}
	// It is served as it is kept, and a range of it is sent without the rest.
	if _, ok := f.(io.ReadSeeker); !ok {
		return catalog.ClientFile{}, errors.New("cannot be read from where a range starts")
	}
	h := sha256.New()
	text := k.signature == nil
	var head []byte
	buf := make([]byte, buffer)
	carry, size := 0, int64(0)
	for {
		n, err := f.Read(buf[carry:])
		if n > 0 {
			if size += int64(n); size > limit {
				return catalog.ClientFile{}, fmt.Errorf("is over %d bytes", limit)
			}
			fresh := buf[carry : carry+n]
			h.Write(fresh)
			if len(head) < 16 {
				head = append(head, fresh[:min(16-len(head), len(fresh))]...)
			}
		}
		end := err == io.EOF
		if err != nil && !end {
			return catalog.ClientFile{}, fmt.Errorf("could not be read: %w", err)
		}
		if text {
			chunk := buf[:carry+n]
			cut := len(chunk)
			if !end {
				cut = unfinishedRune(chunk)
			}
			if !utf8.Valid(chunk[:cut]) || bytes.IndexByte(chunk[:cut], 0) >= 0 {
				return catalog.ClientFile{}, errors.New("is not text")
			}
			carry = copy(buf, chunk[cut:])
		}
		if end {
			break
		}
	}
	if !text {
		if !bytes.HasPrefix(head, k.signature) {
			return catalog.ClientFile{}, fmt.Errorf("is not %s", k.contentType)
		}
		// A binary glTF says its version and its length.
		if k.contentType == "model/gltf-binary" && (len(head) < 12 || binary.LittleEndian.Uint32(head[4:]) != 2 || int64(binary.LittleEndian.Uint32(head[8:])) != size) {
			return catalog.ClientFile{}, errors.New("is not binary glTF 2.0 of its own length")
		}
	}
	return catalog.ClientFile{Path: name, Size: size, SHA256: hex.EncodeToString(h.Sum(nil)), ContentType: k.contentType}, nil
}

// unfinishedRune returns where a rune that b ends in the middle of starts,
// or len(b) if it ends between runes.
func unfinishedRune(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax+1; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return len(b)
			}
			return i
		}
	}
	return len(b)
}

// ErrChanged is the error of opening a client's file that is no longer the
// one that was hashed: another size, or written to since.
var ErrChanged = errors.New("clientfiles: the file changed after it was checked")

// FromFS checks and hashes the files of one client's folder, fsys, and
// returns them with an FS that opens only those, and only while each is the
// file that was hashed. at names the folder in errors. Every file fsys opens
// must be an io.ReadSeeker, as an *os.File and an embedded file are.
func FromFS(fsys fs.FS, at string) (*catalog.ClientFiles, error) {
	files, written, err := read(fsys, at)
	if err != nil {
		return nil, err
	}
	files.FS = checkedFS{fsys: fsys, at: at, files: files, written: written}
	return files, nil
}

// checkedFS opens a client's files from where they are kept, and only those
// that were listed. A file that changed since is not opened, so what is
// served is what was checked.
type checkedFS struct {
	fsys  fs.FS
	at    string
	files *catalog.ClientFiles
	// written is when each file was last written as it was hashed.
	written map[string]time.Time
}

// Open implements fs.FS. The file it returns is the one fsys opens.
func (c checkedFS) Open(name string) (fs.File, error) {
	want, ok := c.files.File(name)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	f, err := c.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != want.Size || !info.ModTime().Equal(c.written[name]) {
		_ = f.Close()
		return nil, &fs.PathError{Op: "open", Path: c.at + "/" + name, Err: ErrChanged}
	}
	return f, nil
}
