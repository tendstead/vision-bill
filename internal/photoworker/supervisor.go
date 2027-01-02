// Package photoworker manages a single optional local photo processor.
package photoworker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const budget = 1536 << 20
const reserve = 256 << 20

type Status struct {
	Mode      string  `json:"mode"`
	State     string  `json:"state"`
	Enabled   bool    `json:"enabled"`
	Available int64   `json:"available_mib"`
	Required  int64   `json:"required_mib"`
	CPU       float64 `json:"cpu_cores"`
	RSS       int64   `json:"rss_mib"`
	Peak      int64   `json:"peak_mib"`
	Exits     int     `json:"exits"`
}

type child struct {
	baseline int64
	cmd      *exec.Cmd
	done     chan struct{}
	dir      string
	client   *http.Client
}

type Supervisor struct {
	mu        sync.Mutex
	binary    string
	env       []string
	available func() int64
	oomKills  func() int64
	status    Status
	child     *child
	last      time.Time
	failures  int
	closed    bool
}

func New(binary string) *Supervisor {
	return &Supervisor{
		binary:    binary,
		env:       []string{"GOMEMLIMIT=360MiB", "GOMAXPROCS=2", "OMP_NUM_THREADS=2"},
		available: headroom,
		oomKills:  oomReader(),
		status:    Status{Mode: "disabled", State: "disabled"},
	}
}

func (s *Supervisor) Status() Status {
	if s == nil {
		return Status{Mode: "disabled", State: "disabled"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	out.Available = s.available() >> 20
	out.Required = (budget + reserve) >> 20
	out.CPU = cpuCapacity()
	if out.State == "running" {
		out.Required = reserve >> 20
	} else if out.State == "idle" && out.Available < out.Required {
		// Recheck on each query without latching a suspension before first use.
		out.State = "waiting"
		out.Enabled = false
	}
	return out
}

// Configure explicitly clears a previous suspension. Reapplying always restarts the worker.
func (s *Supervisor) Configure(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	restart := mode == s.status.Mode && s.status.State != "idle"
	s.stopLocked("disabled")
	s.failures = 0
	switch mode {
	case "on_demand", "always":
		s.status.Mode = mode
		s.status.State = "idle"
		s.status.Enabled = true
		if mode == "always" || restart {
			s.startLocked()
		}
	default:
		s.status.Mode = "disabled"
	}
}

func (s *Supervisor) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.stopLocked("disabled")
}

func (s *Supervisor) stopLocked(state string) {
	if p := s.child; p != nil {
		s.child = nil
		_ = p.cmd.Process.Kill()
		<-p.done
		os.RemoveAll(p.dir)
	}
	s.status.RSS = 0
	s.status.State = state
	s.status.Enabled = state == "idle"
}

func (s *Supervisor) startLocked() {
	if s.available() < budget+reserve {
		if s.status.Mode == "on_demand" {
			return
		}
		s.stopLocked("memory")
		return
	}
	p, err := s.launch()
	if err != nil {
		if p != nil && s.suspendOOMLocked(p) {
			return
		}
		slog.Warn("photo worker startup failed", "err", err)
		s.stopLocked("failed")
		return
	}
	s.child = p
	s.last = time.Now()
	s.status.State = "running"
	s.sampleLocked()
	go s.monitor(p)
}

// Pass the listener as fd 3. Only the server can traverse the temporary
// directory, even when the child runs as a different user.
func (s *Supervisor) launch() (*child, error) {
	dir, err := os.MkdirTemp("", "vb-photo-")
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(false)
	defer l.Close()
	f, err := l.File()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cmd := exec.Command("/usr/bin/nice", "-n", "19", s.binary)
	cmd.Env = s.env
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stderr = os.Stderr
	if os.Geteuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	}
	baseline := s.oomKills()
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	p := &child{baseline: baseline, cmd: cmd, dir: dir, done: make(chan struct{}), client: &http.Client{
		Timeout: 45 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	go func() { _ = cmd.Wait(); close(p.done); cancel() }()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://worker/", nil)
	res, err := p.client.Do(req)
	if err == nil {
		res.Body.Close()
		if res.StatusCode != 200 {
			err = fmt.Errorf("health status %d", res.StatusCode)
		}
	}
	if err != nil {
		p.reap()
		return p, err
	}
	success = true
	return p, nil
}

func (s *Supervisor) monitor(p *child) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			s.mu.Lock()
			if s.child == p {
				s.failedLocked()
			}
			s.mu.Unlock()
			return
		case now := <-tick.C:
			s.check(now)
		}
	}
}

// A broken socket may arrive just before Wait reports the signal. Give
// the kernel time to reap the child before forcing an unresponsive one out.
func (p *child) reap() {
	select {
	case <-p.done:
	case <-time.After(150 * time.Millisecond):
		_ = p.cmd.Process.Kill()
		<-p.done
		p.baseline = -1 // never label our own kill as an OOM
	}
}

// Call only after p.done. An OOM suspends both modes until an explicit retry.
func (s *Supervisor) suspendOOMLocked(p *child) bool {
	status, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !likelyOOM(p.baseline, s.oomKills(), status.Signal()) {
		return false
	}
	s.status.Exits++
	s.stopLocked("oom")
	slog.Warn("Photo worker suspended after probable out-of-memory kill", "event", "photo_worker_oom", "mode", s.status.Mode, "peak_mib", s.status.Peak)
	return true
}

func (s *Supervisor) failedLocked() {
	p := s.child
	p.reap()
	if s.suspendOOMLocked(p) {
		return
	}
	s.status.Exits++
	s.failures++
	s.stopLocked("idle")
	if s.failures >= 3 {
		s.stopLocked("failed")
		return
	}
	if s.status.Mode == "always" {
		s.startLocked()
	}
}

func (s *Supervisor) sampleLocked() int64 {
	rss := resident(s.child.cmd.Process.Pid)
	s.status.RSS = rss >> 20
	s.status.Peak = max(s.status.Peak, s.status.RSS)
	return rss
}

func (s *Supervisor) check(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.child == nil {
		return
	}
	// Discard older kills of unrelated processes once the worker has
	// survived the event. An OOM counter can advance before Wait completes.
	p := s.child
	if n := s.oomKills(); n >= 0 && n != p.baseline {
		select {
		case <-p.done:
			s.failedLocked()
			return
		case <-time.After(150 * time.Millisecond):
			p.baseline = n
		}
	}
	if s.sampleLocked() > budget || s.available() < reserve {
		s.stopLocked("memory")
		return
	}
	if s.status.Mode == "on_demand" && now.Sub(s.last) >= 10*time.Minute {
		s.stopLocked("idle")
	}
}

func (s *Supervisor) Correct(ctx context.Context, flags string, data []byte) (*http.Response, error) {
	s.mu.Lock()
	if s.status.Enabled && s.child == nil && ctx.Err() == nil {
		s.startLocked()
	}
	p := s.child
	s.last = time.Now()
	s.mu.Unlock()
	if p == nil {
		return nil, errors.New("photo worker unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://worker/"+flags, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	res, err := p.client.Do(req)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.child == p {
		if err != nil && ctx.Err() == nil {
			s.failedLocked()
		} else if err == nil {
			s.failures = 0
		}
	}
	return res, err
}
