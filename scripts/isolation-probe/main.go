// Command isolation-probe is a synthetic qualification helper. It is not
// shipped in release archives and does not evaluate real candidate material.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "unavailable"
	}
	return strings.TrimSpace(string(b))
}

// The harness stages only these maintainer-known synthetic paths. Inspect
// without following links before making any read-only input mount.
func checkStage(root string) error {
	expected := map[string]string{"base": "dir", "candidate": "dir", "trusted": "dir", "base/service.toml": "file", "base/schema.json": "file", "base/stratum.toml": "file", "candidate/service.toml": "file", "candidate/deny.toml": "file", "candidate/schema.json": "file", "candidate/stratum.toml": "file", "candidate/review.toml": "file", "candidate/link.toml": "../base/service.toml", "trusted/review.toml": "file"}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return errors.New("invalid synthetic root")
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		kind, ok := expected[rel]
		if !ok {
			return errors.New("unexpected synthetic member")
		}
		delete(expected, rel)
		switch kind {
		case "dir":
			if !d.IsDir() {
				return errors.New("non-directory synthetic member")
			}
		case "file":
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
				return errors.New("invalid synthetic file")
			}
		default:
			target, err := os.Readlink(p)
			if err != nil || target != kind {
				return errors.New("unexpected synthetic symlink")
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return errors.New("missing synthetic member")
	}
	return nil
}

func inspect(outside string, confined bool) error {
	cgroup := "/sys/fs/cgroup/"
	if os.Getuid() != 65532 || os.Getgid() != 65532 {
		return errors.New("unexpected sandbox identity")
	}
	status := read("/proc/self/status")
	noNewPrivs, capSafe := false, false
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			switch fields[0] {
			case "NoNewPrivs:":
				noNewPrivs = fields[1] == "1"
			case "CapEff:":
				capSafe = strings.Trim(fields[1], "0") == ""
			}
		}
	}
	if !noNewPrivs || !capSafe {
		return errors.New("missing no-new-privileges or capability drop")
	}
	observations := map[string]string{"membership": read("/proc/self/cgroup"), "cpu.max": read(cgroup + "cpu.max"), "cpu.stat": read(cgroup + "cpu.stat"), "memory.max": read(cgroup + "memory.max"), "memory.swap.max": read(cgroup + "memory.swap.max"), "memory.peak": read(cgroup + "memory.peak"), "memory.events": read(cgroup + "memory.events"), "pids.max": read(cgroup + "pids.max"), "routes": read("/proc/net/route"), "mounts": read("/proc/self/mountinfo")}
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	var names []string
	for _, i := range interfaces {
		names = append(names, i.Name)
	}
	observations["interfaces"] = strings.Join(names, ",")
	observations["identity"] = "uid=65532 gid=65532 capabilities=none no_new_privileges=1"
	var envNames []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		envNames = append(envNames, name)
		switch name {
		case "PATH", "HOSTNAME", "HOME", "TERM", "container":
		default:
			return errors.New("unexpected inherited environment name")
		}
	}
	observations["environment_names"] = strings.Join(envNames, ",")
	if err := json.NewEncoder(os.Stdout).Encode(observations); err != nil {
		return err
	}
	quota := strings.Fields(observations["cpu.max"])
	if len(quota) != 2 {
		return errors.New("no effective CPU quota")
	}
	q, e := strconv.Atoi(quota[0])
	p, e2 := strconv.Atoi(quota[1])
	if e != nil || e2 != nil || q <= 0 || p <= 0 || 2*q != p {
		return errors.New("unexpected CPU quota")
	}
	if observations["memory.max"] != "134217728" || observations["memory.swap.max"] != "0" || observations["pids.max"] != "32" {
		return errors.New("unexpected effective cgroup limits")
	}
	if len(names) != 1 || names[0] != "lo" {
		return errors.New("unexpected network interface")
	}
	reads := []string{"/inputs/base/service.toml"}
	writes := []string{"/inputs/base/write-probe", "/write-probe", "/tmp/write-probe", "/var/tmp/write-probe", "/run/write-probe", "/dev/shm/write-probe"}
	if confined {
		reads = []string{"/base/stratum.toml", "/candidate/stratum.toml", "/trusted/review.toml"}
		writes = append(writes, "/base/write-probe", "/candidate/write-probe", "/trusted/write-probe")
		if !strings.HasPrefix(observations["routes"], "Iface") || strings.Contains(observations["routes"], "\n") {
			return errors.New("unexpected routes in confined runtime")
		}
		if err := checkRoleMounts(observations["mounts"]); err != nil {
			return err
		}
	}
	for _, path := range reads {
		if _, err := os.ReadFile(path); err != nil {
			return errors.New("intended read failed")
		}
	}
	for _, path := range writes {
		if err := os.WriteFile(path, []byte("synthetic"), 0600); err == nil {
			return errors.New("unexpected writable path")
		}
	}
	if _, err := os.ReadFile(outside); !os.IsNotExist(err) {
		return errors.New("outside marker visible or ambiguous")
	}
	return nil
}

