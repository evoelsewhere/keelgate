package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/backup"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

const backupUsage = `usage: migrate backup <command>
The first line of the standard input is the passphrase, except for fingerprint, swap and record. The backup file follows it.
  fingerprint            print a hash of the registry and the tenant CAs
  create <fingerprint> <migrations>
                         write a backup. The input goes on with a line of base64 (a tar with tls.pem and tls.pem.key,
                         or nothing), the output of pg_dump -Fc and the line ` + dumpDone + `
  verify                 read the whole file
  check [--replace] [--lost-keys]
                         read the whole file and say whether it can be restored here
  cat <name>             print one file of the backup, or the parts of a folder joined
  stage                  write the registry and the tenant CAs beside the ones in use
  swap                   put the staged files in their place
  record <time>          note for the settings of the console that a backup was made, as 20261225T030000Z`

// dumpDone follows a dump that pg_dump finished. Without it the dump was cut off.
const dumpDone = "keelgate-dump-complete"

// exitChanged asks the script to start the backup again.
const exitChanged = 3

// maxLine bounds a line of the input before the file or the dump. The certificate chain is the longest.
const maxLine = 1 << 20

var (
	errBackupUsage = errors.New("wrong arguments")
	// errChanged is a registry or a tenant CA written while the dump took its snapshot.
	errChanged = errors.New("the registry or a tenant CA changed while the backup started")
	errCut     = errors.New("pg_dump did not finish, or a migration ran during the backup")
	errRefused = errors.New("the backup is not restored, and nothing was changed")
)

// installKeys are the keys of .env without which a part of the database does not open, and what that part is.
var installKeys = []struct{ name, opens string }{
	{"KEELGATE_SECRETS_ENCRYPTION_KEY", "the credentials saved in the console: model providers, integrations, connections, MCP servers"},
	{"KEELGATE_TRIGGERS_ENCRYPTION_KEY", "the signing secrets of webhook sources"},
}

// backupRoots are the volumes a backup holds, where compose.yaml mounts them into the backup service.
var backupRoots = []backup.Root{{Name: "registry", Dir: "/data/registry"}, {Name: "tenant-ca", Dir: "/data/tenant-ca"}}

// tlsFiles are the certificate and key of the ingress, by their name in its container.
var tlsFiles = map[string]backup.File{
	"tls.pem":     {Name: "tls/tls.crt", Mode: 0o644},
	"tls.pem.key": {Name: "tls/tls.key", Mode: 0o600},
}

// backupTool is one command with what it reads and writes.
type backupTool struct {
	roots          []backup.Root
	getenv         func(string) string
	in             *bufio.Reader
	stdout, stderr io.Writer
	now            func() time.Time
	// workFactor makes the encryption cheap in tests.
	workFactor int
}

func backupMain(args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	t := &backupTool{
		roots: backupRoots, getenv: getenv, in: bufio.NewReaderSize(stdin, 64<<10), stdout: stdout, stderr: stderr, now: time.Now,
	}
	err := t.run(args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errBackupUsage):
		fmt.Fprintln(stderr, backupUsage)
		return 2
	}
	fmt.Fprintln(stderr, "backup:", err)
	if errors.Is(err, errChanged) {
		return exitChanged
	}
	return 1
}

func (t *backupTool) run(args []string) error {
	if len(args) == 0 {
		return errBackupUsage
	}
	command, args := args[0], args[1:]
	if command == "check" {
		return t.check(args)
	}
	c, ok := map[string]struct {
		args int
		run  func() error
	}{
		"fingerprint": {0, t.fingerprint},
		"create":      {2, func() error { return t.create(args[0], args[1]) }},
		"verify":      {0, t.verify},
		"cat":         {1, func() error { return t.cat(args[0]) }},
		"stage":       {0, t.stage},
		"swap":        {0, func() error { return backup.Swap(t.roots) }},
		"record":      {1, func() error { return t.record(args[0]) }},
	}[command]
	if !ok || len(args) != c.args {
		return errBackupUsage
	}
	return c.run()
}

func (t *backupTool) verify() error {
	_, err := t.read(nil)
	return err
}

// line reads one line of the input.
func (t *backupTool) line() (string, error) {
	var out []byte
	for {
		part, err := t.in.ReadSlice('\n')
		out = append(out, part...)
		switch {
		case len(out) > maxLine:
			return "", errors.New("a line of the input is too long")
		case err == nil:
			return strings.TrimSuffix(string(out), "\n"), nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return "", errors.New("the input ended early")
		}
	}
}

// read opens the backup on the input. visit may be nil.
func (t *backupTool) read(visit backup.Visit) (backup.Manifest, error) {
	passphrase, err := t.line()
	if err != nil {
		return backup.Manifest{}, err
	}
	if visit == nil {
		visit = func(backup.Manifest, string, fs.FileMode, io.Reader) error { return nil }
	}
	return backup.Read(t.in, passphrase, visit)
}

