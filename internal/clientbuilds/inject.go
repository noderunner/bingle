package clientbuilds

// A copy of an archive with one file added beside the program (issue #475):
// a player's setup file, so that the client they download starts on this
// server as them. The archive on disk is never changed, and what GET /client
// lists (its hash, its signature) is still the published archive's: the copy
// is another download, which claims neither.
//
// Nothing holds an archive in memory, and neither kind is unpacked and packed
// again at each download:
//
//   - A zip is its entries, then a central directory that says where each is.
//     The copy is the published bytes up to the directory, the new entry
//     (stored), the directory with one more line, and a new end record.
//   - A gzipped tar ends with blocks of zeros that a reader stops at, so a
//     file cannot be appended after it. Once for each archive, in the
//     background from the start, the tar up to those zeros is compressed
//     again into a file of its own, ended by a flush that leaves the deflate
//     stream open on a byte. The copy is a gzip header, that file, a short
//     second compressor's blocks for the new entry and the tar's end, and the
//     trailer, whose CRC goes on from the prefix's.

import (
	"archive/tar"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrNotReady is the error of asking for a copy of a tar whose prefix is
// still being made, after waiting for it as long as a download may wait.
var ErrNotReady = errors.New("clientbuilds: that build is still being prepared")

// prefixWait is how long a download waits for its tar's prefix.
const prefixWait = 30 * time.Second

// Top is an archive's one top folder, where its program is: the archive's
// name without its extension.
func (b Build) Top() string {
	return strings.TrimSuffix(strings.TrimSuffix(b.File, ".zip"), ".tar.gz")
}

// tarPrefix is a gzipped tar compressed again up to its end: the deflate
// stream (in path), and the CRC-32 and length of what it holds.
type tarPrefix struct {
	path string
	CRC  uint32 `json:"crc"`
	Size int64  `json:"size"`
}

// prefixes are the tars' prefixes being made or made, by archive name.
type prefixes struct {
	dir  string
	mu   sync.Mutex
	made map[string]*prefixJob
}

type prefixJob struct {
	done   chan struct{}
	prefix tarPrefix
	err    error
}

// Prepare starts making, in the background, the prefix of each tar on offer,
// in dir (made if need be; a prefix made by an earlier start for the same
// archive, by its hash, is taken as it is). A set that is not prepared still
// sends copies of its zips.
func (s *Set) Prepare(dir string) {
	if s == nil {
		return
	}
	s.prefixes = &prefixes{dir: dir, made: map[string]*prefixJob{}}
	for _, b := range s.builds {
		if strings.HasSuffix(b.File, ".tar.gz") {
			job := &prefixJob{done: make(chan struct{})}
			s.prefixes.made[b.File] = job
			go func() {
				defer close(job.done)
				job.prefix, job.err = s.makePrefix(b)
			}()
		}
	}
}

// makePrefix makes, or finds made, the prefix of the tar b.
func (s *Set) makePrefix(b Build) (tarPrefix, error) {
	dir := s.prefixes.dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tarPrefix{}, err
	}
	base := filepath.Join(dir, b.SHA256)
	p := tarPrefix{path: base + ".deflate"}
	if meta, err := os.ReadFile(base + ".json"); err == nil && json.Unmarshal(meta, &p) == nil {
		if _, err := os.Stat(p.path); err == nil {
			return p, nil
		}
	}
	_, f, err := s.Open(b.File)
	if err != nil {
		return tarPrefix{}, err
	}
	defer func() { _ = f.Close() }()
	tmp, err := os.CreateTemp(dir, b.SHA256+".*.tmp")
	if err != nil {
		return tarPrefix{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	crc, size, err := compressTarPrefix(tmp, f)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return tarPrefix{}, fmt.Errorf("clientbuilds: %s: %w", b.File, err)
	}
	if err := os.Rename(tmp.Name(), p.path); err != nil {
		return tarPrefix{}, err
	}
	p.CRC, p.Size = crc, size
	meta, _ := json.Marshal(p)
	if err := os.WriteFile(base+".json", meta, 0o600); err != nil {
		return tarPrefix{}, err
	}
	return p, nil
}

// compressTarPrefix reads the gzipped tar src and writes to out, as a
// deflate stream left open, the tar up to the first block of its end: every
// entry as it is, header and data. It returns the CRC-32 and the length of
// what it wrote.
func compressTarPrefix(out io.Writer, src io.Reader) (uint32, int64, error) {
	gz, err := gzip.NewReader(src)
	if err != nil {
		return 0, 0, err
	}
	fw, err := flate.NewWriter(out, flate.DefaultCompression)
	if err != nil {
		return 0, 0, err
	}
	var crc uint32
	var size int64
	block := make([]byte, 512)
	put := func(p []byte) error {
		crc = crc32.Update(crc, crc32.IEEETable, p)
		size += int64(len(p))
		_, err := fw.Write(p)
		return err
	}
	for {
		if _, err := io.ReadFull(gz, block); err != nil {
			return 0, 0, fmt.Errorf("a tar that ends without its end: %w", err)
		}
		if bytes.Equal(block, make([]byte, 512)) {
			break
		}
		n, err := tarSize(block)
		if err != nil {
			return 0, 0, err
		}
		if err := put(block); err != nil {
			return 0, 0, err
		}
		padded := (n + 511) / 512 * 512
		if _, err := io.CopyN(writerFunc(put), gz, padded); err != nil {
			return 0, 0, fmt.Errorf("a tar entry that ends early: %w", err)
		}
	}
	// A sync flush: the stream so far ends on a byte, and is not ended.
	if err := fw.Flush(); err != nil {
		return 0, 0, err
	}
	return crc, size, nil
}

// tarSize is the size a tar header says its entry's data is, in octal.
func tarSize(h []byte) (int64, error) {
	field := strings.Trim(string(h[124:136]), " \x00")
	if field == "" || h[124]&0x80 != 0 {
		return 0, errors.New("a tar header whose size cannot be read")
	}
	var n int64
	for _, c := range field {
		if c < '0' || c > '7' {
			return 0, errors.New("a tar header whose size cannot be read")
		}
		n = n*8 + int64(c-'0')
	}
	return n, nil
}

type writerFunc func([]byte) error

func (f writerFunc) Write(p []byte) (int, error) {
	if err := f(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Copyable reports whether a copy of the archive named file can be made: not
// for a tar whose prefix could not be made (one still being made can be
// waited for), nor for an archive that is not on offer.
func (s *Set) Copyable(file string) bool {
	if s == nil {
		return false
	}
	if _, ok := s.kept[file]; !ok {
		return false
	}
	if strings.HasSuffix(file, ".zip") {
		return true
	}
	if s.prefixes == nil {
		return false
	}
	s.prefixes.mu.Lock()
	job := s.prefixes.made[file]
	s.prefixes.mu.Unlock()
	if job == nil {
		return false
	}
	select {
	case <-job.done:
		return job.err == nil
	default:
		return true
	}
}

// WriteWith writes to w the archive named file with one more file in its
// top folder: name, holding data, readable by its owner alone. The archive
// on disk is not changed. A tar waits for its prefix (Prepare), up to
// prefixWait.
func (s *Set) WriteWith(w io.Writer, file, name string, data []byte, now time.Time) error {
	build, f, err := s.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	path := build.Top() + "/" + name
	if strings.HasSuffix(file, ".zip") {
		return writeZipWith(w, f, build.Size, path, data, now)
	}
	if s.prefixes == nil {
		return ErrNotReady
	}
	s.prefixes.mu.Lock()
	job := s.prefixes.made[file]
	s.prefixes.mu.Unlock()
	if job == nil {
		return ErrNotReady
	}
	select {
	case <-job.done:
	case <-time.After(prefixWait):
		return ErrNotReady
	}
	if job.err != nil {
		return job.err
	}
	return writeTarWith(w, job.prefix, path, data, now)
}

// writeTarWith writes a gzipped tar: the prefix, then the entry path, then the
// tar's end.
func writeTarWith(w io.Writer, p tarPrefix, path string, data []byte, now time.Time) error {
	prefix, err := os.Open(p.path)
	if err != nil {
		return err
	}
	defer func() { _ = prefix.Close() }()
	// The gzip header: deflate, no name, no time, any system.
	if _, err := w.Write([]byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 0xff}); err != nil {
		return err
	}
	if _, err := io.Copy(w, prefix); err != nil {
		return err
	}
	crc, size := p.CRC, p.Size
	fw, err := flate.NewWriter(w, flate.DefaultCompression)
	if err != nil {
		return err
	}
	tail := writerFunc(func(b []byte) error {
		crc = crc32.Update(crc, crc32.IEEETable, b)
		size += int64(len(b))
		_, err := fw.Write(b)
		return err
	})
	tw := tar.NewWriter(tail)
	hdr := &tar.Header{Typeflag: tar.TypeReg, Name: path, Mode: 0o600, Size: int64(len(data)), ModTime: now.Truncate(time.Second), Format: tar.FormatGNU}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := tw.Write(data); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := fw.Close(); err != nil {
		return err
	}
	var trailer [8]byte
	binary.LittleEndian.PutUint32(trailer[:4], crc)
	binary.LittleEndian.PutUint32(trailer[4:], uint32(size))
	_, err = w.Write(trailer[:])
	return err
}

const (
	zipEndSig     = 0x06054b50
	zipCentralSig = 0x02014b50
	zipLocalSig   = 0x04034b50
)

// writeZipWith writes the zip f (size bytes) with one more entry, path,
// stored: its entries as they are, the new one, the central directory with a
// line for it, and a new end record.
func writeZipWith(w io.Writer, f *os.File, size int64, path string, data []byte, now time.Time) error {
	if size < 22 {
		return errors.New("clientbuilds: too short to be a zip")
	}
	end := make([]byte, 22)
	if _, err := f.ReadAt(end, size-22); err != nil {
		return err
	}
	le := binary.LittleEndian
	if le.Uint32(end) != zipEndSig || le.Uint16(end[20:]) != 0 {
		return errors.New("clientbuilds: a zip whose end record is not its last 22 bytes")
	}
	count := le.Uint16(end[10:])
	cdSize, cdAt := int64(le.Uint32(end[12:])), int64(le.Uint32(end[16:]))
	if le.Uint16(end[4:]) != 0 || le.Uint16(end[6:]) != 0 || le.Uint16(end[8:]) != count ||
		count == 0xffff || cdAt+cdSize != size-22 {
		return errors.New("clientbuilds: a zip of several disks, a zip64, or something between its directory and its end")
	}
	crc := crc32.ChecksumIEEE(data)
	date, clock := dosTime(now)
	name := []byte(path)
	local := make([]byte, 30, 30+len(name))
	le.PutUint32(local[0:], zipLocalSig)
	le.PutUint16(local[4:], 20)
	le.PutUint16(local[10:], clock)
	le.PutUint16(local[12:], date)
	le.PutUint32(local[14:], crc)
	le.PutUint32(local[18:], uint32(len(data)))
	le.PutUint32(local[22:], uint32(len(data)))
	le.PutUint16(local[26:], uint16(len(name)))
	local = append(local, name...)

	central := make([]byte, 46, 46+len(name))
	le.PutUint32(central[0:], zipCentralSig)
	le.PutUint16(central[4:], 3<<8|20) // made on Unix, so the mode below is read
	le.PutUint16(central[6:], 20)
	le.PutUint16(central[12:], clock)
	le.PutUint16(central[14:], date)
	le.PutUint32(central[16:], crc)
	le.PutUint32(central[20:], uint32(len(data)))
	le.PutUint32(central[24:], uint32(len(data)))
	le.PutUint16(central[28:], uint16(len(name)))
	le.PutUint32(central[38:], 0o100600<<16|0x20) // a file, the owner's alone; DOS: archive
	le.PutUint32(central[42:], uint32(cdAt))
	central = append(central, name...)

	newAt := cdAt + int64(len(local)) + int64(len(data))
	newEnd := make([]byte, 22)
	copy(newEnd, end)
	le.PutUint16(newEnd[8:], count+1)
	le.PutUint16(newEnd[10:], count+1)
	le.PutUint32(newEnd[12:], uint32(cdSize)+uint32(len(central)))
	le.PutUint32(newEnd[16:], uint32(newAt))
	if newAt+cdSize+int64(len(central)) >= 1<<32 {
		return errors.New("clientbuilds: the zip would need zip64")
	}

	if _, err := io.Copy(w, io.NewSectionReader(f, 0, cdAt)); err != nil {
		return err
	}
	for _, part := range [][]byte{local, data} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	if _, err := io.Copy(w, io.NewSectionReader(f, cdAt, cdSize)); err != nil {
		return err
	}
	for _, part := range [][]byte{central, newEnd} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// dosTime is t as a zip writes a time: the date and the time of day, in
// two-second steps.
func dosTime(t time.Time) (date, clock uint16) {
	t = t.UTC()
	if t.Year() < 1980 {
		t = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	date = uint16((t.Year()-1980)<<9 | int(t.Month())<<5 | t.Day())
	clock = uint16(t.Hour()<<11 | t.Minute()<<5 | t.Second()/2)
	return date, clock
}
