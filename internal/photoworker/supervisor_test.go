package photoworker

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Exercise the real child lifecycle and socket without model downloads.
func TestMain(m *testing.M) {
	if os.Getenv("PHOTO_HELPER") == "1" {
		if os.Getenv("AUTH__SECRET_KEY") != "" {
			os.Exit(2)
		}
		l, err := net.FileListener(os.NewFile(3, "worker"))
		if err != nil {
			os.Exit(3)
		}
		http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" {
				io.Copy(io.Discard, r.Body)
				w.WriteHeader(204)
			}
		}))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestLifecycle(t *testing.T) {
	t.Setenv("AUTH__SECRET_KEY", "test")
	exe, _ := os.Executable()
	s := New(exe)
	defer s.Close()
	s.env = append(s.env, "PHOTO_HELPER=1")
	s.available = func() int64 { return 4 << 30 }
	if s.Status().Enabled {
		t.Fatal("enabled by default")
	}
	s.Configure("on_demand")
	if s.Status().State != "idle" {
		t.Fatal(s.Status())
	}
	res, err := s.Correct(context.Background(), "rd", []byte("sample"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 || s.Status().State != "running" {
		t.Fatal(s.Status())
	}
	s.check(time.Now().Add(11 * time.Minute))
	if s.Status().State != "idle" {
		t.Fatal(s.Status())
	}
	s.Configure("always")
	if s.Status().State != "running" {
		t.Fatal(s.Status())
	}
	s.mu.Lock()
	s.available = func() int64 { return 32 << 20 }
	s.mu.Unlock()
	s.check(time.Now())
	if s.Status().Enabled || s.Status().State != "memory" {
		t.Fatal(s.Status())
	}
	s.Configure("disabled")
	if s.Status().State != "disabled" {
		t.Fatal(s.Status())
	}
}

func TestCrashSuspension(t *testing.T) {
	exe, _ := os.Executable()
	s := New(exe)
	defer s.Close()
	s.env = append(s.env, "PHOTO_HELPER=1")
	s.available = func() int64 { return 4 << 30 }
	s.Configure("always")
	for i := 1; i <= 3; i++ {
		s.mu.Lock()
		p := s.child
		s.mu.Unlock()
		if p == nil {
			t.Fatal(s.Status())
		}
		if err := p.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for s.Status().Exits < i && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if s.Status().Exits != i {
			t.Fatal(s.Status())
		}
	}
	if s.Status().Enabled || s.Status().State != "failed" {
		t.Fatal(s.Status())
	}
	s.Configure("always")
	if s.Status().State != "running" || s.Status().RSS == 0 {
		t.Fatal(s.Status())
	}
}

func TestOOMSuspension(t *testing.T) {
	for _, mode := range []string{"always", "on_demand"} {
		t.Run(mode, func(t *testing.T) {
			exe, _ := os.Executable()
			s := New(exe)
			defer s.Close()
			s.env = append(s.env, "PHOTO_HELPER=1")
			s.available = func() int64 { return 4 << 30 }
			var kills atomic.Int64
			kills.Store(7)
			s.oomKills = kills.Load
			s.Configure(mode)
			res, err := s.Correct(context.Background(), "rd", []byte("sample"))
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			s.mu.Lock()
			p := s.child
			kills.Add(1)
			err = p.cmd.Process.Kill()
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			<-p.done
			deadline := time.Now().Add(3 * time.Second)
			for s.Status().Exits == 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if got := s.Status(); got.State != "oom" || got.Enabled || got.Exits != 1 {
				t.Fatal(got)
			}
			if _, err := s.Correct(context.Background(), "rd", nil); err == nil {
				t.Fatal("restarted without admin retry")
			}
			s.Configure(mode)
			if s.Status().State != "running" {
				t.Fatal(s.Status())
			}
		})
	}
}

func TestUnrelatedOOMDoesNotPoisonNextExit(t *testing.T) {
	exe, _ := os.Executable()
	s := New(exe)
	defer s.Close()
	s.env = append(s.env, "PHOTO_HELPER=1")
	s.available = func() int64 { return 4 << 30 }
	var kills atomic.Int64
	s.oomKills = kills.Load
	s.Configure("always")
	kills.Add(1)
	s.check(time.Now())
	s.mu.Lock()
	p := s.child
	s.mu.Unlock()
	if p == nil {
		t.Fatal(s.Status())
	}
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.Status().Exits == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := s.Status(); got.State != "running" || got.Exits != 1 {
		t.Fatal(got)
	}
}

func TestOOMCounter(t *testing.T) {
	if n := parseOOMKills([]byte("oom 20\noom_kill 4\noom_group_kill 3\n")); n != 4 {
		t.Fatal(n)
	}
	for _, sample := range []string{"", "oom 3", "oom_kill invalid", "oom_kill -1", "oom_group_kill 1"} {
		if parseOOMKills([]byte(sample)) != -1 {
			t.Fatal(sample)
		}
	}
	for _, tc := range []struct {
		before, after int64
		signal        syscall.Signal
		want          bool
	}{
		{1, 2, syscall.SIGKILL, true},
		{1, 1, syscall.SIGKILL, false},
		{-1, 2, syscall.SIGKILL, false},
		{2, -1, syscall.SIGKILL, false},
		{2, 1, syscall.SIGKILL, false},
		{1, 2, syscall.SIGTERM, false},
	} {
		if likelyOOM(tc.before, tc.after, tc.signal) != tc.want {
			t.Fatal(tc)
		}
	}
}

func TestStartupFailure(t *testing.T) {
	s := New("/nonexistent/worker")
	defer s.Close()
	s.available = func() int64 { return 4 << 30 }
	s.Configure("always")
	if s.Status().Enabled || s.Status().State != "failed" {
		t.Fatal(s.Status())
	}
}

func TestIdleAdmission(t *testing.T) {
	s := New("/nonexistent")
	defer s.Close()
	var free int64 = budget + reserve - 1
	s.available = func() int64 { return free }
	s.Configure("on_demand")
	if got := s.Status(); got.Enabled || got.State != "waiting" {
		t.Fatal(got)
	}
	free++
	if got := s.Status(); !got.Enabled || got.State != "idle" {
		t.Fatal(got)
	}
	free = -1
	if s.Status().Enabled {
		t.Fatal("unknown memory must block admission")
	}
	s.Configure("disabled")
	free = 4 << 30
	if s.Status().Enabled {
		t.Fatal("overrode explicit stop")
	}
}