func (t *backupTool) fingerprint() error {
	files, err := backup.ReadRoots(t.roots)
	if err != nil {
		return err
	}
	fmt.Fprintln(t.stdout, backup.Fingerprint(files))
	return nil
}

// create writes a backup. The fingerprint was taken before pg_dump started, and the first byte of its output comes
// after its snapshot. When the files are the same at both times, they are the ones that belong to the snapshot.
func (t *backupTool) create(fingerprint, migrations string) error {
	versions, err := parseVersions(migrations)
	if err != nil {
		return err
	}
	keys, err := backup.SealKeys(t.keys())
	if err != nil {
		return err
	}
	passphrase, err := t.line()
	if err != nil {
		return err
	}
	encoded, err := t.line()
	if err != nil {
		return err
	}
	certificate, err := readTLS(encoded)
	if err != nil {
		return err
	}
	dump := &finishedReader{r: t.in}
	if _, err = t.in.Peek(1); err != nil {
		return errCut
	}
	files, err := backup.ReadRoots(t.roots)
	if err != nil {
		return fmt.Errorf("%w: %w", errChanged, err)
	}
	if backup.Fingerprint(files) != fingerprint {
		return errChanged
	}
	return backup.Write(t.stdout, backup.Lock{Passphrase: passphrase, WorkFactor: t.workFactor}, backup.Manifest{
		CreatedAt: t.now().UTC().Truncate(time.Second), Host: t.getenv("KEELGATE_HOST"), Release: t.getenv("KEELGATE_TAG"),
		Migrations: versions, Keys: keys,
	}, append(certificate, files...), dump)
}

func (t *backupTool) keys() map[string]string {
	out := make(map[string]string, len(installKeys))
	for _, k := range installKeys {
		out[k.name] = t.getenv(k.name)
	}
	return out
}

func parseVersions(list string) ([]int64, error) {
	var out []int64
	for field := range strings.SplitSeq(list, ",") {
		v, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return nil, errors.New("the database has no table of migrations: is this install set up?")
		}
		out = append(out, v)
	}
	return out, nil
}

// readTLS reads the certificate and the key out of a tar in base64.
func readTLS(encoded string) ([]backup.File, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("read the TLS certificate: %w", err)
	}
	var out []backup.File
	for entries := tar.NewReader(bytes.NewReader(data)); len(data) > 0; {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read the TLS certificate: %w", err)
		}
		f, ok := tlsFiles[header.Name]
		if !ok || header.Typeflag != tar.TypeReg {
			continue
		}
		// The line it came in bounds it.
		if f.Data, err = io.ReadAll(entries); err != nil {
			return nil, fmt.Errorf("read the TLS certificate: %w", err)
		}
		out = append(out, f)
	}
	return out, nil
}

// finishedReader returns what r holds without the line dumpDone at its end, and fails when that line is missing.
type finishedReader struct {
	r    io.Reader
	held []byte
	err  error
}

func (f *finishedReader) Read(p []byte) (int, error) {
	const end = "\n" + dumpDone + "\n"
	for f.err == nil && len(f.held) <= len(end) {
		part := make([]byte, 64<<10)
		n, err := f.r.Read(part)
		f.held, f.err = append(f.held, part[:n]...), err
	}
	if f.err == nil {
		n := copy(p, f.held[:len(f.held)-len(end)])
		f.held = f.held[n:]
		return n, nil
	}
	if !errors.Is(f.err, io.EOF) {
		return 0, f.err
	}
	rest, ok := bytes.CutSuffix(f.held, []byte(end))
	if !ok {
		return 0, errCut
	}
	if len(rest) == 0 {
		return 0, io.EOF
	}
	n := copy(p, rest)
	f.held = f.held[n:]
	return n, nil
}

