package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	stateBusy       = "busy"
	stateIdle       = "idle"
	stateWaiting    = "waiting"
	stateBackground = "background" // turn ended, but a background command is still running
	stateClosed     = "closed"
	stateNotStarted = "not_started"
	stateStarting   = "starting"
	stateNeedsTrust = "needs_trust"
	stateFailed     = "failed"
	stateTimeout    = "timeout"
	stateCleared    = "cleared" // the thread moved to a new session
	stateDone       = "done"    // finished and archived
)

// Session is one entry of Claude Code's registry of running sessions.
type Session struct {
	PID             int    `json:"pid"`
	SessionID       string `json:"sessionId"`
	Name            string `json:"name"`
	Cwd             string `json:"cwd"`
	Status          string `json:"status"`
	WaitingFor      string `json:"waitingFor"`
	StatusUpdatedAt int64  `json:"statusUpdatedAt"`
}

func claudeDir() string { return homePath("CLAUDE_CONFIG_DIR", ".claude") }

// liveSessions returns running sessions by session ID.
func liveSessions() (map[string]Session, error) {
	dir := filepath.Join(claudeDir(), "sessions")
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("Claude Code's session registry is missing at %s; this Claude Code version may store it elsewhere", dir)
	}
	files, err := filepath.Glob(filepath.Join(dir, "[0-9]*.json"))
	if err != nil {
		return nil, err
	}
	live := map[string]Session{}
	for _, f := range files {
		s, err := readSession(f)
		if errors.Is(err, os.ErrNotExist) {
			continue // closed while we were reading
		}
		if err != nil {
			return nil, err
		}
		if err := syscall.Kill(s.PID, 0); err == nil || errors.Is(err, syscall.EPERM) {
			live[s.SessionID] = s
		}
	}
	return live, nil
}

// readSession retries briefly, since the file may be read mid-write.
func readSession(path string) (Session, error) {
	var s Session
	var err error
	for range 5 {
		var data []byte
		if data, err = os.ReadFile(path); err != nil {
			return s, err
		}
		if err = json.Unmarshal(data, &s); err == nil && s.SessionID != "" && s.PID > 0 {
			return s, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return s, fmt.Errorf("%s doesn't look like a Claude Code session file (%v)", path, err)
}

// transcriptPath checks each folder for the file. A glob would list every
// folder's contents, which is slow with thousands of saved conversations.
func transcriptPath(sessionID string) string {
	root := filepath.Join(claudeDir(), "projects")
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		path := filepath.Join(root, d.Name(), sessionID+".jsonl")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// stateOf gives a session's state. A new session is briefly idle before it
// takes its first prompt; it has no transcript yet, so that isn't "idle" here.
func stateOf(live map[string]Session, sessionID string) string {
	s, ok := live[sessionID]
	switch {
	case !ok && transcriptPath(sessionID) == "":
		return stateNotStarted
	case !ok:
		return stateClosed
	case s.Status == "", s.Status == stateIdle && transcriptPath(sessionID) == "":
		return stateStarting
	case s.Status == "shell":
		return stateBackground
	}
	return s.Status
}

func cmux(args ...string) ([]byte, error) {
	cmd := exec.Command("cmux", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("cmux is not on the PATH; run this inside a cmux tab")
		}
		return nil, fmt.Errorf("cmux %s failed: %s", args[0], strings.TrimSpace(stderr.String()+" "+stdout.String()))
	}
	return stdout.Bytes(), nil
}

// callerPane is the pane this command was run from.
func callerPane() (string, error) {
	data, err := cmux("identify")
	if err != nil {
		return "", err
	}
	var v struct {
		Caller struct {
			Pane string `json:"pane_ref"`
		} `json:"caller"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Caller.Pane == "" {
		return "", errors.New("cmux identify didn't report the current pane; run this inside a cmux tab")
	}
	return v.Caller.Pane, nil
}

var surfaceRE = regexp.MustCompile(`\bsurface:\d+\b`)

func newTab(pane, cwd, command string) (string, error) {
	data, err := cmux("new-surface", "--pane", pane, "--working-directory", cwd, "--focus", "false", "--command", command)
	if err != nil {
		return "", err
	}
	ref := surfaceRE.FindString(string(data))
	if ref == "" {
		return "", fmt.Errorf("cmux new-surface gave unexpected output: %s", strings.TrimSpace(string(data)))
	}
	return ref, nil
}

// Tab is where a session is shown in cmux.
type Tab struct {
	Surface   string `json:"surface_id"`
	Workspace string `json:"workspace_id"`
}

func findTab(sessionID string) (Tab, error) {
	data, err := cmux("sessions", "list", "--json", "--session", sessionID)
	if err != nil {
		return Tab{}, err
	}
	var v struct {
		Sessions *[]Tab `json:"sessions"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Sessions == nil {
		return Tab{}, errors.New("cmux sessions list gave unexpected output")
	}
	for _, t := range *v.Sessions {
		if t.Surface != "" && t.Workspace != "" {
			return t, nil
		}
	}
	return Tab{}, fmt.Errorf("session %s isn't in a cmux tab", sessionID)
}

func screen(surface string) string {
	data, err := cmux("read-screen", "--surface", surface, "--lines", "40")
	if err != nil {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimRight(l, " \t\r"); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-15):], "\n")
}
