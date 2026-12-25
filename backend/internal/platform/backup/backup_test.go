package backup

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

const passphrase = "correct horse battery staple"

// cheap keeps scrypt from taking a second in each test.
var cheap = Lock{Passphrase: passphrase, WorkFactor: 4}

func dumpOf(size int) []byte {
	out := []byte(dumpMagic)
	for i := 0; len(out) < size; i++ {
		out = append(out, byte(i), byte(i>>8), byte(i>>16))
	}
	return out[:size]
}

func written(t *testing.T, dump []byte, files ...File) []byte {
	t.Helper()
	var out bytes.Buffer
	m := Manifest{CreatedAt: time.Unix(1_700_000_000, 0).UTC(), Host: "keelgate.example.com", Migrations: []int64{1, 2}}
	if err := Write(&out, cheap, m, files, bytes.NewReader(dump)); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type entry struct {
	mode fs.FileMode
	data string
}

func readAll(data []byte, pass string) (Manifest, map[string]entry, error) {
	got := map[string]entry{}
	m, err := Read(bytes.NewReader(data), pass, func(_ Manifest, name string, mode fs.FileMode, r io.Reader) error {
		body, err := io.ReadAll(r)
		got[name] = entry{mode, string(body)}
		return err
	})
	return m, got, err
}

func TestRoundTrip(t *testing.T) {
	// One byte into a third part.
	dump := dumpOf(2*partSize + 1)
	data := written(t, dump, File{Name: "registry/connection-secrets/a", Mode: 0o600, Data: []byte("sealed")}, File{Name: "registry/empty", Mode: 0o644})
	if bytes.Contains(data, []byte("sealed")) || bytes.Contains(data, []byte("keelgate.example.com")) {
		t.Error("the file holds its content in the clear")
	}
	m, got, err := readAll(data, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if m.Host != "keelgate.example.com" || !slices.Equal(m.Migrations, []int64{1, 2}) || m.CreatedAt.Unix() != 1_700_000_000 {
		t.Errorf("manifest = %+v", m)
	}
	if got["registry/connection-secrets/a"] != (entry{0o600, "sealed"}) || got["registry/empty"] != (entry{0o644, ""}) {
		t.Errorf("files = %v", got["registry/connection-secrets/a"])
	}
	joined := got["postgres/00000001.dump"].data + got["postgres/00000002.dump"].data + got["postgres/00000003.dump"].data
	if joined != string(dump) || len(got) != 5 {
		t.Errorf("%d entries, dump of %d bytes, want %d", len(got), len(joined), len(dump))
	}
}

func TestWrongPassphrase(t *testing.T) {
	data := written(t, dumpOf(100))
	for _, pass := range []string{"", "correct horse battery stapler"} {
		if _, got, err := readAll(data, pass); !errors.Is(err, ErrPassphrase) || len(got) != 0 {
			t.Errorf("passphrase %q: %v, %d entries read", pass, err, len(got))
		}
	}
	if err := Write(io.Discard, Lock{Passphrase: "short"}, Manifest{}, nil, bytes.NewReader(dumpOf(9))); !errors.Is(err, ErrWeakPassphrase) {
		t.Errorf("a short passphrase: %v", err)
	}
}

// A file cut at any place, or with one changed byte at any place, is refused. The steps are odd, so that they land in the
// header, in each kind of entry and at the end.
func TestDamagedFile(t *testing.T) {
	data := written(t, dumpOf(3000), File{Name: "registry/a", Mode: 0o600, Data: []byte("a")})
	refused := func(what string, at int, data []byte) {
		t.Helper()
		_, _, err := readAll(data, passphrase)
		if !errors.Is(err, ErrDamaged) && !errors.Is(err, ErrPassphrase) {
			t.Errorf("%s at %d of %d: %v", what, at, len(data), err)
		}
	}
	for at := 0; at < len(data); at += 97 {
		refused("cut", at, data[:at])
		changed := bytes.Clone(data)
		changed[at] ^= 1
		refused("changed", at, changed)
	}
	refused("cut", len(data)-1, data[:len(data)-1])
	refused("longer", len(data), append(bytes.Clone(data), 'x'))
	refused("text", 0, []byte("PGDMP not a backup"))
}

// encrypted wraps a tar that Write would not make.
func encrypted(t *testing.T, entries ...File) []byte {
	t.Helper()
	var out bytes.Buffer
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		t.Fatal(err)
	}
	recipient.SetWorkFactor(4)
	w, err := age.Encrypt(&out, recipient)
	if err != nil {
		t.Fatal(err)
	}
	archive := tar.NewWriter(w)
	for _, f := range entries {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: f.Name, Mode: int64(f.Mode), Size: int64(len(f.Data))}
		if err := errors.Join(archive.WriteHeader(header), second(archive.Write(f.Data))); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), w.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func second(_ int, err error) error { return err }

func TestArchivesWriteDoesNotMake(t *testing.T) {
	manifest := File{Name: manifestName, Data: []byte(`{"format":1}`)}
	for name, tc := range map[string]struct {
		entries []File
		want    error
	}{
		"empty":             {nil, ErrDamaged},
		"no sums":           {[]File{manifest, {Name: "postgres/00000001.dump", Data: []byte("PGDMP")}}, ErrDamaged},
		"wrong sums":        {[]File{manifest, {Name: sumsName, Data: []byte("x")}}, ErrDamaged},
		"no manifest":       {[]File{{Name: "registry/a"}, {Name: sumsName}}, ErrDamaged},
		"a newer format":    {[]File{{Name: manifestName, Data: []byte(`{"format":2}`)}}, ErrFormat},
		"a path outside":    {[]File{manifest, {Name: "registry/../../etc/passwd"}}, ErrDamaged},
		"an absolute path":  {[]File{manifest, {Name: "/etc/passwd"}}, ErrDamaged},
		"no format at all":  {[]File{{Name: manifestName, Data: []byte(`{}`)}}, ErrDamaged},
		"a special mode":    {[]File{manifest, {Name: "registry/a", Mode: 0o4755}}, ErrDamaged},
		"only the manifest": {[]File{manifest}, ErrDamaged},
	} {
		if _, _, err := readAll(encrypted(t, tc.entries...), passphrase); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestDumpThatIsNone(t *testing.T) {
	for _, dump := range []string{"", "PG", "ERROR: no such database"} {
		if err := Write(io.Discard, cheap, Manifest{}, nil, strings.NewReader(dump)); !errors.Is(err, ErrNoDump) {
			t.Errorf("dump %q: %v", dump, err)
		}
	}
	broken := errors.New("connection lost")
	if err := Write(io.Discard, cheap, Manifest{}, nil, io.MultiReader(bytes.NewReader(dumpOf(10)), failing{broken})); !errors.Is(err, broken) {
		t.Errorf("a dump that breaks off: %v", err)
	}
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

func put(t *testing.T, dir, name, content string, mode fs.FileMode) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), mode), os.Chmod(p, mode)); err != nil {
		t.Fatal(err)
	}
}