// check reads the whole file and lists every reason not to restore it here.
func (t *backupTool) check(args []string) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	replace := flags.Bool("replace", false, "")
	lostKeys := flags.Bool("lost-keys", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errBackupUsage
	}
	files, dump, certificate := 0, int64(0), false
	m, err := t.read(func(_ backup.Manifest, name string, _ fs.FileMode, data io.Reader) error {
		if !strings.HasPrefix(name, backup.DumpDir+"/") {
			files++
			certificate = certificate || strings.HasPrefix(name, "tls/")
			return nil
		}
		n, err := io.Copy(io.Discard, data)
		dump += n
		return err
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(t.stdout, "The file is whole: %s, made %s, release %s, %d migrations, a dump of %d bytes, %d files.\n",
		m.Host, m.CreatedAt.Format("2006-01-02 15:04 MST"), m.Release, len(m.Migrations), dump, files)
	if !certificate {
		fmt.Fprintln(t.stdout, "It holds no TLS certificate.")
	}
	if host := t.getenv("KEELGATE_HOST"); host != m.Host {
		fmt.Fprintf(t.stdout, "Note: this host is %s. Webhook addresses and sign-in redirects that name %s must be changed.\n", host, m.Host)
	}
	refused, err := t.refusals(m, *replace, *lostKeys)
	if err != nil {
		return err
	}
	for _, reason := range refused {
		fmt.Fprintln(t.stderr, "backup:", reason)
	}
	if len(refused) > 0 {
		return errRefused
	}
	return nil
}

func (t *backupTool) refusals(m backup.Manifest, replace, lostKeys bool) ([]string, error) {
	var out []string
	known, err := knownVersions()
	if err != nil {
		return nil, err
	}
	var newer []string
	for _, v := range m.Migrations {
		if !known[v] {
			newer = append(newer, strconv.FormatInt(v, 10))
		}
	}
	if len(newer) > 0 {
		out = append(out, fmt.Sprintf("its database is newer than this release, which does not know %d of its migrations (%s). "+
			"Set KEELGATE_TAG to release %s or a later one.", len(newer), strings.Join(newer[:min(3, len(newer))], ", "), m.Release))
	}
	other, err := backup.OtherKeys(m.Keys, t.keys())
	if err != nil {
		return nil, err
	}
	for _, k := range installKeys {
		if !slices.Contains(other, k.name) {
			continue
		}
		if lostKeys {
			fmt.Fprintf(t.stdout, "Note: %s is another key. These must be entered again: %s.\n", k.name, k.opens)
			continue
		}
		out = append(out, fmt.Sprintf("%s in .env is not the key of this backup. It opens %s. "+
			"Put the old key into .env. If it is lost, LOST_KEYS=1 restores the rest, and these must be entered again.", k.name, k.opens))
	}
	if !replace {
		used, err := t.inUse()
		if err != nil {
			return nil, err
		}
		if used != "" {
			out = append(out, fmt.Sprintf("this install has data (%s). REPLACE=1 deletes it and puts the backup in its place.", used))
		}
	}
	return out, nil
}

// inUse names a file that an install without a tenant does not have, or "".
func (t *backupTool) inUse() (string, error) {
	files, err := backup.ReadRoots(t.roots)
	if err != nil {
		return "", err
	}
	for _, f := range files {
		// render-config and config-sync write the first two on the first start, and a backup the third.
		if f.Name == "registry/platform.json" || f.Name == "registry/tenants.yaml" && bytes.Contains(f.Data, []byte("tenants: []")) ||
			f.Name == "registry/"+platformsettings.LastBackupName {
			continue
		}
		return f.Name, nil
	}
	return "", nil
}

// knownVersions are the versions of the migrations this binary holds.
func knownVersions() (map[int64]bool, error) {
	merged, err := mergeMigrationFS(sources)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(merged.names))
	for _, name := range merged.names {
		version, _, _ := strings.Cut(filepath.Base(name), "_")
		v, err := strconv.ParseInt(version, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, errMalformedMigration)
		}
		out[v] = true
	}
	return out, nil
}

// cat prints a file, or every file of a folder one after the other.
func (t *backupTool) cat(want string) error {
	found := false
	_, err := t.read(func(_ backup.Manifest, name string, _ fs.FileMode, data io.Reader) error {
		if name != want && !strings.HasPrefix(name, want+"/") {
			return nil
		}
		found = true
		_, err := io.Copy(t.stdout, data)
		return err
	})
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("the backup holds no %s", want)
	}
	return nil
}

func (t *backupTool) stage() error {
	stage, err := backup.NewStage(t.roots)
	if err != nil {
		return err
	}
	const note = "registry/" + platformsettings.LastBackupName
	m, err := t.read(func(_ backup.Manifest, name string, mode fs.FileMode, data io.Reader) error {
		if name == note {
			return nil
		}
		return stage.Add(name, mode, data)
	})
	if err != nil {
		return err
	}
	// The file notes the backup before it. The last backup of what is restored is this file.
	last, err := json.Marshal(platformsettings.LastBackup{At: &m.CreatedAt})
	if err != nil {
		return err
	}
	return stage.Add(note, 0o644, bytes.NewReader(last))
}

// record notes a backup that is whole, where identity reads it.
func (t *backupTool) record(at string) error {
	made, err := time.Parse("20060102T150405Z", at)
	if err != nil {
		return errBackupUsage
	}
	last, err := json.Marshal(platformsettings.LastBackup{At: &made})
	if err != nil {
		return err
	}
	_, err = declarative.WriteFileAtomic(filepath.Join(t.roots[0].Dir, platformsettings.LastBackupName), last, 0o644)
	return err
}
