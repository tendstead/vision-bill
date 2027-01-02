package photoworker

import (
	"fmt"
	"os"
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
	for _, pair := range [][2]string{{"memory.max", "memory.current"}, {"memory/memory.limit_in_bytes", "memory/memory.usage_in_bytes"}} {
		const root = "/sys/fs/cgroup/"
		if limit, ok := number(root + pair[0]); ok {
			used, ok := number(root + pair[1])
			if !ok {
				return 0
			}
			free = min(free, limit-used)
		}
	}
	return free
}
