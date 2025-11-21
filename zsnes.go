package main

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type ZSNESStatus struct {
	Running   bool       `json:"running"`
	PID       int        `json:"pid"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	ExitErr   string     `json:"exit_err,omitempty"`
}

type ZSNESConfig struct {
	Cmd  string   // "zsnes" 直叩き or "flatpak"
	Args []string // flatpak run の引数など
}

type ZSNESManager struct {
	mu        sync.Mutex
	cfg       ZSNESConfig
	cmd       *exec.Cmd
	startedAt *time.Time
	exitErr   error
}

func NewZSNESManager(cfg ZSNESConfig) *ZSNESManager {
	return &ZSNESManager{cfg: cfg}
}

// Start: すでに動いていたら何もしない / エラーにするかは好み
func (m *ZSNESManager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd != nil && m.cmd.Process != nil && m.cmd.ProcessState == nil {
		// すでに動いている
		return nil
	}

	cmd := exec.CommandContext(ctx, m.cfg.Cmd, m.cfg.Args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return err
	}
	now := time.Now()
	m.cmd = cmd
	m.startedAt = &now
	m.exitErr = nil

	// 非同期で Wait
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.exitErr = err
	}()

	return nil
}

func (m *ZSNESManager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd == nil || m.cmd.Process == nil {
		return nil
	}

	// とりあえず SIGTERM → 終わらなければ SIGKILL 等は後で調整
	if err := m.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	return nil
}

func (m *ZSNESManager) isRunningLocked() bool {
	if m.cmd == nil || m.cmd.Process == nil {
		return false
	}
	// ProcessState が nil の間はまだ生きている
	return m.cmd.ProcessState == nil
}

func (m *ZSNESManager) Status() ZSNESStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	st := ZSNESStatus{}
	if m.cmd != nil && m.cmd.Process != nil {
		st.PID = m.cmd.Process.Pid
		st.Running = m.isRunningLocked()
	}
	if m.startedAt != nil {
		st.StartedAt = m.startedAt
	}
	if m.exitErr != nil {
		st.ExitErr = m.exitErr.Error()
	}
	return st
}
