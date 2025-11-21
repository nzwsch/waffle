// dice/monitor.go
package main

import (
	"time"
)

// 実際にはもっと増やしてよい
type Metrics struct {
	Timestamp  time.Time `json:"timestamp"`
	CPUPercent float64   `json:"cpu_percent"`
	RSSBytes   int64     `json:"rss_bytes"`
	FPS        float64   `json:"fps"`
}

// まずはインターフェイスだけ定義
type Monitor interface {
	Current(pid int) (Metrics, error)
	// 将来的に時系列取得など:
	// History(since time.Time, limit int) ([]Metrics, error)
}

// モック実装： 適当な値を返すだけ
type MockMonitor struct{}

func NewMockMonitor() *MockMonitor {
	return &MockMonitor{}
}

func (m *MockMonitor) Current(pid int) (Metrics, error) {
	return Metrics{
		Timestamp:  time.Now(),
		CPUPercent: 10.0,      // ダミー
		RSSBytes:   50 * 1024, // ダミー
		FPS:        60.0,      // ダミー
	}, nil
}