// What is staged changes nothing in use, and the swap leaves exactly the files of the backup.
func TestStageAndSwap(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, from, "tenants.yaml", "new", 0o644)
	put(t, from, "secrets/a", "new a", 0o600)
	put(t, from, "secrets/.tmp-a-123", "half", 0o600)
	files, err := ReadRoots([]Root{{"registry", from}})
	if err != nil || len(files) != 2 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	put(t, to, "tenants.yaml", "old", 0o644)
	put(t, to, "gone/b", "old b", 0o600)
	// An earlier restore stopped half way.
	put(t, to, stagedDir+"/leftover", "x", 0o600)
	put(t, to, replacedDir+"/leftover", "x", 0o600)
	roots := []Root{{"registry", to}}
	before, err := ReadRoots(roots)
	if err != nil {
		t.Fatal(err)
	}

	stage, err := NewStage(roots)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range append(files, File{Name: "postgres/00000001.dump", Data: []byte("PGDMP")}) {
		if err := stage.Add(f.Name, f.Mode, bytes.NewReader(f.Data)); err != nil {
			t.Fatal(err)
		}
	}
	if now, err := ReadRoots(roots); err != nil || Fingerprint(now) != Fingerprint(before) {
		t.Errorf("staging changed the files in use: %v, %v", now, err)
	}
	if err := Swap(roots); err != nil {
		t.Fatal(err)
	}
	after, err := ReadRoots(roots)
	if err != nil || Fingerprint(after) != Fingerprint(files) {
		t.Errorf("after the swap: %v, %v", after, err)
	}
	if left, err := filepath.Glob(filepath.Join(to, ".restore-*")); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
	if err := Swap(roots); err == nil {
		t.Error("a swap without staged files emptied the directory")
	}
}

func TestFingerprint(t *testing.T) {
	base := []File{{Name: "a", Mode: 0o600, Data: []byte("1")}}
	for _, other := range [][]File{
		{{Name: "b", Mode: 0o600, Data: []byte("1")}}, {{Name: "a", Mode: 0o644, Data: []byte("1")}}, {{Name: "a", Mode: 0o600, Data: []byte("2")}}, nil,
	} {
		if Fingerprint(other) == Fingerprint(base) {
			t.Errorf("%v has the fingerprint of %v", other, base)
		}
	}
}

func TestReadRootsRefusesALink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := ReadRoots([]Root{{"registry", dir}}); err == nil {
		t.Error("a link was read")
	}
}

func TestOtherKeys(t *testing.T) {
	key := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	sealed, err := SealKeys(map[string]string{"A": key(1), "B": key(2)})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range sealed {
		if strings.Contains(text, key(1)) || strings.Contains(text, key(2)) {
			t.Error("the sealed text holds the key")
		}
	}
	for _, tc := range []struct {
		keys map[string]string
		want []string
	}{
		{map[string]string{"A": key(1), "B": key(2)}, nil},
		{map[string]string{"A": key(1), "B": key(3)}, []string{"B"}},
		{map[string]string{"A": key(2), "B": key(1)}, []string{"A", "B"}},
		{map[string]string{"B": key(2)}, []string{"A"}},
	} {
		if got, err := OtherKeys(sealed, tc.keys); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("other keys = %v, %v, want %v", got, err, tc.want)
		}
	}
	if _, err := OtherKeys(sealed, map[string]string{"A": "not a key", "B": key(2)}); !errors.Is(err, ErrKey) || strings.Contains(err.Error(), "not a key") {
		t.Errorf("a malformed key: %v", err)
	}
}
