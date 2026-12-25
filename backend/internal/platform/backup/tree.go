package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Folders of a restore inside each directory. A rename needs them on the same volume.
const (
	stagedDir   = ".restore-new"
	replacedDir = ".restore-old"
)

// ErrTooLarge is a directory with more than a backup takes.
var ErrTooLarge = fmt.Errorf("more than %d files or %d MB", maxFiles, maxFileBytes>>20)

// Root is a directory of the install and its name in the archive.
type Root struct{ Name, Dir string }

// ReadRoots returns every file of the roots in a fixed order. Temporary files of a writer and what a restore left are
// not part of it. A file that goes while it reads is an error: the caller reads again.
func ReadRoots(roots []Root) ([]File, error) {
	var out []File
	for _, root := range roots {
		files, err := readRoot(root)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", root.Name, err)
		}
		out = append(out, files...)
	}
	return out, nil
}

func readRoot(root Root) ([]File, error) {
	dir, err := os.OpenRoot(root.Dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	var out []File
	total := int64(0)
	err = fs.WalkDir(dir.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (p == stagedDir || p == replacedDir):
			return fs.SkipDir
		case d.IsDir() || strings.HasPrefix(d.Name(), ".tmp-"):
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		if total += info.Size(); total > maxFileBytes || info.Size() > maxEntry || len(out) >= maxFiles {
			return ErrTooLarge
		}
		data, err := dir.ReadFile(p)
		if err != nil {
			return err
		}
		out = append(out, File{Name: path.Join(root.Name, p), Mode: info.Mode().Perm(), Data: data})
		return nil
	})
	return out, err
}

// Fingerprint is a hash of the names, modes and contents of files. Two that are equal hold the same.
func Fingerprint(files []File) string {
	sum := sha256.New()
	for _, f := range files {
		body := sha256.Sum256(f.Data)
		fmt.Fprintf(sum, "%q %o %x\n", f.Name, f.Mode, body)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// Stage writes the files of the archive that belong to a root into a folder beside the ones in use. Nothing in use
// changes. What an earlier restore left is removed first.
type Stage struct{ roots []Root }

// NewStage prepares the roots.
func NewStage(roots []Root) (*Stage, error) {
	for _, root := range roots {
		for _, dir := range []string{stagedDir, replacedDir} {
			if err := os.RemoveAll(filepath.Join(root.Dir, dir)); err != nil {
				return nil, fmt.Errorf("remove what an earlier restore left: %w", err)
			}
		}
		if err := os.Mkdir(filepath.Join(root.Dir, stagedDir), 0o700); err != nil {
			return nil, fmt.Errorf("prepare %s: %w", root.Name, err)
		}
	}
	return &Stage{roots: roots}, nil
}

// Add stages one entry of the archive. An entry of no root is left alone.
func (s *Stage) Add(name string, mode fs.FileMode, data io.Reader) error {
	for _, root := range s.roots {
		rel, ok := strings.CutPrefix(name, root.Name+"/")
		if !ok {
			continue
		}
		target := filepath.Join(root.Dir, stagedDir, filepath.FromSlash(rel))
		// The services read these folders, and the owner-only files in them keep their mode.
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { // #nosec G301 -- as the registry writer makes them
			return fmt.Errorf("stage %s: %w", name, err)
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
		_, err = io.Copy(f, data)
		if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
	}
	return nil
}

// Swap puts the staged files of every root in the place of the present ones, with renames only. After a stop in
// between, stage and swap again.
func Swap(roots []Root) error {
	for _, root := range roots {
		if _, err := os.Stat(filepath.Join(root.Dir, stagedDir)); err != nil {
			return fmt.Errorf("nothing is staged for %s: %w", root.Name, err)
		}
	}
	for _, root := range roots {
		staged, replaced := filepath.Join(root.Dir, stagedDir), filepath.Join(root.Dir, replacedDir)
		if err := os.Mkdir(replaced, 0o700); err != nil {
			return fmt.Errorf("replace %s: %w", root.Name, err)
		}
		if err := moveAll(root.Dir, replaced); err != nil {
			return fmt.Errorf("replace %s: %w", root.Name, err)
		}
		if err := moveAll(staged, root.Dir); err != nil {
			return fmt.Errorf("replace %s: %w", root.Name, err)
		}
		if err := errors.Join(os.RemoveAll(staged), os.RemoveAll(replaced)); err != nil {
			return fmt.Errorf("tidy %s: %w", root.Name, err)
		}
	}
	return nil
}

// moveAll moves what from holds into to, without the folders of a restore.
func moveAll(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == stagedDir || e.Name() == replacedDir {
			continue
		}
		if err := os.Rename(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
