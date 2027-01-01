package reviewstage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The two fixed ten-layer snapshots measure staging alone; source setup,
// approval preparation and disposable directory cleanup are outside timing.
func BenchmarkSyntheticStaging(b *testing.B) {
	repo := b.TempDir()
	fixtureGit(b, repo, "init", "-q")
	for _, side := range []string{"base", "candidate"} {
		for layer := range 10 {
			values := make(map[string]int, 5000)
			for i := range 5000 {
				values[fmt.Sprintf("k%04d", i)] = i + layer
			}
			data, _ := json.Marshal(values)
			fixtureWrite(b, repo, fmt.Sprintf("%s/layer%d.json", side, layer), string(data))
		}
	}
	fixtureGit(b, repo, "add", "--all")
	fixtureGit(b, repo, "commit", "-qm", "synthetic benchmark data")
	commit, tree := fixtureGit(b, repo, "rev-parse", "HEAD"), fixtureGit(b, repo, "rev-parse", "HEAD^{tree}")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var selections []Selection
	var digests []string
	total := 0
	for _, side := range []string{"base", "candidate"} {
		s := Selection{Commit: commit, Tree: tree, Subtree: side, SubtreeTree: fixtureGit(b, repo, "rev-parse", "HEAD:"+side)}
		i, err := Inspect(ctx, repo, s)
		if err != nil {
			b.Fatal(err)
		}
		d, err := i.Digest()
		if err != nil {
			b.Fatal(err)
		}
		selections = append(selections, s)
		digests = append(digests, d)
		for _, e := range i.Entries {
			total += e.Bytes
		}
	}
	b.SetBytes(int64(total))
	b.ReportAllocs()
	parent := b.TempDir()
	iteration := 0
	for b.Loop() {
		b.StopTimer()
		iteration++
		dest := filepath.Join(parent, fmt.Sprint(iteration))
		if err := os.Mkdir(dest, 0700); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		for i, s := range selections {
			if _, err := Stage(ctx, repo, s, digests[i], filepath.Join(dest, s.Subtree)); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		if err := filepath.Walk(dest, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return os.Chmod(path, 0700)
			}
			return nil
		}); err != nil {
			b.Fatal(err)
		}
		if err := os.RemoveAll(dest); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
