package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
)

type App struct {
	manager *ZSNESManager
	monitor Monitor
}

func main() {
	port := flag.String("port", "8080", "HTTP listen port")
	zsnesPath := flag.String("zsnes-path", "/usr/bin/zsnes", "Path to zsnes executable")
	useFlatpak := flag.Bool("use-flatpak", false, "Use flatpak to run ZSNES")
	flag.Parse()

	var cfg ZSNESConfig

	if *useFlatpak {
		log.Println("Launching ZSNES via flatpak")
		cfg = ZSNESConfig{
			Cmd:          "flatpak",
			Args:         []string{"run", "io.github.xyproto.zsnes"},
			UseFlatpak:   true,
			FlatpakAppID: "io.github.xyproto.zsnes",
		}
	} else {
		log.Printf("Launching native ZSNES: %s\n", *zsnesPath)
		cfg = ZSNESConfig{
			Cmd:        *zsnesPath,
			Args:       []string{},
			UseFlatpak: false,
		}
	}

	manager := NewZSNESManager(cfg)
	monitor := NewProcMonitor()
	app := &App{
		manager: manager,
		monitor: monitor,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/zsnes/start", app.handleStart)
	mux.HandleFunc("/zsnes/stop", app.handleStop)
	mux.HandleFunc("/zsnes/status", app.handleStatus)
	mux.HandleFunc("/metrics", app.handleMetrics)

	addr := ":" + *port
	log.Printf("waffle (zsnes monitor) listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func (a *App) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := a.manager.Start(); err != nil {
		http.Error(w, "failed to start zsnes: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := a.manager.Stop(); err != nil {
		http.Error(w, "failed to stop zsnes: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := a.manager.Status()
	writeJSON(w, http.StatusOK, status)
}

func (a *App) handleMetrics(w http.ResponseWriter, r *http.Request) {
	status := a.manager.Status()
	if !status.Running || status.PID == 0 {
		http.Error(w, "zsnes not running", http.StatusBadRequest)
		return
	}

	m, err := a.monitor.Current(status.PID)
	if err != nil {
		http.Error(w, "failed to get metrics: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
