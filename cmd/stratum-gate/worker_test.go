package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/orivstelq/stratum/internal/gate"
	"golang.org/x/sys/unix"
)

func testRequest() request {
	return request{Version: protocolVersion, Base: gate.Input{Manifest: "base", Environment: "prod"}, Candidate: gate.Input{Manifest: "candidate", Environment: "prod"}, Policy: "policy"}
}
func sampleResponse() response {
	return response{Version: protocolVersion, Report: &gate.Report{Version: gate.Version, Status: "allowed", Base: gate.Side{Environment: "prod", Schema: "validated"}, Candidate: gate.Side{Environment: "prod", Schema: "validated"}, Decisions: []gate.Decision{}}}
}

// A controlled process exercises cancellation and pipe handling without large
// schemas or files. Only the test executable recognizes this helper mode.
func helper(mode, pidFile string) int {
	if pidFile != "" {
		if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			return 99
		}
	}
	switch mode {
	case "sleep":
		time.Sleep(10 * time.Second)
		return 0
	case "truncated", "partial-failure", "trailing", "unknown-version":
		r := sampleResponse()
		if mode == "unknown-version" {
			r.Version++
		}
		data, _ := encode(r, maxResponse)
		if mode == "truncated" || mode == "partial-failure" {
			data = data[:len(data)/2]
		}
		if mode == "trailing" {
			data = append(data, []byte("{}\n")...)
		}
		_, _ = os.Stdout.Write(data)
		if mode == "partial-failure" {
			return 9
		}
		return 0
	case "retain-pipe":
		exe, err := os.Executable()
		if err != nil {
			return 99
		}
		child := exec.Command(exe, "--test-worker", "hold-pipe", pidFile+".child")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		child.Env = os.Environ()
		if err := child.Start(); err != nil {
			return 99
		}
		_ = child.Process.Release()
		data, _ := encode(sampleResponse(), maxResponse)
		_, _ = os.Stdout.Write(data)
		return 0
	case "hold-pipe":
		time.Sleep(3 * time.Second)
		return 0
	case "overflow":
		_, _ = io.CopyN(os.Stdout, zeroReader{}, maxResponse+1)
		return 0
	case "stderr":
		fmt.Fprintln(os.Stderr, "PRIVATE_CANARY")
		return 0
	case "missing":
		return 0
	case "malformed":
		fmt.Fprintln(os.Stdout, `{"PRIVATE_CANARY":9}`)
		return 0
	case "bad-exit":
		data, _ := encode(sampleResponse(), maxResponse)
		_, _ = os.Stdout.Write(data)
		return 9
	case "bad-report":
		r := sampleResponse()
		r.Report.Summary.Changes = 1
		data, _ := encode(r, maxResponse)
		_, _ = os.Stdout.Write(data)
		return 0
	case "env":
		got, want := os.Environ(), slices.Clone(workerEnvironment)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return 9
		}
		data, err := io.ReadAll(io.LimitReader(os.Stdin, maxRequest+1))
		if err != nil {
			return 9
		}
		r, err := decodeRequest(data)
		if err != nil || r != testRequest() {
			return 9
		}
		data, _ = encode(sampleResponse(), maxResponse)
		_, _ = os.Stdout.Write(data)
		return 0
	default:
		return 99
	}
}

type zeroReader struct{}

