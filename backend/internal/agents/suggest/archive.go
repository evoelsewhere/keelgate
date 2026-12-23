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

// ReadArchive reads the gzip archive of a commit, whose entries sit below one top folder, and returns the files that
// are wanted of the root and of folder. A file of folder takes the place of the one of the same name of the root.
// Only the content of a regular file is read: a link is skipped. Nothing is written anywhere.
func ReadArchive(r io.Reader, folder string, limits ArchiveLimits) ([]File, error) {
	zr, err := gzip.NewReader(&capped{r: r, left: limits.Received})
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	tr := tar.NewReader(&capped{r: zr, left: limits.Unpacked})
	root, below := map[string][]byte{}, map[string][]byte{}
	found, entries, held := folder == "", 0, 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if entries++; entries > limits.Entries {
			return nil, ErrTooLarge
		}
		_, name, _ := strings.Cut(h.Name, "/")
		if name == "" || path.Clean(name) != strings.TrimSuffix(name, "/") {
			continue
		}
		into := root
		if folder != "" {
			if rest, ok := strings.CutPrefix(name, folder+"/"); ok {
				found, into, name = true, below, rest
			}
		}
		if h.Typeflag != tar.TypeReg || !Wanted(name) || len(into) >= 4*MaxFiles || held > 4*MaxTotalBytes {
			continue
		}
		// One byte over the bound tells that the file is too large.
		data, err := io.ReadAll(io.LimitReader(tr, MaxFileBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		held += len(data)
		into[name] = data
	}
	if !found {
		return nil, ErrNoFolder
	}
	if folder != "" {
		// A folder is looked at with what the root says, and its own files first. The other packages of the root are
		// not its own.
		maps.DeleteFunc(root, func(name string, _ []byte) bool { return path.Base(name) == "package.json" && name != "package.json" })
		maps.Copy(root, below)
	}
	out := make([]File, 0, len(root))
	for _, name := range sortedKeys(root) {
		out = append(out, File{Path: name, Data: root[name]})
	}
	return out, nil
}
