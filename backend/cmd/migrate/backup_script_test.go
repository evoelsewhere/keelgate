package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/backup"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// TestMain is also the backup command that testdata/docker.sh starts, on folders and with cheap encryption.
func TestMain(m *testing.M) {
	if os.Getenv("BACKUP_TOOL") == "" {
		os.Exit(m.Run())
	}
	fake := os.Getenv("FAKE")
	keys := map[string]string{
		"KEELGATE_HOST": "keelgate.example.com", "KEELGATE_SECRETS_ENCRYPTION_KEY": testKey(1), "KEELGATE_TRIGGERS_ENCRYPTION_KEY": testKey(2),
	}
	tool := &backupTool{
		roots:  []backup.Root{{Name: "registry", Dir: filepath.Join(fake, "registry")}, {Name: "tenant-ca", Dir: filepath.Join(fake, "tenant-ca")}},
		getenv: func(k string) string { return keys[k] }, in: bufio.NewReader(os.Stdin), stdout: os.Stdout, stderr: os.Stderr, now: time.Now, workFactor: 4,
	}
	err := tool.run(os.Args[1:])
	switch {
	case errors.Is(err, errChanged):
		os.Exit(exitChanged)
	case err != nil:
		os.Stderr.WriteString("backup: " + err.Error() + "\n")
		os.Exit(1)
	}
}

// host is a machine with a stand-in for docker and an install.
type host struct {
	t               *testing.T
	fake, dir, pass string
}

func newHost(t *testing.T) *host {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on this machine")
	}
	h := &host{t: t, fake: t.TempDir(), dir: t.TempDir()}
	docker, err := os.ReadFile(filepath.Join("testdata", "docker.sh"))
	if err != nil {
		t.Fatal(err)
	}
	h.write("bin/docker", string(docker), 0o700)
	h.write("registry/tenants.yaml", "tenants:\n- id: acme\n", 0o644)
	h.write("tenant-ca/acme.ca.key", "key", 0o600)
	h.write("tls/tls.pem", "certificate", 0o644)
	h.write("tls/tls.pem.key", "key of the certificate", 0o600)
	h.write("migrations", "20260910000001\n", 0o600)
	h.write("tables", "0\n", 0o600)
	h.pass = h.write("passphrase", backupPassphrase+"\n", 0o600)
	h.write("signing.key", "k", 0o600)
	h.write("config.credential", "c", 0o600)
	h.write("components.json", "{}", 0o600)
	h.write("components/identity", "i", 0o600)
	h.write("environment", strings.Join([]string{
		"KEELGATE_SIGNING_KEY_FILE=" + h.path("signing.key"), "KEELGATE_CONFIG_CREDENTIAL_FILE=" + h.path("config.credential"),
		"KEELGATE_COMPONENT_VERIFIER_FILE=" + h.path("components.json"), "KEELGATE_COMPONENT_CREDENTIALS_DIR=" + h.path("components"),
		"KEELGATE_TLS_CERT=" + h.path("host-tls/tls.crt"), "KEELGATE_TLS_KEY=" + h.path("host-tls/tls.key"),
		"KEELGATE_BACKUP_PASSPHRASE_FILE=" + h.pass, "KEELGATE_BACKUP_DIR=" + h.dir, "KEELGATE_BACKUP_KEEP=2", "",
	}, "\n"), 0o600)
	return h
}

func (h *host) path(name string) string { return filepath.Join(h.fake, filepath.FromSlash(name)) }

func (h *host) write(name, content string, mode os.FileMode) string {
	h.t.Helper()
	p := h.path(name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), mode), os.Chmod(p, mode)); err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *host) read(name string) string {
	h.t.Helper()
	data, err := os.ReadFile(h.path(name))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

func (h *host) command(args ...string) *exec.Cmd {
	h.t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "deploy", "compose", "backup.sh"))
	if err != nil {
		h.t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	cmd := exec.CommandContext(h.t.Context(), "sh", append([]string{script}, args...)...)
	cmd.Env = []string{"PATH=" + h.path("bin") + ":" + os.Getenv("PATH"), "FAKE=" + h.fake, "TOOL=" + self}
	return cmd
}

func (h *host) run(args ...string) (string, error) {
	h.t.Helper()
	out, err := h.command(args...).CombinedOutput()
	return string(out), err
}

