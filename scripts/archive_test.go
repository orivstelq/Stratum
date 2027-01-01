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
	for _, file := range []string{"stage/stratum", "stage/stratum-gate", "stage/gate-summary", "stage/LICENSE"} {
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
	for i, path := range []string{"stage/", "stage/LICENSE", "stage/gate-summary", "stage/stratum", "stage/stratum-gate"} {
		h, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		want := []int64{0755, 0644, 0755, 0755, 0755}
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

func TestArchivePreflight(t *testing.T) {
	names, err := expectedMembers("stage", []byte("LICENSE\nstratum\nstratum-gate\n"))
	if err != nil {
		t.Fatal(err)
	}
	build := func(change string) []byte {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for i, name := range names {
			if change == "missing" && i == len(names)-1 {
				break
			}
			h := &tar.Header{Name: name, Format: tar.FormatUSTAR, Typeflag: tar.TypeReg, Mode: 0644, Size: 1}
			if i == 0 {
				h.Typeflag = tar.TypeDir
				h.Mode = 0755
				h.Size = 0
			} else if name != "stage/LICENSE" {
				h.Mode = 0755
			}
			if i == 2 {
				switch change {
				case "duplicate":
					h.Name = names[1]
				case "unsafe":
					h.Name = "stage/../outside"
				case "unexpected":
					h.Name = "stage/other"
				case "mode":
					h.Mode = 0777
				case "symlink":
					h.Typeflag = tar.TypeSymlink
					h.Linkname = "outside"
					h.Size = 0
				case "owner":
					h.Uid = 501
				case "oversized":
					h.Size = maxMemberBytes + 1
				}
			}
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if h.Size == 1 {
				if _, err := tw.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			if change == "oversized" && i == 2 {
				break
			}
		}
		if change == "extra" {
			if err := tw.WriteHeader(&tar.Header{Name: "stage/extra", Format: tar.FormatUSTAR, Typeflag: tar.TypeReg, Mode: 0644}); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil && change != "oversized" {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		data := buf.Bytes()
		if change == "trailing" {
			data = append(data, []byte("junk")...)
		}
		if change == "truncated" {
			data = data[:len(data)/2]
		}
		return data
	}
	if err := verifyArchiveStream(bytes.NewReader(build("")), names, "stage"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"missing", "duplicate", "unsafe", "unexpected", "mode", "symlink", "owner", "oversized", "extra", "trailing", "truncated"} {
		t.Run(change, func(t *testing.T) {
			if err := verifyArchiveStream(bytes.NewReader(build(change)), names, "stage"); err == nil {
				t.Fatal("invalid archive accepted")
			}
		})
	}
}

func TestArchiveFilePreflight(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("stage", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"LICENSE", "stratum", "stratum-gate"} {
		if err := os.WriteFile("stage/"+name, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("inventory", []byte("LICENSE\nstratum\nstratum-gate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create("archive.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err := archive(f, "stage"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := verifyArchive("archive.tar.gz", "stage", "inventory"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "stage"} {
		if err := verifyArchive(name, "stage", "inventory"); err == nil {
			t.Fatal("accepted nonfile")
		}
	}
	if err := verifyArchive("archive.tar.gz", "wrong", "inventory"); err == nil {
		t.Fatal("accepted wrong root")
	}
	for _, inventory := range []string{"LICENSE\nLICENSE\n", "../outside\n", ".\n"} {
		if _, err := expectedMembers("stage", []byte(inventory)); err == nil {
			t.Fatal("accepted unsafe inventory")
		}
	}
}
