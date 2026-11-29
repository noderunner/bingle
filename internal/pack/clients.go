package pack

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/noderunner/bingle/internal/clientfiles"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// The limits of a pack's clients' files (ADR 0147), enforced on what is
// really read. A client's folder is clients/<client>/, and each limit but
// MaxClients is per folder; package clientfiles holds them to all but that.
const (
	MaxClientFileBytes = clientfiles.MaxFileBytes // one file
	MaxClientBytes     = clientfiles.MaxBytes     // every file of one client
	MaxClientFiles     = clientfiles.MaxFiles     // files of one client
	MaxClients         = 8                        // clients of one pack
)

// readClients checks the folder of every client in the pack and hashes each
// file once (package clientfiles). A client's files are never read again:
// they are served from the disk, through a root of their own that stays open
// with the pack.
func readClients(root *os.Root) (map[string]*catalog.ClientFiles, []*os.Root, error) {
	entries, err := fs.ReadDir(root.FS(), ClientsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	clients := map[string]*catalog.ClientFiles{}
	var roots []*os.Root
	fail := func(err error) (map[string]*catalog.ClientFiles, []*os.Root, error) {
		for _, r := range roots {
			_ = r.Close()
		}
		return nil, nil, err
	}
	for _, e := range entries {
		name := e.Name()
		at := ClientsDir + "/" + name
		switch {
		case strings.HasPrefix(name, "."):
			continue
		case e.Type() == fs.ModeSymlink:
			return fail(fmt.Errorf("%q is a link: a pack holds plain files only", at))
		case !e.IsDir():
			return fail(fmt.Errorf("%q: %s holds a folder for each client, and no file of its own", at, ClientsDir))
		case !nameForm.MatchString(name) || len(name) > maxNameLen:
			return fail(fmt.Errorf("%q: a client is named in lower-case words joined by dashes, of at most %d characters", at, maxNameLen))
		case len(clients) == MaxClients:
			return fail(fmt.Errorf("%s: over %d clients", ClientsDir, MaxClients))
		}
		r, err := root.OpenRoot(at)
		if err != nil {
			return fail(err)
		}
		roots = append(roots, r)
		files, err := clientfiles.FromFS(r.FS(), at)
		if err != nil {
			return fail(err)
		}
		clients[name] = files
	}
	if len(clients) == 0 {
		return nil, nil, nil
	}
	return clients, roots, nil
}
