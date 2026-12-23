package source

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrUnsafeArchive is an upload with an entry that is refused.
var ErrUnsafeArchive = errors.New("unsafe archive")

// UploadLimits bound an upload. Zero is no cap.
type UploadLimits struct {
	Received, Unpacked int64
	Entries            int
	// Ratio bounds the unpacked bytes per packed byte.
	Ratio int64
}

// DefaultUploadLimits are the limits of docs/adr/2026-12-23-skill-import-and-upload.md, section 5.
var DefaultUploadLimits = UploadLimits{Received: 32 << 20, Unpacked: 64 << 20, Entries: 5000, Ratio: 100}

// ratioFloor is the size below which a high ratio costs nothing: a small file
// of repeated text packs far better than 100 to 1.
const ratioFloor = 1 << 20

// packagingDirs are folders that packaging tools leave behind.
var packagingDirs = []string{"__pycache__", "node_modules", ".git", "__MACOSX"}

// packagingFiles are files that desktop systems leave behind.
var packagingFiles = []string{".DS_Store", "Thumbs.db", "desktop.ini"}

func packaging(name string) bool {
	parts := strings.Split(name, "/")
	for _, p := range parts[:len(parts)-1] {
		if slices.Contains(packagingDirs, p) {
			return true
		}
	}
	return slices.Contains(packagingFiles, parts[len(parts)-1])
}

// uploadPath returns name as a path inside the upload.
func uploadPath(name string) (string, error) {
	clean, ok := CleanPath(name)
	if !ok || clean == "" || clean != name || strings.Contains(name, ":") || !printable(name) {
		return "", fmt.Errorf("%w: %q is not a path inside the upload", ErrUnsafeArchive, name)
	}
	return clean, nil
}

// printable reports a name that is text without control characters, which could
// forge lines where the name is written.
func printable(name string) bool {
	return utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}

// checkFolders refuses an upload with a file at the path of a folder, which
// cannot be written anywhere. Names that differ in case only are one.
func checkFolders(t Tree) error {
	files := map[string]bool{}
	for p := range t {
		files[strings.ToLower(p)] = true
	}
	for p := range t {
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if files[strings.ToLower(dir)] {
				return fmt.Errorf("%w: %q is a file and a folder", ErrUnsafeArchive, dir)
			}
		}
	}
	return nil
}

// ReadZip reads an uploaded ZIP file into memory. It refuses paths that leave
// the archive, links, devices, encrypted entries and repeated names, and stops
// at the limits.
func ReadZip(data []byte, rules Rules, limits UploadLimits) (Tree, error) {
	if limits.Received > 0 && int64(len(data)) > limits.Received {
		return nil, fmt.Errorf("%w: the upload is over %d bytes", ErrTooLarge, limits.Received)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a ZIP file", ErrUnsafeArchive)
	}
	if limits.Entries > 0 && len(zr.File) > limits.Entries {
		return nil, fmt.Errorf("%w: over %d entries", ErrTooLarge, limits.Entries)
	}
	out := Tree{}
	seen := map[string]bool{}
	var unpacked, packed int64
	for _, e := range zr.File {
		mode := e.Mode()
		isDir := mode.IsDir()
		name, err := uploadPath(strings.TrimSuffix(e.Name, "/"))
		if err != nil {
			return nil, err
		}
		if err = checkZipEntry(mode, e.Flags, name, seen[strings.ToLower(name)]); err != nil {
			return nil, err
		}
		seen[strings.ToLower(name)] = true
		if isDir || packaging(name) {
			continue
		}
		content, err := readZipContent(e, name, unpacked, limits.Unpacked)
		if err != nil {
			return nil, err
		}
		unpacked += int64(len(content))
		packed += int64(e.CompressedSize64) // #nosec G115 -- a size past int64 only tightens the ratio check
		if limits.Ratio > 0 && unpacked > ratioFloor && unpacked/limits.Ratio > max(packed, 1) {
			return nil, fmt.Errorf("%w: it unpacks to more than %d times its size", ErrTooLarge, limits.Ratio)
		}
		out[name] = entry(name, content, zipExecutable(e, content), rules)
	}
	return out, checkFolders(out)
}

