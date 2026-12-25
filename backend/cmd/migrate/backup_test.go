package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/backup"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

const backupPassphrase = "correct horse battery staple"

func testKey(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

// install is one install as the backup command sees it: two volumes and .env.
type install struct {
	roots []backup.Root
	env   map[string]string
}

func newInstall(t *testing.T) *install {
	t.Helper()
	in := &install{env: map[string]string{
		"KEELGATE_HOST": "keelgate.example.com", "KEELGATE_TAG": "v1.2.3",
		"KEELGATE_SECRETS_ENCRYPTION_KEY": testKey(1), "KEELGATE_TRIGGERS_ENCRYPTION_KEY": testKey(2),
	}}
	for _, r := range backupRoots {
		in.roots = append(in.roots, backup.Root{Name: r.Name, Dir: t.TempDir()})
	}
	in.put(t, 0, "tenants.yaml", "version: \"v1\"\ntenants: []\n")
	return in
}

func (in *install) put(t *testing.T, root int, name, content string) {
	t.Helper()
	p := filepath.Join(in.roots[root].Dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// run runs one command. It returns the standard output and the messages.
func (in *install) run(stdin string, args ...string) (string, string, error) {
	var out, messages bytes.Buffer
	tool := &backupTool{
		roots: in.roots, getenv: func(k string) string { return in.env[k] }, in: bufio.NewReader(strings.NewReader(stdin)),
		stdout: &out, stderr: &messages, now: time.Now, workFactor: 4,
	}
	err := tool.run(args)
	return out.String(), messages.String(), err
}

func tlsLine(t *testing.T) string {
	t.Helper()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, name := range []string{"tls.pem", "tls.pem.key", "other"} {
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(name)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(out.Bytes())
}

// allVersions is every migration of this binary, as the script passes them.
func allVersions(t *testing.T) string {
	t.Helper()
	known, err := knownVersions()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for v := range known {
		out = append(out, strconv.FormatInt(v, 10))
	}
	return strings.Join(out, ",")
}

const testDump = "PGDMP the database"

// create makes a backup file of the install.
func (in *install) create(t *testing.T, versions string) string {
	t.Helper()
	fingerprint, _, err := in.run("", "fingerprint")
	if err != nil {
		t.Fatal(err)
	}
	stdin := backupPassphrase + "\n" + tlsLine(t) + "\n" + testDump + "\n" + dumpDone + "\n"
	file, _, err := in.run(stdin, "create", strings.TrimSpace(fingerprint), versions)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestBackupAndRestoreElsewhere(t *testing.T) {
	source := newInstall(t)
	source.put(t, 0, "connections/acme/github.yaml", "github")
	source.put(t, 1, "acme.ca.key", "key of the CA")
	// The backup before this one.
	source.put(t, 0, platformsettings.LastBackupName, `{"at":"2020-01-01T00:00:00Z"}`)
	file := backupPassphrase + "\n" + source.create(t, allVersions(t))

	target := newInstall(t)
	target.put(t, 0, "platform.json", "{}")
	if _, _, err := target.run(file, "verify"); err != nil {
		t.Errorf("verify: %v", err)
	}
	out, messages, err := target.run(file, "check")
	if err != nil {
		t.Fatalf("check: %v\n%s", err, messages)
	}
	if !strings.Contains(out, "keelgate.example.com") || !strings.Contains(out, "v1.2.3") || strings.Contains(out, "Note") {
		t.Errorf("check says %q", out)
	}
	for name, want := range map[string]string{"postgres": testDump, "tls/tls.crt": "tls.pem", "tls/tls.key": "tls.pem.key"} {
		if out, _, err := target.run(file, "cat", name); err != nil || out != want {
			t.Errorf("cat %s = %q, %v, want %q", name, out, err, want)
		}
	}
	if _, _, err := target.run(file, "cat", "tls/none"); err == nil {
		t.Error("cat of a file that is not there succeeds")
	}
	if _, _, err := target.run(file, "stage"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := target.run("", "swap"); err != nil {
		t.Fatal(err)
	}
	// The note names the restored backup, and everything else is as it was.
	note := filepath.Join(target.roots[0].Dir, platformsettings.LastBackupName)
	last, err := platformsettings.ReadLastBackup(note)
	if err != nil || last == nil || time.Since(*last.At) > time.Hour {
		t.Errorf("last backup after the restore = %+v, %v", last, err)
	}
	if err := errors.Join(os.Remove(note), os.Remove(filepath.Join(source.roots[0].Dir, platformsettings.LastBackupName))); err != nil {
		t.Fatal(err)
	}
	want, _, _ := source.run("", "fingerprint")
	if got, _, err := target.run("", "fingerprint"); err != nil || got != want {
		t.Errorf("the restored files have the fingerprint %q, %v, want %q", got, err, want)
	}
}

func TestCheckRefuses(t *testing.T) {
	source := newInstall(t)
	file := source.create(t, allVersions(t))
	newer := source.create(t, "20260910000001,99990101000000")
	for _, tc := range []struct {
		name    string
		file    string
		pass    string
		change  func(*testing.T, *install)
		flags   []string
		want    error
		message string
	}{
		{name: "nothing", file: file},
		{name: "a wrong passphrase", file: file, pass: "wrong horse battery staple", want: backup.ErrPassphrase},
		{name: "a cut file", file: file[:len(file)-20], want: backup.ErrDamaged},
		{name: "a newer schema", file: newer, want: errRefused, message: "99990101000000"},
		{name: "a newer schema with every flag", file: newer, flags: []string{"--replace", "--lost-keys"}, want: errRefused, message: "v1.2.3"},
		{name: "a tenant", file: file, want: errRefused, message: "registry/tenants.yaml", change: func(t *testing.T, in *install) {
			in.put(t, 0, "tenants.yaml", "tenants:\n- id: acme\n")
		}},
		{name: "a tenant CA", file: file, want: errRefused, message: "tenant-ca/acme.ca.key", change: func(t *testing.T, in *install) {
			in.put(t, 1, "acme.ca.key", "k")
		}},
		{name: "a tenant with --replace", file: file, flags: []string{"--replace"}, change: func(t *testing.T, in *install) {
			in.put(t, 1, "acme.ca.key", "k")
		}},
		{name: "another secrets key", file: file, flags: []string{"--replace"}, want: errRefused, message: "KEELGATE_SECRETS_ENCRYPTION_KEY", change: func(_ *testing.T, in *install) {
			in.env["KEELGATE_SECRETS_ENCRYPTION_KEY"] = testKey(9)
		}},
		{name: "another triggers key", file: file, want: errRefused, message: "KEELGATE_TRIGGERS_ENCRYPTION_KEY", change: func(_ *testing.T, in *install) {
			in.env["KEELGATE_TRIGGERS_ENCRYPTION_KEY"] = testKey(9)
		}},
		{name: "another key with --lost-keys", file: file, flags: []string{"--lost-keys"}, change: func(_ *testing.T, in *install) {
			in.env["KEELGATE_TRIGGERS_ENCRYPTION_KEY"] = testKey(9)
		}},
		{name: "an unknown flag", file: file, flags: []string{"--force"}, want: errBackupUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := newInstall(t)
			if tc.change != nil {
				tc.change(t, target)
			}
			pass := tc.pass
			if pass == "" {
				pass = backupPassphrase
			}
			before, _, _ := target.run("", "fingerprint")
			out, messages, err := target.run(pass+"\n"+tc.file, append([]string{"check"}, tc.flags...)...)
			if !errors.Is(err, tc.want) || !strings.Contains(messages, tc.message) {
				t.Errorf("err = %v, messages %q", err, messages)
			}
			if all := out + messages; strings.Contains(all, testKey(1)) || strings.Contains(all, testKey(9)) || strings.Contains(all, backupPassphrase) {
				t.Errorf("a key or the passphrase is printed: %q", all)
			}
			if after, _, _ := target.run("", "fingerprint"); after != before {
				t.Error("the check changed a file")
			}
		})
	}
}

// Nothing that ends early passes for a whole backup.
func TestCreateRefuses(t *testing.T) {
	in := newInstall(t)
	fingerprint, _, err := in.run("", "fingerprint")
	if err != nil {
		t.Fatal(err)
	}
	fingerprint = strings.TrimSpace(fingerprint)
	head := backupPassphrase + "\n\n"
	for name, tc := range map[string]struct {
		stdin, fingerprint, versions string
		want                         error
	}{
		"pg_dump cut off":     {head + testDump, fingerprint, "1", errCut},
		"pg_dump not started": {head, fingerprint, "1", errCut},
		"half the last line":  {head + testDump + "\n" + dumpDone, fingerprint, "1", errCut},
		"no dump":             {head + "\n" + dumpDone + "\n", fingerprint, "1", backup.ErrNoDump},
		"a changed registry":  {head + testDump + "\n" + dumpDone + "\n", "other", "1", errChanged},
		"a short passphrase":  {"short\n\n" + testDump + "\n" + dumpDone + "\n", fingerprint, "1", backup.ErrWeakPassphrase},
	} {
		if _, _, err := in.run(tc.stdin, "create", tc.fingerprint, tc.versions); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if _, _, err := in.run(head+testDump+"\n"+dumpDone+"\n", "create", fingerprint, ""); err == nil {
		t.Error("a database without migrations is backed up")
	}
	delete(in.env, "KEELGATE_TRIGGERS_ENCRYPTION_KEY")
	if _, _, err := in.run(head+testDump+"\n"+dumpDone+"\n", "create", fingerprint, "1"); !errors.Is(err, backup.ErrKey) {
		t.Errorf("without a key: %v", err)
	}
}

func TestBackupMainExitCodes(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{{nil, 2}, {[]string{"restore"}, 2}, {[]string{"verify"}, 1}} {
		if got := backupMain(tc.args, os.Getenv, strings.NewReader("a passphrase\nno backup"), io.Discard, io.Discard); got != tc.want {
			t.Errorf("exit code of %q = %d, want %d", tc.args, got, tc.want)
		}
	}
}

// The dump comes out unchanged, whatever the sizes of the reads, and without its last line.
func TestFinishedReader(t *testing.T) {
	for _, size := range []int{1, 24, 25, 26, 64 << 10, 200_001} {
		dump := bytes.Repeat([]byte("\nkeelgate"), size/9+1)[:size]
		in := io.MultiReader(bytes.NewReader(dump), strings.NewReader("\nkeelgate-dump"), strings.NewReader("-complete\n"))
		got, err := io.ReadAll(&finishedReader{r: in})
		if err != nil || !slices.Equal(got, dump) {
			t.Errorf("%d bytes became %d, %v", size, len(got), err)
		}
	}
}
