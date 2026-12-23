package source

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"strings"
)

// TarLimits bound the read of a repository archive. Zero is no cap.
type TarLimits struct {
	// Received and Unpacked bound the compressed and decompressed stream.
	Received, Unpacked int64
	// Entries bounds the entries of the archive.
	Entries int
	// Kept bounds the file contents held in memory.
	Kept int64
}

// capped fails with ErrTooLarge once more than left bytes are read.
type capped struct {
	r    io.Reader
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.left -= int64(n); c.left < 0 {
		return 0, fmt.Errorf("%w: the archive is too large", ErrTooLarge)
	}
	return n, err
}

func capReader(r io.Reader, limit int64) io.Reader {
	if limit <= 0 {
		return r
	}
	return &capped{r: r, left: limit}
}

// ReadTarGz reads the gzip archive of a commit, whose entries sit below one
// top folder, and returns the files below folder. Links keep their path and no
// content. Nothing is written anywhere.
func ReadTarGz(r io.Reader, folder string, rules Rules, limits TarLimits) (Tree, error) {
	zr, err := gzip.NewReader(capReader(r, limits.Received))
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	tr := tar.NewReader(capReader(zr, limits.Unpacked))
	out := Tree{}
	var entries int
	var kept int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if entries++; limits.Entries > 0 && entries > limits.Entries {
			return nil, fmt.Errorf("%w: over %d entries", ErrTooLarge, limits.Entries)
		}
		_, name, _ := strings.Cut(h.Name, "/")
		if folder != "" {
			var below bool
			if name, below = strings.CutPrefix(name, folder+"/"); !below {
				continue
			}
		}
		clean, ok := CleanPath(name)
		if !ok || clean == "" || clean != name {
			continue
		}
		switch h.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			out[name] = File{Omitted: OmittedLink}
		case tar.TypeReg:
			limit, why := rules.limit(name)
			switch {
			case why != "":
				out[name] = File{Size: h.Size, Omitted: why}
			case limit > 0 && h.Size > limit:
				out[name] = File{Size: h.Size, Omitted: OmittedTooLarge}
			default:
				if kept += h.Size; limits.Kept > 0 && kept > limits.Kept {
					return nil, fmt.Errorf("%w: over %d bytes of text files", ErrTooLarge, limits.Kept)
				}
				data, err := io.ReadAll(tr)
				if err != nil {
					return nil, fmt.Errorf("read archive: %w", err)
				}
				out[name] = file(data, h.Mode&0o111 != 0)
			}
		}
	}
}