// checkZipEntry refuses a link, a device, an encrypted entry and a repeated name.
func checkZipEntry(mode fs.FileMode, flags uint16, name string, repeated bool) error {
	switch {
	case mode&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: %q is a link", ErrUnsafeArchive, name)
	case !mode.IsDir() && !mode.IsRegular():
		return fmt.Errorf("%w: %q is not a regular file", ErrUnsafeArchive, name)
	case flags&0x1 != 0:
		return fmt.Errorf("%w: %q is encrypted", ErrUnsafeArchive, name)
	case repeated:
		return fmt.Errorf("%w: %q appears twice", ErrUnsafeArchive, name)
	}
	return nil
}

// readZipContent reads an entry after unpacked bytes of the maxUnpacked allowed. The declared sizes are not
// trusted: the read stops one byte past what the limit still allows.
func readZipContent(e *zip.File, name string, unpacked, maxUnpacked int64) ([]byte, error) {
	left := int64(1) << 62
	if maxUnpacked > 0 {
		left = maxUnpacked - unpacked
	}
	content, err := readEntry(e, left+1)
	if err != nil {
		return nil, fmt.Errorf("%w: %q cannot be read", ErrUnsafeArchive, name)
	}
	if int64(len(content)) > left {
		return nil, fmt.Errorf("%w: over %d bytes unpacked", ErrTooLarge, maxUnpacked)
	}
	return content, nil
}

func readEntry(e *zip.File, limit int64) ([]byte, error) {
	r, err := e.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(io.LimitReader(r, limit))
}

// The systems of a ZIP entry that record unix modes.
const (
	zipUnix  = 3
	zipMacOS = 19
)

// zipExecutable reads the executable bit of an entry. An entry made without
// unix modes, as on Windows, is told by its first line.
func zipExecutable(e *zip.File, content []byte) bool {
	system := e.CreatorVersion >> 8
	if (system == zipUnix || system == zipMacOS) && (e.ExternalAttrs>>16)&0o777 != 0 {
		return e.Mode()&0o111 != 0
	}
	return hasShebang(content)
}

// entry applies rules to a file read from an upload.
func entry(name string, content []byte, executable bool, rules Rules) File {
	limit, why := rules.limit(name)
	switch {
	case why != "":
		return File{Size: int64(len(content)), Omitted: why}
	case limit > 0 && int64(len(content)) > limit:
		return File{Size: int64(len(content)), Omitted: OmittedTooLarge}
	}
	return rules.file(content, executable)
}

// UploadedFile is one file of an uploaded folder.
type UploadedFile struct {
	Name string
	Data []byte
}

// ReadFiles reads an uploaded folder under the rules of ReadZip.
func ReadFiles(files []UploadedFile, rules Rules, limits UploadLimits) (Tree, error) {
	if limits.Entries > 0 && len(files) > limits.Entries {
		return nil, fmt.Errorf("%w: over %d files", ErrTooLarge, limits.Entries)
	}
	out := Tree{}
	seen := map[string]bool{}
	var total int64
	for _, f := range files {
		name, err := uploadPath(f.Name)
		if err != nil {
			return nil, err
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("%w: %q appears twice", ErrUnsafeArchive, name)
		}
		seen[strings.ToLower(name)] = true
		if total += int64(len(f.Data)); limits.Received > 0 && total > limits.Received {
			return nil, fmt.Errorf("%w: the upload is over %d bytes", ErrTooLarge, limits.Received)
		}
		if !packaging(name) {
			// A folder upload has no modes, so a script is told by its first line.
			out[name] = entry(name, f.Data, hasShebang(f.Data), rules)
		}
	}
	return out, checkFolders(out)
}
