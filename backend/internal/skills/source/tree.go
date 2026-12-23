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
	OmittedNotText  = "not a text file"
	OmittedTooLarge = "over the size limit of a file"
	OmittedLink     = "a link"
)

// ErrTooLarge is a repository or archive past a read limit.
var ErrTooLarge = errors.New("over the size limit")

// File is one file of a repository or upload. Data is nil when Omitted says why.
type File struct {
	Size       int64
	Executable bool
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

// Rules say which file contents a reader keeps.
type Rules struct {
	// MaxFileBytes is the largest skill file. Zero is no cap.
	MaxFileBytes int64
	// IsText reports whether a path names a text file.
	IsText func(string) bool
}

// maxCatalogBytes bounds a catalog or plugin manifest, which lists hundreds of
// plugins and is not a skill file.
const maxCatalogBytes = 4 << 20

// limit returns the most bytes kept of the file at p, or why none are.
func (r Rules) limit(p string) (int64, string) {
	switch {
	case isManifest(p):
		return maxCatalogBytes, ""
	case path.Base(p) != SkillFileName && r.IsText != nil && !r.IsText(p):
		return 0, OmittedNotText
	}
	return r.MaxFileBytes, ""
}

// file builds the entry of p from its content, which was read in full.
func file(data []byte, executable bool) File {
	f := File{Size: int64(len(data)), Executable: executable}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		f.Omitted = OmittedNotText
		return f
	}
	f.Data = data
	return f
}
