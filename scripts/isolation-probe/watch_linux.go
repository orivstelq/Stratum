//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// watchOpens is a separate host-side observer of kernel IN_OPEN events on
// the regular synthetic fixture inodes, including reads through bind mounts.
// No candidate values are read or recorded by the observer.
func watchOpens(root, ready string) error {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	names := make(map[int32]string)
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("unexpected observer member")
		}
		if len(names) >= 1024 {
			return errors.New("observer inventory limit")
		}
		wd, err := unix.InotifyAddWatch(fd, path, unix.IN_OPEN|unix.IN_CLOSE_NOWRITE|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_DONT_FOLLOW)
		if err != nil {
			return err
		}
		if _, ok := names[int32(wd)]; ok {
			return errors.New("observer inode alias")
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		names[int32(wd)] = filepath.ToSlash(rel)
		return nil
	}); err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("observer inventory empty")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	deadline := time.Now().Add(30 * time.Second)
	if err := os.WriteFile(ready, []byte("ready\n"), 0600); err != nil {
		return err
	}
	buffer := make([]byte, 16<<10)
	events := 0
	for {
		n, err := unix.Read(fd, buffer)
		if err == unix.EAGAIN {
			if ctx.Err() != nil {
				return nil
			}
			if time.Now().After(deadline) {
				return errors.New("observer deadline exceeded")
			}
			_, err = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 100)
			if err != nil && err != unix.EINTR {
				return err
			}
			continue
		}
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			return errors.New("observer read failed")
		}
		for offset := 0; offset < n; {
			if n-offset < unix.SizeofInotifyEvent {
				return errors.New("truncated observer event")
			}
			raw := buffer[offset : offset+unix.SizeofInotifyEvent]
			wd := int32(binary.NativeEndian.Uint32(raw[0:4]))
			mask := binary.NativeEndian.Uint32(raw[4:8])
			length := int(binary.NativeEndian.Uint32(raw[12:16]))
			offset += unix.SizeofInotifyEvent + length
			if offset > n || mask&(unix.IN_Q_OVERFLOW|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_IGNORED) != 0 {
				return errors.New("observer inventory changed or events lost")
			}
			if mask&unix.IN_OPEN != 0 {
				name, ok := names[wd]
				if !ok {
					return errors.New("unknown observer inode")
				}
				events++
				if events > 4096 {
					return errors.New("observer event limit")
				}
				fmt.Printf("open %s\n", name)
			}
		}
	}
}
