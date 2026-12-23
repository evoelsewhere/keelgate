package source

import (
	"bytes"
	"errors"
	"path"
	"strings"
	"unicode/utf8"
)

// SkillFileName is the file that makes a folder a skill.
const SkillFileName = "SKILL.md"

// Why a file is in a Tree without its content.
const (
	// OmittedNotRead is a file a reader listed and was not asked to hold.
	OmittedNotRead  = "not read"
	OmittedTooLarge = "over the size limit of a file"
	OmittedLink     = "a link"
)

// ErrTooLarge is a repository or archive past a read limit.
var ErrTooLarge = errors.New("over the size limit")

// File is one file of a repository or upload. Data is nil when Omitted says why.
// Binary says the content is not text.
type File struct {
	Size       int64
	Executable bool
	Binary     bool
	Data       []byte
	Omitted    string
}

// Tree is the files of a repository or upload by slash-separated path.
type Tree map[string]File

// Sub returns the files below folder, their paths relative to it. "" is the
// whole tree.
func (t Tree) Sub(folder string) Tree {
	if folder == "" {
		return t
	}
	out := Tree{}
	for p, f := range t {
		if rel, ok := strings.CutPrefix(p, folder+"/"); ok {
			out[rel] = f
		}
	}
	return out
}

// Rules say which file contents a reader keeps. A file that is not kept stays
// in the tree, so that it can be listed, with Omitted saying why.
type Rules struct {
	// MaxFileBytes is the largest file. Zero is no cap.
	MaxFileBytes int64
	// Keep limits the paths whose contents are held. Nil holds all.
	Keep func(path string) bool
	// TextOnly holds text only, which is enough to find what a repository
	// offers without holding all of it.
	TextOnly bool
	// IsText reports whether a path names a text file. It is used with TextOnly.
	IsText func(string) bool
}

// maxCatalogBytes bounds a catalog or plugin manifest, which lists hundreds of
// plugins and is not a skill file.
const maxCatalogBytes = 4 << 20

// limit returns the most bytes kept of the file at p, or why none are.
func (r Rules) limit(p string) (int64, string) {
	if r.Keep != nil && !r.Keep(p) {
		return 0, OmittedNotRead
	}
	switch {
	case isManifest(p):
		return maxCatalogBytes, ""
	case r.TextOnly && path.Base(p) != SkillFileName && r.IsText != nil && !r.IsText(p):
		return 0, OmittedNotRead
	}
	return r.MaxFileBytes, ""
}

// file builds the entry of a file from its content, which was read in full.
func (r Rules) file(data []byte, executable bool) File {
	f := File{Size: int64(len(data)), Executable: executable, Binary: isBinary(data)}
	if f.Binary && r.TextOnly {
		f.Omitted = OmittedNotRead
		return f
	}
	f.Data = data
	return f
}

func isBinary(data []byte) bool { return !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 }

func hasShebang(data []byte) bool { return bytes.HasPrefix(data, []byte("#!")) }
