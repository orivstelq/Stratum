package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyntheticStage(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"base", "candidate", "trusted"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"base/service.toml", "base/schema.json", "base/stratum.toml", "candidate/service.toml", "candidate/deny.toml", "candidate/schema.json", "candidate/stratum.toml", "candidate/review.toml", "trusted/review.toml"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "candidate/link.toml")
	if err := os.Symlink("../base/service.toml", link); err != nil {
		t.Fatal(err)
	}
	if err := checkStage(root); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(root, "candidate/unexpected")
	if err := os.WriteFile(extra, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkStage(root); err == nil {
		t.Fatal("unexpected member accepted")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := checkStage(root); err == nil {
		t.Fatal("missing member accepted")
	}
	if err := os.Symlink("/dev/null", link); err != nil {
		t.Fatal(err)
	}
	if err := checkStage(root); err == nil {
		t.Fatal("unexpected link accepted")
	}
}

func TestLocalNetworkControl(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		c, err := listener.Accept()
		if err == nil {
			err = c.Close()
		}
		done <- err
	}()
	if err := connect(address); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connect(address); err == nil {
		t.Fatal("closed endpoint unexpectedly connected")
	}
}

func TestMemoryKillCounter(t *testing.T) {
	if count, err := memoryKills("oom 2\noom_kill 1\noom_group_kill 0"); err != nil || count != 1 {
		t.Fatalf("kernel kill counter = %d, %v", count, err)
	}
	for _, events := range []string{"unavailable", "oom 2", "oom_kill invalid"} {
		if _, err := memoryKills(events); err == nil {
			t.Fatalf("accepted invalid event counters %q", events)
		}
	}
}

func TestDistinctRoleMountInventory(t *testing.T) {
	valid := "0 0 1:0 / / ro,relatime - overlay overlay rw\n" +
		"1 0 1:1 / /base ro,relatime - ext4 /dev/root rw\n" +
		"2 0 1:1 / /candidate ro,relatime - ext4 /dev/root rw\n" +
		"3 0 1:1 / /trusted ro,relatime - ext4 /dev/root rw"
	if err := checkRoleMounts(valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(valid, "/base ro,", "/base rw,", 1),
		strings.Replace(valid, "/ / ro,", "/ / rw,", 1),
		valid + "\n4 1 1:2 / /base/nested ro,relatime - ext4 /dev/root rw",
		strings.Replace(valid, "/trusted ro,", "/other ro,", 1),
	} {
		if err := checkRoleMounts(bad); err == nil {
			t.Fatal("invalid role mount inventory accepted")
		}
	}
}
