// Package backup reads and writes the backup file of an install: a tar archive encrypted with a passphrase by age
// (scrypt and ChaCha20-Poly1305), so a changed or cut file does not open. The `age` program opens it as well:
//
//	manifest.json          when it was made, the migrations of its database, and texts sealed under the install's keys
//	registry/..., tls/...  files, with their modes
//	postgres/00000001.dump the output of pg_dump in the custom format, in parts to be joined in order
//	SHA256SUMS             the sums of everything before it, for `sha256sum -c`. It is last, so a file without it is not whole.
package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
)

// format is the layout of the archive. A reader refuses a higher one.
const format = 1

// Names in the archive.
const (
	manifestName = "manifest.json"
	sumsName     = "SHA256SUMS"
	// DumpDir holds the parts of the database dump.
	DumpDir = "postgres"
)

const (
	// partSize is the size of a part of the dump. The writer holds one in memory.
	partSize = 4 << 20
	// maxEntry bounds one entry, maxFiles and maxFileBytes the files beside the dump. All are read into memory.
	maxEntry     = 64 << 20
	maxFiles     = 100_000
	maxFileBytes = 512 << 20
	// MinPassphrase is the shortest passphrase a new backup accepts.
	MinPassphrase = 12
)

var (
	// ErrPassphrase is a passphrase that does not open the file.
	ErrPassphrase = errors.New("the passphrase does not open this file: it is another one, or the start of the file is damaged")
	// ErrDamaged is a file that was changed or cut, or is no backup.
	ErrDamaged = errors.New("the file is damaged, not whole, or not a backup")
	// ErrFormat is a file of a later layout.
	ErrFormat = errors.New("the file was made by a newer release, which this one cannot read")
	// ErrWeakPassphrase refuses a passphrase a machine guesses.
	ErrWeakPassphrase = fmt.Errorf("the passphrase needs %d characters or more", MinPassphrase)
	// ErrNoDump is a dump that does not start as pg_dump writes it.
	ErrNoDump = errors.New("the database dump is empty or not in the custom format of pg_dump")
)

// dumpMagic starts every dump in the custom format.
const dumpMagic = "PGDMP"

// Manifest describes a backup.
type Manifest struct {
	Format    int       `json:"format"`
	CreatedAt time.Time `json:"created_at"`
	Host      string    `json:"host"`
	Release   string    `json:"release"`
	// Migrations are the versions applied to the database in the file.
	Migrations []int64 `json:"migrations"`
	// Keys holds a known text sealed under each key of the install, by the name of the key.
	Keys map[string]string `json:"keys"`
}

// File is one file of the archive.
type File struct {
	Name string
	Mode fs.FileMode
	Data []byte
}

// Lock is what a new file is encrypted with.
type Lock struct {
	Passphrase string
	// WorkFactor is the base 2 logarithm of what one guess of the passphrase costs. Zero takes the default of age,
	// which is about a second.
	WorkFactor int
}

// Write writes the encrypted archive to w. Until it returns nil, what it wrote is not whole and does not open as one.
func Write(w io.Writer, lock Lock, m Manifest, files []File, dump io.Reader) error {
	if len(lock.Passphrase) < MinPassphrase {
		return ErrWeakPassphrase
	}
	recipient, err := age.NewScryptRecipient(lock.Passphrase)
	if err != nil {
		return fmt.Errorf("use the passphrase: %w", err)
	}
	if lock.WorkFactor > 0 {
		recipient.SetWorkFactor(lock.WorkFactor)
	}
	sealed, err := age.Encrypt(w, recipient)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	a := archive{tar: tar.NewWriter(sealed), at: m.CreatedAt}
	m.Format = format
	head, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the manifest: %w", err)
	}
	if err := a.add(File{Name: manifestName, Mode: 0o600, Data: head}); err != nil {
		return err
	}
	for _, f := range files {
		if err := a.add(f); err != nil {
			return err
		}
	}
	if err := a.addDump(dump); err != nil {
		return err
	}
	if err := a.add(File{Name: sumsName, Mode: 0o600, Data: a.sums.Bytes()}); err != nil {
		return err
	}
	if err := a.tar.Close(); err != nil {
		return fmt.Errorf("close the archive: %w", err)
	}
	if err := sealed.Close(); err != nil {
		return fmt.Errorf("finish the encryption: %w", err)
	}
	return nil
}

type archive struct {
	tar  *tar.Writer
	at   time.Time
	sums bytes.Buffer
}

func (a *archive) add(f File) error {
	header := &tar.Header{Typeflag: tar.TypeReg, Name: f.Name, Mode: int64(f.Mode.Perm()), Size: int64(len(f.Data)), ModTime: a.at}
	if err := a.tar.WriteHeader(header); err != nil {
		return fmt.Errorf("write %s: %w", f.Name, err)
	}
	if _, err := a.tar.Write(f.Data); err != nil {
		return fmt.Errorf("write %s: %w", f.Name, err)
	}
	sum := sha256.Sum256(f.Data)
	a.sums.WriteString(sumLine(sum[:], f.Name))
	return nil
}

