package tools

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func targz(t *testing.T, files ...[3]string) []byte { // name, content, link target
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	for _, f := range files {
		h := &tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1])), Typeflag: tar.TypeReg}
		if f[2] != "" {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, f[2], 0
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if f[2] == "" {
			_, _ = w.Write([]byte(f[1]))
		}
	}
	w.Close()
	g.Close()
	return b.Bytes()
}

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	d := t.TempDir()
	t.Setenv("OFFCUT_TOOLS", filepath.Join(d, "tools"))
	good := targz(t, [3]string{"x/bin/prog", "#!/bin/sh\necho ok\n", ""}, [3]string{"x/lib.so.1", "lib", ""}, [3]string{"x/lib.so", "", "lib.so.1"},
		[3]string{"x/evil", "", "/etc/passwd"}, [3]string{"../../up", "no", ""}, [3]string{"x/readme", "no", ""})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(good) }))
	defer srv.Close()
	sum := sha256.Sum256(good)
	mk := func(sha string) {
		packs["t"] = pack{id: "t", version: "1", try: []string{"prog"}, parts: map[string][]part{runtime.GOOS + "/" + runtime.GOARCH: {{url: srv.URL + "/a.tar.gz", sha: sha, size: int64(len(good)), keep: func(n string) bool { return n != "readme" }}}}}
	}
	defer delete(packs, "t")

	mk("00")
	if err := Install(context.Background(), "t", nil); err == nil || Get("t").Ready || Get("t").Error == "" {
		t.Fatal("a file with the wrong checksum must be refused", err)
	}
	if es, _ := os.ReadDir(Dir()); len(es) != 0 {
		t.Fatal("a failed download left files behind", es)
	}

	mk(hex.EncodeToString(sum[:]))
	if err := Install(context.Background(), "t", nil); err != nil {
		t.Fatal(err)
	}
	s := Get("t")
	if !s.Ready || s.Source != "offcut" || s.Error != "" || s.Busy || Find("t", "prog") == "" {
		t.Fatalf("%+v", s)
	}
	if b, err := os.ReadFile(Find("t", "lib.so")); err != nil || string(b) != "lib" {
		t.Fatal("links between libraries must work", err)
	}
	if _, err := os.Lstat(filepath.Join(packs["t"].dir(), "evil")); err == nil {
		t.Fatal("a link leading out of the folder must be left out")
	}
	if _, err := os.Stat(filepath.Join(d, "up")); err == nil {
		t.Fatal("wrote outside the folder")
	}
}