// files lists the backup folder.
func (h *host) files() []string {
	h.t.Helper()
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != ".keelgate-backups" {
			out = append(out, e.Name())
		}
	}
	return out
}

// backedUp makes one backup and returns its path.
func (h *host) backedUp() string {
	h.t.Helper()
	if out, err := h.run("backup"); err != nil {
		h.t.Fatalf("backup: %v\n%s", err, out)
	}
	files := h.files()
	if len(files) != 1 {
		h.t.Fatalf("files = %q", files)
	}
	return filepath.Join(h.dir, files[0])
}

func TestBackupScript(t *testing.T) {
	h := newHost(t)
	file := h.backedUp()
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v, want 600", info.Mode(), err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var dump strings.Builder
	tool := &backupTool{in: bufio.NewReader(bytes.NewReader(append([]byte(backupPassphrase+"\n"), data...))), stdout: &dump}
	if err := tool.cat("postgres"); err != nil || dump.String() != "PGDMP the start and the end" {
		t.Errorf("dump = %q, %v", dump.String(), err)
	}
	last, err := platformsettings.ReadLastBackup(h.path("registry/" + platformsettings.LastBackupName))
	if err != nil || last == nil || "keelgate-"+last.At.Format("20060102T150405Z")+".tar.age" != filepath.Base(file) {
		t.Errorf("the note for the settings = %+v, %v, want the time of %s", last, err, filepath.Base(file))
	}
	for _, seen := range []string{"calls", "seen-environment"} {
		if strings.Contains(h.read(seen), backupPassphrase) {
			t.Errorf("the passphrase is in %s", seen)
		}
	}
}

