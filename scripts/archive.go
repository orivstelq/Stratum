// Command archive writes one staged release directory as a deterministic
// tar.gz stream. Run from the staging parent with a single directory name.
package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

func main() {
	if len(os.Args) == 5 && os.Args[1] == "--verify" {
		if err := verifyArchive(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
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
		switch path {
		case filepath.Join(root, "stratum"), filepath.Join(root, "stratum-gate"), filepath.Join(root, "gate-summary"):
		default:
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

const maxArchiveBytes = 64 << 20
const maxMemberBytes = 32 << 20
const maxExpandedBytes = 128 << 20

// The inventory is a trusted source file. Derive the directory entries and
// WalkDir lexical order used by archive, including the single named root.
func expectedMembers(root string, inventory []byte) ([]string, error) {
	if !filepath.IsLocal(root) || filepath.Base(root) != root || root == "." {
		return nil, fmt.Errorf("invalid package root")
	}
	members := map[string]bool{root + "/": true}
	files := map[string]bool{}
	for _, name := range strings.Split(strings.TrimSuffix(string(inventory), "\n"), "\n") {
		if name == "" || name == "." || strings.ContainsAny(name, "\r\t\x00") || !filepath.IsLocal(name) || path.Clean(name) != name || strings.ContainsRune(name, '\\') || files[name] {
			return nil, fmt.Errorf("invalid release inventory")
		}
		files[name] = true
		members[root+"/"+name] = true
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			members[root+"/"+parent+"/"] = true
		}
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		return slices.Compare(strings.Split(strings.TrimSuffix(a, "/"), "/"), strings.Split(strings.TrimSuffix(b, "/"), "/"))
	})
	return names, nil
}

// Verify the archive before extraction. Exact member identities and normalized
// metadata complement the independently obtained archive checksum. No archive
// header is trusted to select a filesystem path.
func verifyArchive(filename, root, inventoryPath string) error {
	inventory, err := os.ReadFile(inventoryPath)
	if err != nil {
		return err
	}
	names, err := expectedMembers(root, inventory)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filename, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxArchiveBytes {
		return fmt.Errorf("invalid archive file or size")
	}
	return verifyArchiveStream(f, names, root)
}

func verifyArchiveStream(input io.Reader, names []string, root string) error {
	buffered := bufio.NewReader(input)
	gz, err := gzip.NewReader(buffered)
	if err != nil {
		return fmt.Errorf("invalid gzip stream")
	}
	defer gz.Close()
	gz.Multistream(false)
	if !gz.ModTime.IsZero() || gz.Name != "" || gz.Comment != "" || len(gz.Extra) != 0 {
		return fmt.Errorf("invalid normalized gzip metadata")
	}
	tr := tar.NewReader(io.LimitReader(gz, maxExpandedBytes+(1<<20)))
	var total int64
	for _, name := range names {
		h, err := tr.Next()
		if err != nil || h.Name != name {
			return fmt.Errorf("archive inventory mismatch at %q", name)
		}
		mode := int64(0644)
		typ := byte(tar.TypeReg)
		if strings.HasSuffix(name, "/") {
			mode = 0755
			typ = tar.TypeDir
		} else if slices.Contains([]string{root + "/stratum", root + "/stratum-gate", root + "/gate-summary"}, name) {
			mode = 0755
		}
		if h.Format != tar.FormatUSTAR || h.Typeflag != typ || h.Mode != mode || h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" || h.ModTime.Unix() != 0 || !h.AccessTime.IsZero() || !h.ChangeTime.IsZero() || h.Linkname != "" || h.Devmajor != 0 || h.Devminor != 0 || h.Size < 0 || h.Size > maxMemberBytes || typ == tar.TypeDir && h.Size != 0 {
			return fmt.Errorf("unexpected archive member metadata at %q", name)
		}
		total += h.Size
		if total > maxExpandedBytes {
			return fmt.Errorf("expanded archive limit exceeded")
		}
		if n, err := io.Copy(io.Discard, tr); err != nil || n != h.Size {
			return fmt.Errorf("truncated archive member")
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		return fmt.Errorf("unexpected archive member or trailer")
	}
	// Read to gzip EOF to verify its CRC/length, and reject extra gzip streams
	// or data after the normalized tar end marker.
	if n, err := io.Copy(io.Discard, io.LimitReader(gz, 1)); err != nil || n != 0 {
		return fmt.Errorf("invalid archive trailer")
	}
	if _, err := buffered.Peek(1); err != io.EOF {
		return fmt.Errorf("trailing archive bytes")
	}
	return nil
}
