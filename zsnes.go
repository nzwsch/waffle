package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type ZSNESStatus struct {
	Running    bool       `json:"running"`
	PID        int        `json:"pid"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	ExitErr    string     `json:"exit_err,omitempty"`
	StartCount int64      `json:"start_count"`
	StopCount  int64      `json:"stop_count"`
}

type ZSNESConfig struct {
	Cmd          string   // 実行コマンド ("flatpak" or "/usr/bin/zsnes" など)
	Args         []string // コマンドライン引数
	UseFlatpak   bool     // --use-flatpak のとき true
	FlatpakAppID string   // "io.github.xyproto.zsnes"
}

type ZSNESManager struct {
	mu         sync.Mutex
	cfg        ZSNESConfig
	cmd        *exec.Cmd
	startedAt  *time.Time
	exitErr    error
	startCount int64
	stopCount  int64
}

func NewZSNESManager(cfg ZSNESConfig) *ZSNESManager {
	return &ZSNESManager{cfg: cfg}
}

// Start: ctx をやめて、独立して動かす
func (m *ZSNESManager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd != nil && m.cmd.Process != nil && m.cmd.ProcessState == nil {
		// すでに動いている
		return nil
	}

	cmd := exec.Command(m.cfg.Cmd, m.cfg.Args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	now := time.Now()
	m.cmd = cmd
	m.startedAt = &now
	m.exitErr = nil
	m.startCount++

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

	// まず終了要求を出す
	if m.cfg.UseFlatpak && m.cfg.FlatpakAppID != "" {
		// flatpak モード: flatpak kill を使う
		killCmd := exec.Command("flatpak", "kill", m.cfg.FlatpakAppID)

		if out, err := killCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("flatpak kill failed: %w (output=%s)", err, string(out))
		}
	} else {
		// ネイティブ版: プロセスに SIGTERM
		if err := m.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("failed to send SIGTERM: %w", err)
		}
	}

	m.stopCount++ // ★ 停止回数インクリメント

	// ZSNES / flatpak run の終了を待つ（Soft timeout 付きでもよいが、まずは素直に Wait）
	if m.cmd.ProcessState == nil {
		if err := m.cmd.Wait(); err != nil {
			// 終了コード/シグナルを解析
			if ee, ok := err.(*exec.ExitError); ok {
				if status, ok2 := ee.Sys().(syscall.WaitStatus); ok2 {
					exitCode := status.ExitStatus()
					sig := status.Signal()

					// --use-flatpak のとき:
					// SIGKILL (9) / exit 137 は「flatpak kill 由来」として正常扱いにする
					if m.cfg.UseFlatpak && (exitCode == 137 || sig == syscall.SIGKILL) {
						// ログだけ残して正常終了扱い
						fmt.Fprintf(os.Stderr, "ZSNES (flatpak) killed by signal %d (exit=%d), treating as normal stop\n", sig, exitCode)
						m.exitErr = nil
						m.cmd = nil
						return nil
					}
				}
			}
			// それ以外はエラーとして返す
			m.exitErr = err
			m.cmd = nil
			return fmt.Errorf("zsnes process exited with error: %w", err)
		}
	}

	// 正常終了扱い
	m.cmd = nil
	m.exitErr = nil
	return nil
}

func (m *ZSNESManager) Status() ZSNESStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	st := ZSNESStatus{
		StartCount: m.startCount,
		StopCount:  m.stopCount,
	}
	if m.cmd != nil && m.cmd.Process != nil {
		st.PID = m.cmd.Process.Pid
		st.Running = m.cmd.ProcessState == nil
	}
	if m.startedAt != nil {
		st.StartedAt = m.startedAt
	}
	if m.exitErr != nil {
		st.ExitErr = m.exitErr.Error()
	}
	return st
}