// Only files the command made go, the oldest first.
func TestBackupScriptRotates(t *testing.T) {
	h := newHost(t)
	put := func(name string) {
		if err := os.WriteFile(filepath.Join(h.dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const oldest, older, foreign = "keelgate-20200101T000000Z.tar.age", "keelgate-20200102T000000Z.tar.age", "keelgate-20190101T000000Z.tar.age"
	put(oldest)
	put(older)
	put(foreign)
	put("notes.txt")
	outside := h.write("keelgate-20180101T000000Z.tar.age", "", 0o600)
	list := oldest + "\n" + older + "\n../" + filepath.Base(h.fake) + "/" + filepath.Base(outside) + "\nnotes.txt\n"
	if err := os.WriteFile(filepath.Join(h.dir, ".keelgate-backups"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("backup"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := h.files()
	if len(got) != 4 || slices.Contains(got, oldest) || !slices.Contains(got, older) || !slices.Contains(got, foreign) || !slices.Contains(got, "notes.txt") {
		t.Errorf("files = %q", got)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("a file outside the folder was deleted")
	}
}

func TestBackupScriptFails(t *testing.T) {
	for _, step := range []string{"pg_dump", "fingerprint", "create", "verify"} {
		h := newHost(t)
		h.write("fail-"+step, "", 0o600)
		if out, err := h.run("backup"); err == nil || len(h.files()) != 0 {
			t.Errorf("%s fails: %v, files %q\n%s", step, err, h.files(), out)
		}
		if _, err := os.Stat(h.path("registry/" + platformsettings.LastBackupName)); err == nil {
			t.Errorf("%s fails, and a backup is noted", step)
		}
	}
	h := newHost(t)
	if err := os.Chmod(h.pass, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("backup"); err == nil || !strings.Contains(out, "others can read") {
		t.Errorf("a passphrase everyone can read: %v\n%s", err, out)
	}
}

func TestBackupScriptStartsAgainWhenTheRegistryChanges(t *testing.T) {
	h := newHost(t)
	h.write("change-registry", "", 0o600)
	h.backedUp()
	if n := strings.Count(h.read("calls"), "backup create "); n != 2 {
		t.Errorf("%d tries, want 2", n)
	}
}

// interrupted sends a signal in the middle of the dump. It returns how the command ended.
func (h *host) interrupted(signal syscall.Signal) error {
	h.t.Helper()
	hang := h.write("hang", "", 0o600)
	cmd := h.command("backup")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	for range 500 {
		if _, err := os.Stat(h.path("hanging")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := errors.Join(syscall.Kill(-cmd.Process.Pid, signal), os.Remove(hang)); err != nil {
		h.t.Fatal(err)
	}
	return cmd.Wait()
}

// A backup that is stopped leaves nothing, and one that is killed leaves nothing with the name of a backup.
func TestBackupScriptInterrupted(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGKILL} {
		h := newHost(t)
		if err := h.interrupted(signal); err == nil {
			t.Errorf("%v: the backup succeeded", signal)
		}
		for _, f := range h.files() {
			if signal != syscall.SIGKILL || !strings.HasSuffix(f, ".partial") {
				t.Errorf("%v left %s", signal, f)
			}
		}
	}
	// The terminal is gone, as after a lost connection. The work goes on.
	h := newHost(t)
	if err := h.interrupted(syscall.SIGHUP); err != nil || len(h.files()) != 1 {
		t.Errorf("without its terminal: %v, files %q", err, h.files())
	}
}

func TestRestoreScript(t *testing.T) {
	h := newHost(t)
	file := h.backedUp()
	h.write("tables", "71\n", 0o600)
	before := h.read("registry/tenants.yaml")
	changes := func() bool {
		return strings.Contains(h.read("calls"), "DATABASE") || strings.Contains(h.read("calls"), " stop ")
	}

	// Data in the volumes, then data in the database.
	if out, err := h.run("restore", file); err == nil || !strings.Contains(out, "REPLACE=1") || !strings.Contains(out, "Nothing was changed") || changes() {
		t.Errorf("an install with files: %v\n%s", err, out)
	}
	h.write("registry/tenants.yaml", "tenants: []\n", 0o644)
	if err := os.Remove(h.path("tenant-ca/acme.ca.key")); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("restore", file); err == nil || !strings.Contains(out, "71 tables") || !strings.Contains(out, "Nothing was changed") || changes() {
		t.Errorf("an install with tables: %v\n%s", err, out)
	}

	h.write("fail-pg_restore", "", 0o600)
	if out, err := h.run("restore", file, "--replace"); err == nil || !strings.Contains(out, "still has its own data") || strings.Contains(h.read("calls"), "RENAME") {
		t.Errorf("a database that does not load: %v\n%s", err, out)
	}
	if err := os.Remove(h.path("fail-pg_restore")); err != nil {
		t.Fatal(err)
	}
	h.write("fail-rename", "", 0o600)
	if out, err := h.run("restore", file, "--replace"); err == nil || !strings.Contains(out, "was not changed, and its services are stopped") {
		t.Errorf("a rename that fails: %v\n%s", err, out)
	}
	if err := os.Remove(h.path("fail-rename")); err != nil {
		t.Fatal(err)
	}
	h.write("fail-swap", "", 0o600)
	if out, err := h.run("restore", file, "--replace"); err == nil || !strings.Contains(out, "HALF DONE") || !strings.Contains(out, "REPLACE=1") {
		t.Errorf("files that do not swap: %v\n%s", err, out)
	}
	if err := os.Remove(h.path("fail-swap")); err != nil {
		t.Fatal(err)
	}

	out, err := h.run("restore", file, "--replace")
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	if h.read("registry/tenants.yaml") != before || h.read("loaded") != "PGDMP the start and the end" {
		t.Errorf("restored %q and %q", h.read("registry/tenants.yaml"), h.read("loaded"))
	}
	if h.read("host-tls/tls.crt") != "certificate" || h.read("host-tls/tls.key") != "key of the certificate" {
		t.Error("the certificate is not on the host")
	}
	if info, err := os.Stat(h.path("host-tls/tls.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode of the key = %v, %v", info.Mode(), err)
	}
	if !strings.Contains(h.read("calls"), "stop agents identity") {
		t.Error("the services ran while the data changed")
	}
}

// A host that lacks a file of the services, or has a wrong passphrase, is told before anything starts.
func TestRestoreScriptRefusesEarly(t *testing.T) {
	h := newHost(t)
	file := h.backedUp()
	if err := os.Remove(h.path("signing.key")); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("restore", file, "--replace"); err == nil || !strings.Contains(out, "the signing key") {
		t.Errorf("without a signing key: %v\n%s", err, out)
	}
	h.write("signing.key", "k", 0o600)
	h.write("passphrase", "wrong horse battery staple\n", 0o600)
	if out, err := h.run("restore", file, "--replace"); err == nil || !strings.Contains(out, "does not open") || !strings.Contains(out, "Nothing was changed") {
		t.Errorf("a wrong passphrase: %v\n%s", err, out)
	}
	if strings.Contains(h.read("calls"), " up ") {
		t.Error("something was started")
	}
}
