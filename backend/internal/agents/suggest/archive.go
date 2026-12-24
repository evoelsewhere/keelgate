package suggest

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"strings"
)

// ErrTooLarge is a repository whose archive is over the bounds of a read.
var ErrTooLarge = errors.New("the repository is too large to read")

// ErrNoFolder is a folder the repository does not have.
var ErrNoFolder = errors.New("the repository has no such folder")

// ArchiveLimits bound the read of a repository's archive.
type ArchiveLimits struct {
	// Received and Unpacked bound the compressed and decompressed stream, and Entries the entries.
	Received, Unpacked int64
	Entries            int
}

// DefaultArchiveLimits are the bounds of a suggestion.
var DefaultArchiveLimits = ArchiveLimits{Received: 100 << 20, Unpacked: 512 << 20, Entries: 100_000}

type capped struct {
	r    io.Reader
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.left -= int64(n); c.left < 0 {
		return 0, ErrTooLarge
	}
	return n, err
}

// archiveRead keeps the wanted files of an archive as its entries go by.
type archiveRead struct {
	folder      string
	root, below map[string][]byte
	// found reports that the folder is in the archive, and held the bytes kept so far.
	found bool
	held  int
}

// entry keeps the content of a wanted regular file.
func (a *archiveRead) entry(name string, h *tar.Header, content io.Reader) error {
	into := a.root
	if a.folder != "" {
		if rest, ok := strings.CutPrefix(name, a.folder+"/"); ok {
			a.found, into, name = true, a.below, rest
		}
	}
	if h.Typeflag != tar.TypeReg || !Wanted(name) || len(into) >= 4*MaxFiles || a.held > 4*MaxTotalBytes {
		return nil
	}
	// One byte over the bound tells that the file is too large.
	data, err := io.ReadAll(io.LimitReader(content, MaxFileBytes+1))
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}
	a.held += len(data)
	into[name] = data
	return nil
}

// Walk calls visit with each entry of the gzip archive of a commit, named without the one top folder the entries sit
// below. An entry whose name is not clean is left out. It reads no more than limits allows.
func Walk(r io.Reader, limits ArchiveLimits, visit func(name string, h *tar.Header, content io.Reader) error) error {
	zr, err := gzip.NewReader(&capped{r: r, left: limits.Received})
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}
	tr := tar.NewReader(&capped{r: zr, left: limits.Unpacked})
	for entries := 1; ; entries++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if entries > limits.Entries {
			return ErrTooLarge
		}
		_, name, _ := strings.Cut(h.Name, "/")
		if name == "" || path.Clean(name) != strings.TrimSuffix(name, "/") {
			continue
		}
		if err := visit(name, h, tr); err != nil {
			return err
		}
	}
}

// ReadArchive reads the gzip archive of a commit, whose entries sit below one top folder, and returns the files that
// are wanted of the root and of folder. A file of folder takes the place of the one of the same name of the root.
// Only the content of a regular file is read: a link is skipped. Nothing is written anywhere.
func ReadArchive(r io.Reader, folder string, limits ArchiveLimits) ([]File, error) {
	read := archiveRead{folder: folder, root: map[string][]byte{}, below: map[string][]byte{}, found: folder == ""}
	if err := Walk(r, limits, read.entry); err != nil {
		return nil, err
	}
	root, below, found := read.root, read.below, read.found
	if !found {
		return nil, ErrNoFolder
	}
	if folder != "" {
		// A folder is looked at with what the root says, and its own files first. The other packages of the root are
		// not its own.
		maps.DeleteFunc(root, func(name string, _ []byte) bool { return path.Base(name) == packageFile && name != packageFile })
		maps.Copy(root, below)
	}
	out := make([]File, 0, len(root))
	for _, name := range sortedKeys(root) {
		out = append(out, File{Path: name, Data: root[name]})
	}
	return out, nil
}