func (a *archive) addDump(dump io.Reader) error {
	part := make([]byte, partSize)
	for n := 1; ; n++ {
		size, err := io.ReadFull(dump, part)
		if n == 1 && !bytes.HasPrefix(part[:size], []byte(dumpMagic)) {
			return errors.Join(ErrNoDump, notEOF(err))
		}
		if size > 0 {
			name := fmt.Sprintf("%s/%08d.dump", DumpDir, n)
			if addErr := a.add(File{Name: name, Mode: 0o600, Data: part[:size]}); addErr != nil {
				return addErr
			}
		}
		if err != nil {
			return notEOF(err)
		}
	}
}

// notEOF returns err unless it only says that the input ended.
func notEOF(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}

func sumLine(sum []byte, name string) string { return hex.EncodeToString(sum) + "  " + name + "\n" }

// Visit receives one entry of an archive. What it leaves unread is read and checked all the same.
type Visit func(m Manifest, name string, mode fs.FileMode, data io.Reader) error

// Read opens the archive in r and calls visit for each entry after the manifest, in the order of the archive. Only a
// nil error says that the file is whole, so a caller keeps what visit gave it aside until then.
func Read(r io.Reader, passphrase string, visit Visit) (Manifest, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return Manifest{}, ErrPassphrase
	}
	opened, err := age.Decrypt(r, identity)
	if errors.Is(err, age.ErrIncorrectIdentity) {
		return Manifest{}, ErrPassphrase
	}
	if err != nil {
		return Manifest{}, damaged(err)
	}
	plain := &damageReader{r: opened}
	o := opening{tar: tar.NewReader(plain), visit: visit}
	for done := false; !done; {
		if done, err = o.next(); err != nil {
			return o.manifest, err
		}
	}
	if _, err = o.tar.Next(); !errors.Is(err, io.EOF) {
		return o.manifest, damaged(errors.New("entries after the sums"))
	}
	// The end of the encrypted stream is what shows that nothing is cut off.
	if _, err = io.Copy(io.Discard, plain); err != nil {
		return o.manifest, err
	}
	if !o.dumped {
		return o.manifest, damaged(errors.New("no database"))
	}
	return o.manifest, nil
}

// opening is an archive while it is read.
type opening struct {
	tar      *tar.Reader
	visit    Visit
	manifest Manifest
	sums     strings.Builder
	dumped   bool
}

// next reads one entry. It reports true after the sums, which are the last one.
func (o *opening) next() (bool, error) {
	header, err := o.tar.Next()
	if err != nil {
		return false, damaged(err)
	}
	if err = checkHeader(header); err != nil {
		return false, err
	}
	if header.Name == sumsName {
		return true, checkSums(o.tar, o.sums.String())
	}
	sum := sha256.New()
	body := io.TeeReader(o.tar, sum)
	if o.manifest.Format == 0 {
		o.manifest, err = readManifest(header.Name, body)
	} else {
		err = o.visit(o.manifest, header.Name, fs.FileMode(header.Mode).Perm(), body) // #nosec G115 -- checkHeader bounds it
	}
	if err != nil {
		return false, err
	}
	if _, err = io.Copy(io.Discard, body); err != nil {
		return false, err
	}
	o.sums.WriteString(sumLine(sum.Sum(nil), header.Name))
	o.dumped = o.dumped || strings.HasPrefix(header.Name, DumpDir+"/")
	return false, nil
}

func checkHeader(h *tar.Header) error {
	if h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > maxEntry || h.Mode < 0 || h.Mode > 0o777 ||
		!fs.ValidPath(h.Name) || !filepath.IsLocal(h.Name) || h.Name == "." {
		return damaged(fmt.Errorf("entry %q", h.Name))
	}
	return nil
}

func readManifest(name string, body io.Reader) (Manifest, error) {
	if name != manifestName {
		return Manifest{}, damaged(errors.New("no manifest"))
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Format < 1 {
		return Manifest{}, damaged(errors.New("no manifest"))
	}
	if m.Format > format {
		return Manifest{}, ErrFormat
	}
	return m, nil
}

func checkSums(r io.Reader, want string) error {
	got, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if string(got) != want {
		return damaged(errors.New("the sums differ"))
	}
	return nil
}

func damaged(err error) error {
	if errors.Is(err, ErrDamaged) {
		return err
	}
	return fmt.Errorf("%w (%w)", ErrDamaged, err)
}

// damageReader marks a failure to decrypt, so that it differs from a failure to write what was read.
type damageReader struct{ r io.Reader }

func (d *damageReader) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = damaged(err)
	}
	return n, err
}
