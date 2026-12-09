package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/auth"
	"github.com/chsotelo/devmesh/ui/internal/config"
)

// runtimeInfo is what a running panel leaves in its state directory, so the other commands
// know where it listens.
type runtimeInfo struct {
	PID int    `json:"pid"`
	URL string `json:"url"`
}

const (
	logName     = "panel.log"
	maxLogSize  = 1 << 20
	startWait   = 8 * time.Second
	startPoll   = 100 * time.Millisecond
	lookupLimit = 500 * time.Millisecond
)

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

// panelURL is the address people are given: the friendly name where this device understands
// it, the number otherwise. Browsers resolve names under "localhost" by themselves; the check
// here is for everything else on the device (and Android's own resolver does not, although
// its browsers do).
func panelURL(cfg config.Config) string {
	if runtime.GOOS == "android" || resolvesHere(config.FriendlyHost) {
		return cfg.FriendlyURL()
	}
	return cfg.URL()
}

func resolvesHere(name string) bool {
	done := make(chan bool, 1)
	go func() {
		addrs, err := net.LookupHost(name)
		ok := err == nil && len(addrs) > 0
		for _, a := range addrs {
			if ip := net.ParseIP(a); ip == nil || !ip.IsLoopback() {
				ok = false
			}
		}
		done <- ok
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(lookupLimit):
		return false
	}
}

// ensureRunning returns the running panel, starting one in the background when there is none.
// The background panel is this same program running "serve", detached from the terminal, with
// its output in panel.log.
func ensureRunning(cfg config.Config) (runtimeInfo, error) {
	if info, ok := readRuntime(cfg.StateDir); ok {
		return info, nil
	}
	if os.Geteuid() == 0 {
		return runtimeInfo{}, errors.New("refusing to run as root: start it as your own user")
	}
	self, err := os.Executable()
	if err != nil {
		return runtimeInfo{}, err
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return runtimeInfo{}, err
	}
	logPath := filepath.Join(cfg.StateDir, logName)
	if st, err := os.Stat(logPath); err == nil && st.Size() > maxLogSize {
		_ = os.Rename(logPath, logPath+".1")
	}
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return runtimeInfo{}, err
	}
	defer logFile.Close()

	args := []string{"serve", "--no-open", "--port", strconv.Itoa(cfg.Port), "--state", stateArg(cfg)}
	if cfg.Demo != "" {
		args = append(args, "--demo", cfg.Demo)
	} else {
		args = append(args, "--dm", cfg.DM)
	}
	cmd := exec.Command(self, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own session: closing the terminal does not stop it
	if err := cmd.Start(); err != nil {
		return runtimeInfo{}, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.Now().Add(startWait)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return runtimeInfo{}, fmt.Errorf("the panel did not start (see %s)", logPath)
		case <-time.After(startPoll):
		}
		if info, ok := readRuntime(cfg.StateDir); ok && info.PID == cmd.Process.Pid {
			return info, nil
		}
	}
	return runtimeInfo{}, fmt.Errorf("the panel did not start in time (see %s)", logPath)
}

// stateArg undoes what Parse adds for the demo, so the child ends up in the same directory.
func stateArg(cfg config.Config) string {
	if cfg.Demo != "" {
		return filepath.Dir(cfg.StateDir)
	}
	return cfg.StateDir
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
