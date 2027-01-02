package photoworker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResourceLimits(t *testing.T) {
	dir := t.TempDir()
	dirs := []string{dir}
	put := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if memoryAvailable(dirs, 5000) != -1 || cpuLimit(dirs, 4) != -1 {
		t.Fatal("missing counters treated as unlimited")
	}
	put("memory.limit_in_bytes", "4096")
	put("memory.usage_in_bytes", "1024")
	put("cpu.cfs_quota_us", "50000")
	put("cpu.cfs_period_us", "100000")
	if memoryAvailable(dirs, 5000) != 3072 || cpuLimit(dirs, 4) != 0.5 {
		t.Fatal("v1 limits")
	}
	put("memory.max", "max")
	put("cpu.max", "max 100000")
	if memoryAvailable(dirs, 5000) != 5000 || cpuLimit(dirs, 4) != 4 {
		t.Fatal("unlimited v2")
	}
	put("memory.max", "4096")
	if memoryAvailable(dirs, 5000) != -1 {
		t.Fatal("unreadable usage")
	}
	put("memory.current", "1024")
	put("cpu.max", "150000 100000")
	if memoryAvailable(dirs, 5000) != 3072 || memoryAvailable(dirs, 2000) != 2000 || cpuLimit(dirs, 4) != 1.5 {
		t.Fatal("v2 limits")
	}
	put("memory.max", "invalid")
	if memoryAvailable(dirs, 5000) != -1 {
		t.Fatal("bad limit")
	}
}
