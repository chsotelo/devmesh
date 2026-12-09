package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/chsotelo/devmesh/ui/internal/auth"
)

// runtimeInfo is what a running panel leaves in its state directory, so "dm ui link" knows
// where it listens.
type runtimeInfo struct {
	PID int    `json:"pid"`
	URL string `json:"url"`
}

func runtimePath(dir string) string { return filepath.Join(dir, "running.json") }

func writeRuntime(dir string, info runtimeInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return auth.WriteFile(runtimePath(dir), data)
}

func removeRuntime(dir string) { _ = os.Remove(runtimePath(dir)) }

// readRuntime returns the running panel's details, if its process is still alive.
func readRuntime(dir string) (runtimeInfo, bool) {
	var info runtimeInfo
	data, err := os.ReadFile(runtimePath(dir))
	if err != nil || json.Unmarshal(data, &info) != nil || info.PID <= 1 || info.URL == "" {
		return info, false
	}
	if err := syscall.Kill(info.PID, 0); err != nil && err != syscall.EPERM {
		return info, false
	}
	return info, true
}

// openBrowser shows url in the user's browser. Failing is fine: the link is on the terminal.
func openBrowser(url string) {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"open", url}}
	default:
		candidates = [][]string{{"termux-open-url", url}, {"xdg-open", url}}
	}
	for _, c := range candidates {
		path, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c[1:]...)
		if cmd.Start() == nil {
			go func() { _ = cmd.Wait() }()
			return
		}
	}
}
