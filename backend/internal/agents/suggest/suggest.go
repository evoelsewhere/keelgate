// Package suggest reads the files of a repository and says which sandbox image, software and size its environment
// needs (docs/adr/2026-12-23-environment-software-and-sizes.md, D9). Every file is hostile input: nothing is run,
// no alias is expanded, and only short cleaned names of a file are repeated.
package suggest

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// The bounds of what is read.
const (
	// MaxFileBytes bounds one file, and MaxTotalBytes all of them.
	MaxFileBytes  = 256 << 10
	MaxTotalBytes = 2 << 20
	// MaxFiles bounds the files that are read.
	MaxFiles = 40
	// maxNotes bounds each list of the answer.
	maxNotes = 30
	// maxName bounds a name that is repeated from a file.
	maxName = 80
)

// packageFile is read at the root and in the workspaces below it.
const packageFile = "package.json"

// File is one file of the repository, its path below the folder that is looked at.
type File struct {
	Path string
	Data []byte
}

// Choice is one thing that is suggested, why, and the file that says so.
type Choice struct {
	Name    string `json:"name"`
	Label   string `json:"label,omitempty"`
	Version string `json:"version,omitempty"`
	Reason  string `json:"reason"`
	File    string `json:"file,omitempty"`
}

// Note is something the repository needs that is not suggested, or a hint.
type Note struct {
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
	File string `json:"file,omitempty"`
}

// Result is what the files ask for. Nothing of it is saved.
type Result struct {
	SandboxImage *Choice  `json:"sandbox_image,omitempty"`
	Software     []Choice `json:"software"`
	Size         *Choice  `json:"size,omitempty"`
	Template     *Choice  `json:"template,omitempty"`
	// Missing is what the files name that the catalog does not have.
	Missing []Note `json:"missing"`
	Hints   []Note `json:"hints"`
	// Files are the files that were read.
	Files []string `json:"files"`
}

// Wanted reports a file that is read, by its path below the folder. A package.json below the folder is read for the
// workspaces of a monorepo.
func Wanted(name string) bool {
	dir, base := path.Split(name)
	switch dir {
	case "":
		return rootFiles[base] || strings.HasPrefix(base, "playwright.config.")
	case ".devcontainer/":
		return base == "devcontainer.json"
	}
	return base == packageFile && strings.Count(name, "/") <= 2 && !strings.Contains("/"+dir, "/node_modules/")
}

var rootFiles = map[string]bool{
	"compose.yaml": true, "compose.yml": true, "docker-compose.yaml": true, "docker-compose.yml": true,
	packageFile: true, "pnpm-workspace.yaml": true, ".nvmrc": true, ".node-version": true, "go.mod": true,
	"pyproject.toml": true, "requirements.txt": true, ".python-version": true, "pom.xml": true, "build.gradle": true,
	"build.gradle.kts": true, "Cargo.toml": true, "rust-toolchain": true, "rust-toolchain.toml": true,
	"composer.json": true, "Gemfile": true, ".ruby-version": true, "global.json": true, ".devcontainer.json": true,
}

// text decodes a file as UTF-8 or as UTF-16 with its mark. ok is false for anything else.
func text(data []byte) (string, bool) {
	if order := utf16Order(data); order != nil {
		units := make([]uint16, (len(data)-2)/2)
		for i := range units {
			units[i] = order.Uint16(data[2+2*i:])
		}
		return string(utf16.Decode(units)), true
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return string(data), true
}

func utf16Order(data []byte) binary.ByteOrder {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return binary.BigEndian
	}
	return nil
}

// Clean makes a name of a file fit to show: no control or format characters, and short.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
	if r := []rune(strings.TrimSpace(s)); len(r) > maxName {
		return string(r[:maxName]) + "..."
	}
	return strings.TrimSpace(s)
}

// sortedFiles are the files that are read, by path, within the bounds. The rest is named in skipped.
func sortedFiles(files []File) (read map[string]string, skipped []Note) {
	files = slices.Clone(files)
	// Root files first, so that the workspaces cannot crowd them out.
	slices.SortStableFunc(files, func(a, b File) int {
		return cmp.Or(cmp.Compare(strings.Count(a.Path, "/"), strings.Count(b.Path, "/")), cmp.Compare(a.Path, b.Path))
	})
	read = map[string]string{}
	total := 0
	for _, f := range files {
		if !Wanted(f.Path) {
			continue
		}
		name := Clean(f.Path)
		switch content, ok := text(f.Data); {
		case len(f.Data) > MaxFileBytes:
			skipped = append(skipped, Note{Text: "Not read: it is over 256 KiB.", File: name})
		case len(read) >= MaxFiles || total+len(f.Data) > MaxTotalBytes:
			skipped = append(skipped, Note{Text: "Not read: too many files.", File: name})
		case !ok:
			skipped = append(skipped, Note{Text: "Not read: it is not text in UTF-8.", File: name})
		default:
			read[f.Path] = content
			total += len(f.Data)
		}
	}
	return read, skipped
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
