package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"testing"
	"time"
)

func TestArchive(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("stage", 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"stage/stratum", "stage/LICENSE"} {
		if err := os.WriteFile(file, []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var a, b bytes.Buffer
	if err := archive(&a, "stage"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes("stage/LICENSE", time.Now(), time.Unix(10000, 0)); err != nil {
		t.Fatal(err)
	}
	if err := archive(&b, "stage"); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("archive bytes differ", err)
	}
	gz, err := gzip.NewReader(&a)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	r := tar.NewReader(gz)
	for i, path := range []string{"stage/", "stage/LICENSE", "stage/stratum"} {
		h, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		want := []int64{0755, 0644, 0755}
		if h.Name != path || h.Uid != 0 || h.Gid != 0 || h.Mode != want[i] || h.ModTime.Unix() != 0 {
			t.Fatal(h)
		}
		data, err := io.ReadAll(r)
		if err != nil || i != 0 && string(data) != path {
			t.Fatal(path, err)
		}
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatal(err)
	}
	if err := os.Symlink("LICENSE", "stage/link"); err != nil {
		t.Fatal(err)
	}
	if err := archive(io.Discard, "stage"); err == nil {
		t.Fatal("accepted symlink")
	}
}
