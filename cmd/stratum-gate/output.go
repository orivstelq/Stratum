package main

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const outputTimeout = 2 * time.Second

// SyscallConn preserves an inherited descriptor's original blocking state;
// File.Fd can switch a Go-managed descriptor into blocking mode.
func output(ctx context.Context, w io.Writer, data []byte) error {
	if f, ok := w.(*os.File); ok {
		conn, err := f.SyscallConn()
		if err != nil {
			return err
		}
		var writeErr error
		if err := conn.Control(func(fd uintptr) { writeErr = writeFD(ctx, int(fd), data) }); err != nil {
			return err
		}
		return writeErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	n, err := w.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

// Bound pipe/terminal writes and restore flags shared with the invoking shell.
// Regular file writes remain subject to kernel I/O behavior.
func writeFD(ctx context.Context, fd int, data []byte) (result error) {
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return err
	}
	if flags&unix.O_NONBLOCK == 0 {
		if err := unix.SetNonblock(fd, true); err != nil {
			return err
		}
		defer func() {
			_, restoreErr := unix.FcntlInt(uintptr(fd), unix.F_SETFL, flags)
			if result == nil && restoreErr != nil {
				result = restoreErr
			}
		}()
	}
	until := time.Now().Add(outputTimeout)
	for len(data) > 0 {
		if ctx.Err() != nil || !time.Now().Before(until) {
			return errors.New("output deadline")
		}
		n, err := unix.Write(fd, data)
		if n > 0 {
			data = data[n:]
		}
		switch {
		case err == nil && n > 0:
			continue
		case err == unix.EINTR:
			continue
		case err == unix.EAGAIN || err == unix.EWOULDBLOCK:
			_, err = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}, 50)
			if err != nil && err != unix.EINTR {
				return err
			}
		case err != nil:
			return err
		default:
			return io.ErrShortWrite
		}
	}
	return nil
}
