package photoworker

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// The root of a private Docker cgroup namespace is the container. Prefer
// local events so a nested cgroup does not count towards this worker.
func oomReader() func() int64 {
	for _, path := range []string{"/sys/fs/cgroup/memory.events.local", "/sys/fs/cgroup/memory.events", "/sys/fs/cgroup/memory/memory.oom_control"} {
		read := func() int64 {
			b, err := os.ReadFile(path)
			if err != nil {
				return -1
			}
			return parseOOMKills(b)
		}
		if read() >= 0 {
			return read
		}
	}
	return func() int64 { return -1 }
}

func parseOOMKills(data []byte) int64 {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "oom_kill" {
			n, err := strconv.ParseInt(fields[1], 10, 64)
			if err == nil && n >= 0 {
				return n
			}
		}
	}
	return -1
}

// Counters identify the cgroup, not the victim. Require both pieces of evidence.
func likelyOOM(before, after int64, signal syscall.Signal) bool {
	return signal == syscall.SIGKILL && before >= 0 && after > before
}

func number(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

func kib(path, key string) int64 {
	b, _ := os.ReadFile(path)
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.HasPrefix(line, key) {
			var n int64
			fmt.Sscan(strings.TrimPrefix(line, key), &n)
			return n << 10
		}
	}
	return 0
}

func resident(pid int) int64 { return kib(fmt.Sprintf("/proc/%d/status", pid), "VmRSS:") }

// Check both host and container. This is a conservative admission check,
// not a reservation or a separate cgroup for the worker.
func headroom() int64 {
	free := kib("/proc/meminfo", "MemAvailable:")
	if free <= 0 {
		return -1
	}
	return memoryAvailable(cgroupDirs("memory"), free)
}

// Docker normally exposes the container at the mount root. In a shared
// namespace also check the process cgroup and each visible ancestor.
func cgroupDirs(controller string) []string {
	data, _ := os.ReadFile("/proc/self/cgroup")
	const root = "/sys/fs/cgroup"
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.SplitN(line, ":", 3)
		if len(fields) != 3 {
			continue
		}
		base := root
		if fields[1] != "" {
			if !strings.Contains(","+fields[1]+",", ","+controller+",") {
				continue
			}
			base = filepath.Join(root, controller)
		}
		dir := filepath.Join(base, filepath.Clean("/"+fields[2]))
		var dirs []string
		for ; dir != base; dir = filepath.Dir(dir) {
			dirs = append(dirs, dir)
		}
		if len(dirs) == 0 || base != root {
			dirs = append(dirs, base)
		}
		return dirs
	}
	return nil
}

func memoryAvailable(dirs []string, free int64) int64 {
	if len(dirs) == 0 {
		return -1
	}
	for _, dir := range dirs {
		maxFile, usedFile := "memory.max", "memory.current"
		b, err := os.ReadFile(filepath.Join(dir, maxFile))
		if os.IsNotExist(err) {
			b, err = os.ReadFile(filepath.Join(dir, "memory.limit_in_bytes"))
			usedFile = "memory.usage_in_bytes"
		}
		if err != nil {
			return -1
		}
		value := strings.TrimSpace(string(b))
		if value == "max" {
			continue
		}
		limit, err := strconv.ParseInt(value, 10, 64)
		used, ok := number(filepath.Join(dir, usedFile))
		if err != nil || limit < 0 || !ok || used < 0 {
			return -1
		}
		free = min(free, max(0, limit-used))
	}
	return free
}

func cpuCapacity() float64 {
	return cpuLimit(cgroupDirs("cpu"), float64(runtime.NumCPU()))
}

func cpuLimit(dirs []string, cores float64) float64 {
	if len(dirs) == 0 {
		return -1
	}
	for _, dir := range dirs {
		var quota, period int64
		b, err := os.ReadFile(filepath.Join(dir, "cpu.max"))
		if os.IsNotExist(err) {
			var ok bool
			quota, ok = number(filepath.Join(dir, "cpu.cfs_quota_us"))
			if !ok {
				return -1
			}
			if quota == -1 {
				continue
			}
			period, _ = number(filepath.Join(dir, "cpu.cfs_period_us"))
		} else {
			if strings.HasPrefix(string(b), "max ") {
				continue
			}
			if _, err := fmt.Sscan(string(b), &quota, &period); err != nil {
				return -1
			}
		}
		if quota <= 0 || period <= 0 {
			return -1
		}
		cores = min(cores, float64(quota)/float64(period))
	}
	return cores
}
