package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Metrics: さっき提案した拡張版
type Metrics struct {
	Timestamp  time.Time `json:"timestamp"`
	PID        int       `json:"pid"`
	CPUPercent float64   `json:"cpu_percent"`
	RSSBytes   int64     `json:"rss_bytes"`
	VSZBytes   int64     `json:"vsz_bytes"`
	Threads    int       `json:"threads"`
	FPS        float64   `json:"fps"` // いまは 0 固定
}

// Monitor インターフェイス: PID を指定してメトリクスを取得
type Monitor interface {
	Current(pid int) (Metrics, error)
}

// 内部で CPU 使用率計算のための前回サンプルを保持
type cpuSample struct {
	procTicks uint64    // utime + stime
	sysTicks  uint64    // /proc/stat の合計
	ts        time.Time // 取得時刻（必要なら）
}

type ProcMonitor struct {
	mu      sync.Mutex
	samples map[int]cpuSample
}

func NewProcMonitor() *ProcMonitor {
	return &ProcMonitor{
		samples: make(map[int]cpuSample),
	}
}

// Current: /proc/<pid> から情報を取得して Metrics を返す
func (m *ProcMonitor) Current(pid int) (Metrics, error) {
	now := time.Now()

	// /proc/<pid>/stat を読む
	statPath := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	statContent, err := os.ReadFile(statPath)
	if err != nil {
		return Metrics{}, fmt.Errorf("read %s: %w", statPath, err)
	}

	// /proc/stat の CPU 行を読む
	sysTicks, err := readSystemCPUTicks()
	if err != nil {
		return Metrics{}, fmt.Errorf("read /proc/stat: %w", err)
	}

	// statContent をパース
	procTicks, rssBytes, vszBytes, threads, err := parseProcStat(statContent)
	if err != nil {
		return Metrics{}, fmt.Errorf("parse %s: %w", statPath, err)
	}

	// CPU% を計算
	cpuPercent := m.computeCPUPercent(pid, procTicks, sysTicks, now)

	metrics := Metrics{
		Timestamp:  now,
		PID:        pid,
		CPUPercent: cpuPercent,
		RSSBytes:   rssBytes,
		VSZBytes:   vszBytes,
		Threads:    threads,
		FPS:        0.0, // 現状は計測手段がないので 0
	}

	return metrics, nil
}

// /proc/stat の 1 行目 ("cpu ...") の tick 合計を取得
func readSystemCPUTicks() (uint64, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		// fields[0] = "cpu"
		var total uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				continue
			}
			total += v
		}
		return total, nil
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	return 0, fmt.Errorf("cpu line not found in /proc/stat")
}

// /proc/<pid>/stat の内容から utime+stime, rssBytes, vszBytes, threads を取り出す
// 参考: man 5 proc の /proc/[pid]/stat
func parseProcStat(content []byte) (procTicks uint64, rssBytes int64, vszBytes int64, threads int, err error) {
	s := string(content)

	// comm (2番目のフィールド) が () を含むので、その部分を一旦外す
	// 例: "1234 (zsnes) R 1 2 3 ..."
	// 最初の "(" と最後の ")" を見つけて、その外側を分解する
	lparen := strings.IndexByte(s, '(')
	rparen := strings.LastIndexByte(s, ')')
	if lparen == -1 || rparen == -1 || rparen <= lparen {
		return 0, 0, 0, 0, fmt.Errorf("invalid stat format: cannot find comm field")
	}

	before := strings.TrimSpace(s[:lparen])
	after := strings.TrimSpace(s[rparen+1:])

	// before: pid
	// after: state ppid ... utime stime ...
	beforeFields := strings.Fields(before)
	afterFields := strings.Fields(after)

	if len(beforeFields) < 1 {
		return 0, 0, 0, 0, fmt.Errorf("unexpected stat format (beforeFields)")
	}
	// 安全のためフィールド数チェック（最低でも 22〜24 は欲しい）
	if len(afterFields) < 22 {
		return 0, 0, 0, 0, fmt.Errorf("unexpected stat format (afterFields too short)")
	}

	// afterFields のインデックス（0始まり）:
	//  0: state
	//  1: ppid
	//  ...
	// 13: utime  (フィールド14)
	// 14: stime  (フィールド15)
	// 19: num_threads (フィールド20)
	// 21: starttime (フィールド22)
	// 22: vsize (フィールド23)
	// 23: rss   (フィールド24)

	utimeStr := afterFields[13]
	stimeStr := afterFields[14]
	threadsStr := afterFields[19]
	vsizeStr := afterFields[22]
	rssStr := afterFields[23]

	utime, err := strconv.ParseUint(utimeStr, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("parse utime: %w", err)
	}
	stime, err := strconv.ParseUint(stimeStr, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("parse stime: %w", err)
	}
	procTicks = utime + stime

	threads64, err := strconv.ParseInt(threadsStr, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("parse threads: %w", err)
	}
	threads = int(threads64)

	// vsize はバイト単位
	vsize, err := strconv.ParseInt(vsizeStr, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("parse vsize: %w", err)
	}
	vszBytes = vsize

	// rss は「ページ数」なので、ページサイズと掛ける
	rssPages, err := strconv.ParseInt(rssStr, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("parse rss: %w", err)
	}
	pageSize := int64(os.Getpagesize())
	rssBytes = rssPages * pageSize

	return procTicks, rssBytes, vszBytes, threads, nil
}

// CPU% 計算: (ΔprocTicks / ΔsysTicks) * 100 * NumCPU
// 初回呼び出しや ΔsysTicks<=0 のときは 0 を返す
func (m *ProcMonitor) computeCPUPercent(pid int, procTicks, sysTicks uint64, ts time.Time) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	prev, ok := m.samples[pid]
	m.samples[pid] = cpuSample{
		procTicks: procTicks,
		sysTicks:  sysTicks,
		ts:        ts,
	}
	if !ok {
		// 初回は前回サンプルがないので 0%
		return 0.0
	}

	dProc := procTicks - prev.procTicks
	dSys := sysTicks - prev.sysTicks
	if dSys == 0 {
		return 0.0
	}

	// 複数CPU の場合にだいたい top に近い値にするため * NumCPU
	return (float64(dProc) / float64(dSys)) * 100.0 * float64(runtime.NumCPU())
}