// Separate role bind mounts must be read-only, and none may contain a
// nested mount. The staged inventory is verified by the trusted host tool.
func checkRoleMounts(mounts string) error {
	roles := map[string]bool{"/base": false, "/candidate": false, "/trusted": false}
	readonlyRoot := false
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			return errors.New("invalid mount inventory")
		}
		if fields[4] == "/" {
			readonlyRoot = fields[5] == "ro" || strings.HasPrefix(fields[5], "ro,")
		}
		for role, seen := range roles {
			if strings.HasPrefix(fields[4], role+"/") {
				return errors.New("unexpected nested role mount")
			}
			if fields[4] != role {
				continue
			}
			if seen || !(fields[5] == "ro" || strings.HasPrefix(fields[5], "ro,")) {
				return errors.New("missing distinct read-only role mount")
			}
			roles[role] = true
		}
	}
	if !readonlyRoot {
		return errors.New("root mount is not read-only")
	}
	for _, seen := range roles {
		if !seen {
			return errors.New("missing role mount")
		}
	}
	return nil
}

func throttle() error {
	stat := func() int64 {
		for _, line := range strings.Split(read("/sys/fs/cgroup/cpu.stat"), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == "nr_throttled" {
				v, _ := strconv.ParseInt(f[1], 10, 64)
				return v
			}
		}
		return -1
	}
	before := stat()
	if before < 0 {
		return errors.New("no throttling counter")
	}
	runtime.GOMAXPROCS(2)
	until := time.Now().Add(800 * time.Millisecond)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			var n uint64
			for time.Now().Before(until) {
				n++
				runtime.KeepAlive(n)
			}
		})
	}
	wg.Wait()
	after := stat()
	fmt.Printf("nr_throttled before=%d after=%d\n", before, after)
	if after <= before {
		return errors.New("CPU throttling not observed")
	}
	return nil
}
func memory() error {
	const cgroup = "/sys/fs/cgroup/"
	if read(cgroup+"memory.max") != "25165824" || read(cgroup+"memory.swap.max") != "0" {
		return errors.New("memory negative control requires verified low cap")
	}
	before, err := memoryKills(read(cgroup + "memory.events"))
	if err != nil || before != 0 {
		return errors.New("initial memory kill counter unavailable or nonzero")
	}
	fmt.Printf("memory.max=%s swap.max=%s events-before=%s\n", read(cgroup+"memory.max"), read(cgroup+"memory.swap.max"), read(cgroup+"memory.events"))
	// Keep the container cgroup alive after the bounded child is killed so the
	// independent host sampler can observe the kernel's actual event counter.
	child := exec.Command("/probe", "memory-child")
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	var exit *exec.ExitError
	if err := child.Run(); !errors.As(err, &exit) {
		return errors.New("memory allocation child did not fail by signal")
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		return errors.New("memory allocation child did not receive SIGKILL")
	}
	after, err := memoryKills(read(cgroup + "memory.events"))
	if err != nil || after <= before {
		return errors.New("kernel memory kill counter did not increase")
	}
	fmt.Printf("verified-oom-kill before=%d after=%d child_signal=9; peak=%s\n", before, after, read(cgroup+"memory.peak"))
	time.Sleep(time.Second)
	return errors.New("verified memory denial")
}

func memoryKills(events string) (int64, error) {
	for _, line := range strings.Split(events, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "oom_kill" {
			return strconv.ParseInt(fields[1], 10, 64)
		}
	}
	return 0, errors.New("missing memory kill counter")
}

func memoryChild() error {
	// Bounded 40 MiB synthetic allocation inside a disposable 24 MiB hard cap.
	// This mode refuses to run unless the effective cap is already in place.
	if read("/sys/fs/cgroup/memory.max") != "25165824" || read("/sys/fs/cgroup/memory.swap.max") != "0" {
		return errors.New("memory negative control requires verified low cap")
	}
	// Give the outside observer a bounded window to attach its cgroup sampler.
	time.Sleep(500 * time.Millisecond)
	chunks := make([][]byte, 0, 40)
	for range 40 {
		b := make([]byte, 1<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		chunks = append(chunks, b)
	}
	runtime.KeepAlive(chunks)
	return errors.New("low memory cap did not terminate the synthetic helper")
}
func endpoint() error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	fmt.Println(listener.Addr().String())
	// Two-minute absolute lifetime, and only local synthetic connects.
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(2 * time.Minute)); err != nil {
		return err
	}
	for {
		c, err := listener.Accept()
		if err != nil {
			return err
		}
		_ = c.Close()
	}
}
func connect(address string) error {
	c, err := net.DialTimeout("tcp", address, 500*time.Millisecond)
	if err != nil {
		return err
	}
	return c.Close()
}
func main() {
	var err error
	if len(os.Args) < 2 {
		err = errors.New("probe mode required")
	} else {
		switch os.Args[1] {
		case "inspect", "inspect-confined":
			if len(os.Args) != 3 {
				err = errors.New("outside marker locator required")
			} else {
				err = inspect(os.Args[2], os.Args[1] == "inspect-confined")
			}
		case "watch-opens":
			if len(os.Args) != 4 {
				err = errors.New("observer root and ready file required")
			} else {
				err = watchOpens(os.Args[2], os.Args[3])
			}
		case "wait":
			time.Sleep(3 * time.Second)
		case "stage":
			if len(os.Args) != 3 {
				err = errors.New("synthetic staging root required")
			} else {
				err = checkStage(os.Args[2])
			}
		case "cpu":
			err = throttle()
		case "memory":
			err = memory()
		case "memory-child":
			err = memoryChild()
		case "endpoint":
			err = endpoint()
		case "connect":
			if len(os.Args) != 3 {
				err = errors.New("address required")
			} else {
				err = connect(os.Args[2])
			}
		default:
			err = errors.New("unknown probe mode")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
