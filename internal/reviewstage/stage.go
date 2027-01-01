// Package reviewstage stages approved Git blobs as data. It never checks out
// candidate material, executes candidate files, resolves LFS, or invokes
// working-tree filters. The launcher must independently mount the resulting
// distinct directories read-only before evaluation.
package reviewstage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/orivstelq/stratum/internal/config"
	"github.com/orivstelq/stratum/internal/reviewpath"
)

const (
	MaxFiles   = 1024
	maxListing = 2 << 20
	maxTotal   = 64 << 20
)

var (
	errStage      = errors.New("approved staging input unavailable or inconsistent")
	sha1Pattern   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Selection pins both full revision identity and the exact selected subtree.
type Selection struct {
	Commit      string `json:"commit"`
	Tree        string `json:"tree"`
	Subtree     string `json:"subtree"`
	SubtreeTree string `json:"subtree_tree"`
}

func (s Selection) Valid() bool {
	return sha1Pattern.MatchString(s.Commit) && sha1Pattern.MatchString(s.Tree) && reviewpath.Valid(s.Subtree) && sha1Pattern.MatchString(s.SubtreeTree)
}

func SelectionsDisjoint(a, b Selection) bool {
	if a.Commit != b.Commit {
		return true
	}
	x, y := strings.ToLower(a.Subtree), strings.ToLower(b.Subtree)
	return x != y && !strings.HasPrefix(x, y+"/") && !strings.HasPrefix(y, x+"/")
}

type Entry struct {
	Path   string `json:"path"`
	Blob   string `json:"blob"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type Inventory struct {
	Selection Selection `json:"selection"`
	Entries   []Entry   `json:"entries"`
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (i Inventory) Digest() (string, error) {
	if !i.Selection.Valid() || len(i.Entries) == 0 || len(i.Entries) > MaxFiles {
		return "", errStage
	}
	data, err := json.Marshal(i)
	if err != nil {
		return "", errStage
	}
	return Digest(data), nil
}

// gitOutput is bounded even for a malformed or unexpectedly large tree. Only
// the operator-selected local object store is accessed, with no user config or
// working-copy filters. Context cancellation reaps the owned Git child.
func gitOutput(ctx context.Context, repo string, limit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "--no-replace-objects", "-C", repo}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0"}
	cmd.Stderr = io.Discard
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errStage
	}
	if err := cmd.Start(); err != nil {
		return nil, errStage
	}
	data, readErr := io.ReadAll(io.LimitReader(out, int64(limit)+1))
	if readErr != nil || len(data) > limit {
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil || readErr != nil || len(data) > limit || ctx.Err() != nil {
		return nil, errStage
	}
	return data, nil
}

func verifyRevision(ctx context.Context, repo string, s Selection) error {
	if !s.Valid() {
		return errStage
	}
	for _, check := range []struct{ expr, expected string }{
		{s.Commit + "^{commit}", s.Commit}, {s.Commit + "^{tree}", s.Tree}, {s.Commit + ":" + s.Subtree, s.SubtreeTree},
	} {
		data, err := gitOutput(ctx, repo, 41, "rev-parse", "--verify", check.expr)
		if err != nil || string(data) != check.expected+"\n" {
			return errStage
		}
	}
	kind, err := gitOutput(ctx, repo, 5, "cat-file", "-t", s.SubtreeTree)
	if err != nil || string(kind) != "tree\n" {
		return errStage
	}
	return nil
}

// list validates the complete input inventory before any file is materialized.
// Only regular blob modes are allowed, and executable modes are staged as data.
func list(ctx context.Context, repo string, s Selection) ([]Entry, error) {
	if err := verifyRevision(ctx, repo, s); err != nil {
		return nil, err
	}
	data, err := gitOutput(ctx, repo, maxListing, "ls-tree", "-r", "-z", "-l", s.SubtreeTree)
	if err != nil || len(data) == 0 || data[len(data)-1] != 0 {
		return nil, errStage
	}
	rows := bytes.Split(data[:len(data)-1], []byte{0})
	if len(rows) > MaxFiles {
		return nil, errStage
	}
	entries := make([]Entry, 0, len(rows))
	spelling := make(map[string]string)
	files := make(map[string]bool)
	var total int
	for _, row := range rows {
		meta, name, found := bytes.Cut(row, []byte{'\t'})
		path := string(name)
		fields := strings.Fields(string(meta))
		if !found || len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" || !sha1Pattern.MatchString(fields[2]) || !reviewpath.Valid(path) {
			return nil, errStage
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size < 0 || size > config.MaxInputBytes || size > maxTotal-total {
			return nil, errStage
		}
		total += size
		parts := strings.Split(path, "/")
		for i := range parts {
			prefix := strings.Join(parts[:i+1], "/")
			key := strings.ToLower(prefix)
			if prior, ok := spelling[key]; ok && prior != prefix {
				return nil, errStage
			}
			spelling[key] = prefix
			if i < len(parts)-1 && files[key] {
				return nil, errStage
			}
			if i == len(parts)-1 {
				if files[key] {
					return nil, errStage
				}
				files[key] = true
			}
		}
		entries = append(entries, Entry{Path: path, Blob: fields[2], Bytes: size})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

func inspect(ctx context.Context, repo string, s Selection, materialize func(Entry, []byte) error) (Inventory, error) {
	entries, err := list(ctx, repo, s)
	if err != nil {
		return Inventory{}, err
	}
	for i := range entries {
		entry := &entries[i]
		data, err := gitOutput(ctx, repo, entry.Bytes, "cat-file", "blob", entry.Blob)
		if err != nil || len(data) != entry.Bytes {
			return Inventory{}, errStage
		}
		entry.SHA256 = Digest(data)
		if materialize != nil {
			if err := materialize(*entry, data); err != nil {
				return Inventory{}, err
			}
		}
	}
	return Inventory{Selection: s, Entries: entries}, nil
}

// Inspect provides an inventory for separate approval. A digest produced by
// the candidate job itself conveys no independent approval authority.
func Inspect(ctx context.Context, repo string, s Selection) (Inventory, error) {
	return inspect(ctx, repo, s, nil)
}

// Stage writes only a completely validated list of regular blobs to a new
// directory, then checks its digest against separately approved inventory and
// verifies the exact materialized contents. A failed stage is never eligible
// for evaluation; the caller owns its disposable scratch directory.
func Stage(ctx context.Context, repo string, s Selection, approvedDigest, dest string) (Inventory, error) {
	if !sha256Pattern.MatchString(approvedDigest) || !filepath.IsAbs(dest) || filepath.Clean(dest) != dest {
		return Inventory{}, errStage
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		return Inventory{}, errStage
	}
	inventory, err := inspect(ctx, repo, s, func(entry Entry, data []byte) error {
		name := filepath.Join(dest, entry.Path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return errStage
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return errStage
		}
		n, writeErr := f.Write(data)
		modeErr := f.Chmod(0444)
		closeErr := f.Close()
		if writeErr != nil || n != len(data) || modeErr != nil || closeErr != nil {
			return errStage
		}
		return nil
	})
	if err != nil {
		return Inventory{}, err
	}
	digest, err := inventory.Digest()
	if err != nil || digest != approvedDigest {
		return Inventory{}, errStage
	}
	var directories []string
	if err := filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return errStage
		}
		if d.IsDir() {
			directories = append(directories, path)
		}
		return nil
	}); err != nil {
		return Inventory{}, err
	}
	// Freeze leaves first without changing host or checkout permissions.
	slices.Reverse(directories)
	for _, dir := range directories {
		if err := os.Chmod(dir, 0555); err != nil {
			return Inventory{}, errStage
		}
	}
	if err := Verify(dest, inventory, approvedDigest); err != nil {
		return Inventory{}, err
	}
	return inventory, nil
}

// Verify walks without following links, rejects every unexpected member and
// compares opened-file digests to the approved inventory. The caller must
// ensure no concurrent writes and independently verify the mount boundary.
func Verify(dest string, inventory Inventory, approvedDigest string) error {
	digest, err := inventory.Digest()
	if err != nil || digest != approvedDigest {
		return errStage
	}
	rootInfo, err := os.Lstat(dest)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode().Perm()&0222 != 0 {
		return errStage
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return errStage
	}
	defer root.Close()
	bound, err := root.Stat(".")
	if err != nil || !os.SameFile(bound, rootInfo) {
		return errStage
	}
	expected := make(map[string]Entry, len(inventory.Entries))
	dirs := map[string]bool{".": true}
	for _, entry := range inventory.Entries {
		if !reviewpath.Valid(entry.Path) || !sha1Pattern.MatchString(entry.Blob) || !sha256Pattern.MatchString(entry.SHA256) || entry.Bytes < 0 || entry.Bytes > config.MaxInputBytes {
			return errStage
		}
		if _, exists := expected[entry.Path]; exists {
			return errStage
		}
		expected[entry.Path] = entry
		for dir := filepath.Dir(entry.Path); dir != "."; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}
	err = filepath.WalkDir(dest, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return errStage
		}
		name, err := filepath.Rel(dest, path)
		if err != nil {
			return errStage
		}
		info, err := d.Info()
		if err != nil || info.Mode().Perm()&0222 != 0 {
			return errStage
		}
		if info.IsDir() {
			if !dirs[name] {
				return errStage
			}
			delete(dirs, name)
			return nil
		}
		entry, ok := expected[name]
		if !ok || !info.Mode().IsRegular() || info.Size() != int64(entry.Bytes) {
			return errStage
		}
		f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return errStage
		}
		actual, statErr := f.Stat()
		if statErr != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) || actual.Size() != int64(entry.Bytes) {
			_ = f.Close()
			return errStage
		}
		rootStat, rootOK := rootInfo.Sys().(*syscall.Stat_t)
		if st, ok := actual.Sys().(*syscall.Stat_t); !ok || !rootOK || st.Nlink != 1 || st.Dev != rootStat.Dev {
			_ = f.Close()
			return errStage
		}
		data, readErr := io.ReadAll(io.LimitReader(f, int64(entry.Bytes)+1))
		after, afterErr := f.Stat()
		closeErr := f.Close()
		if readErr != nil || afterErr != nil || closeErr != nil || len(data) != entry.Bytes || Digest(data) != entry.SHA256 || after.Size() != actual.Size() || !after.ModTime().Equal(actual.ModTime()) {
			return errStage
		}
		delete(expected, name)
		return nil
	})
	if err != nil || len(expected) != 0 || len(dirs) != 0 {
		return errStage
	}
	return nil
}
