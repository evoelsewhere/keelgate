package suggest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"strings"
	"testing"
)

type entry struct {
	name, content string
	link          bool
}

func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		h := &tar.Header{Name: "acme-shop-abc/" + e.name, Typeflag: tar.TypeReg, Size: int64(len(e.content)), Mode: 0o644}
		if e.link {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, "/etc/passwd", 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if !e.link {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadArchive(t *testing.T) {
	t.Parallel()
	data := archive(t,
		entry{name: "compose.yaml", content: "root"}, entry{name: "package.json", content: "root"},
		entry{name: "apps/web/package.json", content: "web"}, entry{name: "secret.env", content: "x"},
		entry{name: "go.mod", link: true}, entry{name: "../pom.xml", content: "x"},
		entry{name: "Gemfile", content: strings.Repeat("a", MaxFileBytes+100)})
	files, err := ReadArchive(bytes.NewReader(data), "apps/web", DefaultArchiveLimits)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, f := range files {
		got[f.Path] = len(f.Data)
	}
	// The workspace's own package.json takes the place of the root's.
	if len(got) != 3 || got["package.json"] != 3 || got["compose.yaml"] != 4 || got["Gemfile"] != MaxFileBytes+1 {
		t.Errorf("%v", got)
	}
	if _, err = ReadArchive(bytes.NewReader(data), "nope", DefaultArchiveLimits); !errors.Is(err, ErrNoFolder) {
		t.Error(err)
	}
	for name, limits := range map[string]ArchiveLimits{
		"received": {Received: 20, Unpacked: 1 << 30, Entries: 100},
		"unpacked": {Received: 1 << 30, Unpacked: 1000, Entries: 100},
		"entries":  {Received: 1 << 30, Unpacked: 1 << 30, Entries: 2},
	} {
		if _, err = ReadArchive(bytes.NewReader(data), "", limits); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