func (zeroReader) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestSupervise(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("STRATUM_PARENT_CANARY", "PRIVATE_CANARY")
	for _, tc := range []struct {
		mode string
		want error
	}{{"env", nil}, {"missing", errProtocol}, {"malformed", errProtocol}, {"stderr", errProtocol}, {"bad-exit", errWorkerExit}, {"bad-report", errProtocol}, {"overflow", errWorkerLimit}} {
		t.Run(tc.mode, func(t *testing.T) {
			result, err := supervise(context.Background(), 5*time.Second, exe, []string{"--test-worker", tc.mode, ""}, testRequest())
			if !errors.Is(err, tc.want) || tc.want == nil && result.Report == nil {
				t.Fatal(result, err)
			}
		})
	}
	if _, err := supervise(context.Background(), time.Second, filepath.Join(t.TempDir(), "missing"), nil, testRequest()); !errors.Is(err, errWorkerStart) {
		t.Fatal(err)
	}
	over := testRequest()
	over.Policy = strings.Repeat("p", maxRequest)
	if _, err := supervise(context.Background(), time.Second, exe, nil, over); !errors.Is(err, errRequest) {
		t.Fatal(err)
	}
}
func waitPID(t *testing.T, path string) int {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, err := strconv.Atoi(string(data))
			if err == nil {
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("helper did not start")
	return 0
}
func TestWorkerReaped(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, cancelEarly := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "pid")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		timeout := 500 * time.Millisecond
		if cancelEarly {
			timeout = 5 * time.Second
		}
		go func() {
			_, err := supervise(ctx, timeout, exe, []string{"--test-worker", "sleep", path}, testRequest())
			done <- err
		}()
		pid := waitPID(t, path)
		want := errTimeout
		if cancelEarly {
			cancel()
			want = errInterrupted
		}
		select {
		case err := <-done:
			if !errors.Is(err, want) {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not exit")
		}
		cancel()
		if err := unix.Kill(pid, 0); err != unix.ESRCH {
			t.Fatalf("worker not reaped: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := supervise(ctx, time.Second, exe, nil, testRequest()); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
}

func TestProtocol(t *testing.T) {
	req := testRequest()
	data, _ := encode(req, maxRequest)
	if got, err := decodeRequest(data); err != nil || got != req {
		t.Fatal(got, err)
	}
	for _, bad := range [][]byte{nil, append(bytes.Clone(data), '\n'), []byte(`{"version":1,"version":1}`), make([]byte, maxRequest+1)} {
		if _, err := decodeRequest(bad); err == nil {
			t.Fatal("accepted bad request")
		}
	}
	good, _ := encode(sampleResponse(), maxResponse)
	for _, bad := range [][]byte{nil, append(bytes.Clone(good), '\n'), bytes.Replace(good, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1), bytes.Replace(good, []byte(`"environment":"prod"`), []byte(`"environment":"other"`), 1), []byte(`{"version":1,"report":null,"diagnostic":"PRIVATE_CANARY"}` + "\n")} {
		if _, err := decodeResponse(bad, req); err == nil {
			t.Fatal("accepted bad response")
		}
	}
	if _, err := decodeResponse(good, req); err != nil {
		t.Fatal(err)
	}
}

func TestBlockedOutput(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	fd := int(writer.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	for {
		_, err := unix.Write(fd, make([]byte, 4096))
		if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	var diag bytes.Buffer
	status := run(sampleArgs("base", "production", "candidate", "production"), writer, &diag)
	if status != 2 || diag.String() != "stratum-gate: cannot write output\n" || time.Since(before) > 5*time.Second {
		t.Fatal(status, diag.String(), time.Since(before))
	}
	// Confirm interruptible parent output without waiting for the full deadline.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	diag.Reset()
	status = runContext(ctx, sampleArgs("base", "production", "candidate", "production"), writer, &diag)
	if status != 2 || diag.String() != "stratum-gate: review interrupted\n" {
		t.Fatal(status, diag.String())
	}
}

func FuzzWorkerResponse(f *testing.F) {
	data, _ := encode(sampleResponse(), maxResponse)
	f.Add(data)
	f.Add([]byte(`{"version":1}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxResponse {
			return
		}
		r, err := decodeResponse(data, testRequest())
		if err != nil {
			return
		}
		canonical, err := json.Marshal(r)
		if err != nil || !bytes.Equal(append(canonical, '\n'), data) {
			t.Fatal("noncanonical response accepted")
		}
	})
}

// Run a binary through exec to exercise signal registration and real stdout
// semantics. This is separate from the controlled worker tests.
func TestParentInterrupt(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gate")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			defer writer.Close()
			fd := int(writer.Fd())
			if err := unix.SetNonblock(fd, true); err != nil {
				t.Fatal(err)
			}
			for {
				_, err := unix.Write(fd, make([]byte, 4096))
				if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := unix.SetNonblock(fd, false); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, sampleArgs("base", "production", "candidate", "production")...)
			cmd.Stdout = writer
			var diag bytes.Buffer
			cmd.Stderr = &diag
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			time.Sleep(250 * time.Millisecond)
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("interrupt approved")
			} else {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 || diag.String() != "stratum-gate: review interrupted\n" {
					t.Fatal(err, diag.String())
				}
			}
		})
	}
}

func TestPhase3ProtocolFailures(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode string
		want error
	}{{"truncated", errProtocol}, {"partial-failure", errWorkerExit}, {"trailing", errProtocol}, {"unknown-version", errProtocol}} {
		result, err := supervise(context.Background(), 5*time.Second, exe, []string{"--test-worker", tc.mode, ""}, testRequest())
		if !errors.Is(err, tc.want) || result.Report != nil {
			t.Fatal(tc.mode, result, err)
		}
	}
	req := testRequest()
	raw, _ := encode(req, maxRequest)
	req.Policy += strings.Repeat("p", maxRequest-len(raw))
	data, err := encode(req, maxRequest)
	if err != nil || len(data) != maxRequest {
		t.Fatal(len(data), err)
	}
	if _, err := decodeRequest(data); err != nil {
		t.Fatal(err)
	}
	req.Policy += "p"
	if _, err := supervise(context.Background(), time.Second, exe, nil, req); !errors.Is(err, errRequest) {
		t.Fatal(err)
	}
	req.Policy = "p" + strings.Repeat("p", 60000)
	start := time.Now()
	if _, err := supervise(context.Background(), 200*time.Millisecond, exe, []string{"--test-worker", "sleep", ""}, req); !errors.Is(err, errTimeout) {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("stalled stdin cleanup exceeded bound")
	}
	t.Logf("stalled-input deadline/cleanup: %v", time.Since(start))
	for _, diag := range []string{"base: schema=validated ok; candidate: schema=validated ok", "base: schema=failed ok; candidate: schema=validated ok"} {
		data, _ := encode(response{Version: protocolVersion, Diagnostic: diag}, maxResponse)
		if _, err := decodeResponse(data, testRequest()); err == nil {
			t.Fatal("inconsistent diagnostic accepted")
		}
	}
	for i := 0; i < 6; i++ {
		r, err := supervise(context.Background(), 10*time.Millisecond, exe, []string{"--test-worker", "env", ""}, testRequest())
		if err != nil && !errors.Is(err, errTimeout) {
			t.Fatal(err)
		}
		if err == nil && r.Report == nil {
			t.Fatal("missing completed transport")
		}
	}
}

func TestRetainedPipe(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "leader")
	start := time.Now()
	r, err := supervise(context.Background(), 6*time.Second, exe, []string{"--test-worker", "retain-pipe", path}, testRequest())
	elapsed := time.Since(start)
	if !errors.Is(err, errWorkerExit) || r.Report != nil || elapsed > 3500*time.Millisecond {
		t.Fatal(r, err, elapsed)
	}
	leader := waitPID(t, path)
	if unix.Kill(leader, 0) != unix.ESRCH {
		t.Fatal("leader not reaped")
	}
	// The production worker never creates descendants. This controlled
	// descendant closes its inherited pipe and exits after three seconds.
	child := waitPID(t, path+".child")
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) && unix.Kill(child, 0) != unix.ESRCH {
		time.Sleep(20 * time.Millisecond)
	}
	if unix.Kill(child, 0) != unix.ESRCH {
		t.Fatal("controlled pipe holder still present")
	}
	t.Logf("retained-pipe wait cleanup %v; leader and bounded test descendant absent", elapsed)
}

func TestBoundedConcurrentCleanup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fdCount := func() int {
		entries, err := os.ReadDir("/dev/fd")
		if err != nil {
			entries, err = os.ReadDir("/proc/self/fd")
		}
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	goroutines, fds := runtime.NumGoroutine(), fdCount()
	start := time.Now()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 4)
	for i := range 4 {
		path := filepath.Join(dir, fmt.Sprintf("pid-%d", i))
		go func() {
			r, err := supervise(ctx, 5*time.Second, exe, []string{"--test-worker", "sleep", path}, testRequest())
			if r.Report != nil {
				err = errors.New("cancelled worker returned approval")
			}
			done <- err
		}()
	}
	var pids []int
	for i := range 4 {
		pids = append(pids, waitPID(t, filepath.Join(dir, fmt.Sprintf("pid-%d", i))))
	}
	cancel()
	cancel()
	for range 4 {
		select {
		case err := <-done:
			if !errors.Is(err, errInterrupted) {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cleanup blocked")
		}
	}
	for _, pid := range pids {
		if unix.Kill(pid, 0) != unix.ESRCH {
			t.Fatal("worker not reaped", pid)
		}
	}
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	afterG, afterFD := runtime.NumGoroutine(), fdCount()
	if afterG > goroutines+2 || afterFD > fds+2 {
		t.Fatalf("cleanup trend goroutines %d -> %d, fd %d -> %d", goroutines, afterG, fds, afterFD)
	}
	t.Logf("four workers reaped in %v; goroutines %d -> %d, descriptors %d -> %d", time.Since(start), goroutines, afterG, fds, afterFD)
}

func TestOutputPreservesFlags(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	conn, err := writer.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	for _, nonblock := range []bool{false, true} {
		var before, after int
		var controlErr error
		if err := conn.Control(func(fd uintptr) {
			controlErr = unix.SetNonblock(int(fd), nonblock)
			if controlErr == nil {
				before, controlErr = unix.FcntlInt(fd, unix.F_GETFL, 0)
			}
		}); err != nil || controlErr != nil {
			t.Fatal(err, controlErr)
		}
		if err := output(context.Background(), writer, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := conn.Control(func(fd uintptr) { after, controlErr = unix.FcntlInt(fd, unix.F_GETFL, 0) }); err != nil || controlErr != nil || after&(unix.O_NONBLOCK|unix.O_APPEND|unix.O_ASYNC|unix.O_ACCMODE) != before&(unix.O_NONBLOCK|unix.O_APPEND|unix.O_ASYNC|unix.O_ACCMODE) {
			t.Fatal(before, after, err, controlErr)
		}
		var b [1]byte
		if _, err := io.ReadFull(reader, b[:]); err != nil || b[0] != 'x' {
			t.Fatal(b, err)
		}
	}
}

func TestWorkerPrivateTransport(t *testing.T) {
	opts, err := parseArgs(sampleArgs("base", "production", "candidate", "production"))
	if err != nil {
		t.Fatal(err)
	}
	r := request{Version: protocolVersion, Base: opts.base, Candidate: opts.candidate, Policy: opts.policy}
	runPrivate := func(req request) (response, int) {
		t.Helper()
		data, err := encode(req, maxRequest)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		status := worker(bytes.NewReader(data), &out)
		if status != 0 {
			return response{}, status
		}
		result, err := decodeResponse(out.Bytes(), req)
		if err != nil {
			t.Fatal(err)
		}
		return result, status
	}
	result, status := runPrivate(r)
	if status != 0 || result.Report == nil || result.Report.Status != "allowed" {
		t.Fatal(result, status)
	}
	missing := r
	missing.Policy = filepath.Join(t.TempDir(), "missing")
	result, status = runPrivate(missing)
	if status != 0 || result.Report != nil || result.Diagnostic != "policy: cannot open input" {
		t.Fatal(result, status)
	}
	missing = r
	missing.Host = filepath.Join(t.TempDir(), "missing")
	result, status = runPrivate(missing)
	if status != 0 || result.Report != nil || result.Diagnostic != "host snapshot: cannot open input" {
		t.Fatal(result, status)
	}
	incomplete := r
	incomplete.Candidate.Environment = "incomplete"
	result, status = runPrivate(incomplete)
	if status != 0 || result.Report != nil || !strings.Contains(result.Diagnostic, "schema_incomplete") {
		t.Fatal(result, status)
	}
	var out bytes.Buffer
	if worker(strings.NewReader("malformed"), &out) != 2 || out.Len() != 0 {
		t.Fatal("malformed request output")
	}
	data, _ := encode(r, maxRequest)
	if worker(bytes.NewReader(data), shortWriter{}) != 2 {
		t.Fatal("short private output accepted")
	}
	if worker(failingReader{}, &out) != 2 {
		t.Fatal("read failure accepted")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
