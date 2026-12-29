package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type entry struct {
	Type      string `json:"type"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
	Meta      bool   `json:"isMeta"`
	Sidechain bool   `json:"isSidechain"`
	Compact   bool   `json:"isCompactSummary"`
	Origin    *struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
		Body string `json:"body"`
	} `json:"origin"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// eachEntry calls fn for every transcript line until it returns false. Lines
// can be many megabytes long, so bufio.Scanner's limit doesn't suit. A line
// that isn't valid JSON is skipped: the last one may be half written.
func eachEntry(path string, fn func(*entry) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e entry
			if json.Unmarshal(line, &e) == nil && !fn(&e) {
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func firstCwd(path string) (cwd string) {
	eachEntry(path, func(e *entry) bool { cwd = e.Cwd; return cwd == "" })
	return cwd
}

// speech returns who said what, or an empty text for anything that isn't
// conversation: thinking, tool traffic, subagents and injected context.
func (e *entry) speech() (who, text string) {
	if e.Sidechain || e.Compact {
		return "", ""
	}
	switch {
	case e.Type == "assistant":
		who = "Claude"
	case e.Type == "user" && e.Origin != nil && e.Origin.Kind == "peer":
		return "Session " + e.Origin.Name, strings.TrimSpace(e.Origin.Body)
	case e.Type == "user" && !e.Meta && (e.Origin == nil || e.Origin.Kind == "human"):
		who = "User"
	default:
		return "", ""
	}
	var s string
	if json.Unmarshal(e.Message.Content, &s) == nil {
		return who, strings.TrimSpace(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return "", ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return who, strings.Join(parts, "\n\n")
}

func readConversation(w io.Writer, sessionID string, last int) error {
	path := transcriptPath(sessionID)
	if path == "" {
		return fmt.Errorf("no saved conversation for session %s", sessionID)
	}
	var msgs []string
	total := 0
	err := eachEntry(path, func(e *entry) bool {
		if who, text := e.speech(); text != "" {
			total++
			msgs = append(msgs, fmt.Sprintf("## %s (%s)\n\n%s\n", who, e.Timestamp, text))
			if len(msgs) > last {
				msgs = msgs[1:]
			}
		}
		return true
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "Session %s, last %d of %d messages\n\n", sessionID, len(msgs), total)
	_, err = io.WriteString(w, strings.Join(msgs, "\n"))
	return err
}

type hit struct {
	Source    string `json:"source"`
	Slug      string `json:"slug,omitempty"`
	Title     string `json:"title,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	State     string `json:"state,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	Modified  string `json:"modified,omitempty"`
	Path      string `json:"path,omitempty"`
	Snippet   string `json:"snippet,omitempty"`
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// match reports whether text has every word of the query, and the line that
// has the most of them.
func match(text string, words []string) (string, bool) {
	lower := strings.ToLower(text)
	for _, w := range words {
		if !strings.Contains(lower, w) {
			return "", false
		}
	}
	best, score := "", 0
	for _, line := range strings.Split(text, "\n") {
		n := 0
		for _, w := range words {
			if strings.Contains(strings.ToLower(line), w) {
				n++
			}
		}
		if n > score {
			best, score = line, n
		}
	}
	return clip(best, 200), true
}

func find(p *Project, query string, all bool) ([]hit, error) {
	words := strings.Fields(strings.ToLower(query))
	ts, err := p.threads()
	if err != nil {
		return nil, err
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	hits := []hit{}
	search := func(h hit) {
		if data, err := os.ReadFile(h.Path); err == nil {
			var ok bool
			if h.Snippet, ok = match(string(data), words); ok {
				hits = append(hits, h)
			}
		}
	}
	search(hit{Source: "notes", Path: filepath.Join(p.Dir, "notes.md")})
	search(hit{Source: "project", Path: filepath.Join(p.Dir, "project.md")})
	seen := map[string]bool{os.Getenv("CLAUDE_CODE_SESSION_ID"): true}
	past := map[string]Thread{}
	for _, t := range ts {
		for _, id := range t.Past {
			past[id] = t
		}
		seen[t.SessionID] = true
		h := hit{Slug: t.Slug, Title: t.Title, SessionID: t.SessionID, State: stateOf(live, t.SessionID)}
		if s, ok := match(t.Slug+" "+t.Title, words); ok {
			h.Source, h.Snippet = "title", s
			hits = append(hits, h)
		}
		h.Source, h.Path = "result", p.result(t.Slug)
		search(h)
		h.Source, h.Path = "brief", p.brief(t.Slug)
		search(h)
	}
	if !all {
		return hits, nil
	}
	data, err := cmux("vault", "search", query, "--limit", "20", "--json")
	if err != nil {
		return nil, err
	}
	var v struct {
		Sessions *[]struct {
			Agent    string `json:"agent"`
			ID       string `json:"session_id"`
			Title    string `json:"title"`
			Cwd      string `json:"cwd"`
			Modified string `json:"modified"`
			File     string `json:"file"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Sessions == nil {
		return nil, errors.New("cmux vault search gave unexpected output")
	}
	for _, s := range *v.Sessions {
		if s.Agent != "claude" || seen[s.ID] {
			continue
		}
		title := clip(s.Title, 120)
		if l, ok := live[s.ID]; ok && l.Name != "" {
			title = l.Name
		}
		h := hit{Source: "other_session", Title: title, SessionID: s.ID, State: stateOf(live, s.ID), Cwd: s.Cwd, Modified: s.Modified, Path: s.File}
		if t, ok := past[s.ID]; ok {
			h.Source, h.Slug = "past_session", t.Slug
		}
		hits = append(hits, h)
	}
	return hits, nil
}
