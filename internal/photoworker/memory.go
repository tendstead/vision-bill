package photoworker

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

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
