// Command archive writes one staged release directory as a deterministic
// tar.gz stream. Run from the staging parent with a single directory name.
package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 || !filepath.IsLocal(os.Args[1]) || filepath.Base(os.Args[1]) != os.Args[1] {
		fmt.Fprintln(os.Stderr, "expected a single package directory name")
		os.Exit(2)
	}
	if err := archive(os.Stdout, os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func archive(w io.Writer, root string) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	// WalkDir uses lexical order. Avoid host ownership, extended attributes,
	// timestamps and filesystem-specific modes in the release.
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		h := &tar.Header{Name: path, Format: tar.FormatUSTAR, Mode: 0755}
		if d.IsDir() {
			h.Name += "/"
			h.Typeflag = tar.TypeDir
			return tw.WriteHeader(h)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected file type: %s", path)
		}
		h.Typeflag = tar.TypeReg
		h.Size = info.Size()
		if path != filepath.Join(root, "stratum") {
			h.Mode = 0644
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
