package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Transcripts reach tens of megabytes and the panel is redrawn every few
// seconds, so only their end is read: the first size, then the second if
// Claude's last message isn't in it.
var tailSizes = []int64{256 << 10, 4 << 20}

type panelRow struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	NeedsYou  bool   `json:"needs_you"`
	Detail    string `json:"detail"`
	Since     int64  `json:"since"`
	Context   int64  `json:"context_tokens"`
	Self      bool   `json:"self"`
}

type panelOutput struct {
	Project string     `json:"project"` // empty if the session isn't part of one
	Now     int64      `json:"now"`
	Rows    []panelRow `json:"rows"`
	Closed  int        `json:"closed"`
}

func (p *Project) managerFile() string { return filepath.Join(p.Dir, "manager") }

// setManager remembers the calling session as the project's manager, which is
// whichever session last ran the project, other than its own threads.
func (p *Project) setManager() error {
	id := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if !uuidRE.MatchString(id) || p.manager() == id {
		return nil
	}
	ts, err := p.threads()
	if err != nil {
		return err
	}
	for _, t := range ts {
		if t.SessionID == id {
			return nil
		}
	}
	return p.writeManager(id)
}

func (p *Project) writeManager(id string) error {
	return os.WriteFile(p.managerFile(), []byte(id+"\n"), 0o600)
}

func (p *Project) manager() string {
	data, _ := os.ReadFile(p.managerFile())
	return strings.TrimSpace(string(data))
}

// projectOf finds the project a session manages or is a thread of.
func projectOf(sessionID string) (*Project, []Thread, error) {
	files, err := filepath.Glob(filepath.Join(projectDir("*"), "threads.json"))
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		dir := filepath.Dir(f)
		p := &Project{Name: filepath.Base(dir), Dir: dir}
		ts, err := p.threads()
		if err != nil {
			continue // one damaged project mustn't blank the others' panels
		}
		if p.manager() == sessionID {
			return p, ts, nil
		}
		for _, t := range ts {
			if t.SessionID == sessionID {
				return p, ts, nil
			}
		}
	}
	return nil, nil, nil
}

func panel(sessionID string) (*panelOutput, error) {
	out := &panelOutput{Now: time.Now().UnixMilli(), Rows: []panelRow{}}
	p, ts, err := projectOf(sessionID)
	if err != nil || p == nil {
		return out, err
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	out.Project = p.Name
	add := func(id, name string) bool {
		s, ok := live[id]
		if !ok {
			return false
		}
		row := panelRow{SessionID: id, Name: name, State: stateOf(live, id), Since: s.StatusUpdatedAt, Self: id == sessionID}
		a := readActivity(transcriptPath(id))
		row.Context = a.context
		row.Detail, row.NeedsYou = a.describe(row.State, s.WaitingFor)
		out.Rows = append(out.Rows, row)
		return true
	}
	add(p.manager(), "manager")
	for _, t := range ts {
		name := t.Slug
		if n := live[t.SessionID].Name; n != "" && n != p.address(t.Slug) {
			name = n // you renamed it
		}
		if !add(t.SessionID, name) && t.Done == nil {
			out.Closed++
		}
	}
	return out, nil
}

// activity is what the end of a transcript says a session is doing.
type activity struct {
	text     string // Claude's last message, or "" if a tool call came after it
	tool     string // the last tool call
	question string // of the last call, if it was a question dialog
	recap    string // Claude Code's own recap, if nothing came after it
	context  int64
}

func (a activity) describe(state, waitingFor string) (detail string, needsYou bool) {
	switch state {
	case stateWaiting:
		if a.question != "" {
			return clip(a.question, 200), true
		}
		if waitingFor != "" && a.tool != "" {
			return clip(waitingFor+": "+a.tool, 200), true
		}
		return clip(waitingFor+a.tool, 200), true
	case stateBusy:
		if a.text != "" {
			return clip(firstLine(a.text), 200), false
		}
		return clip(a.tool, 200), false
	case stateBackground:
		return clip(firstLine(a.text), 200), false
	}
	if q := closingQuestion(a.text); q != "" {
		return clip(q, 200), true
	}
	if a.recap != "" {
		return clip(a.recap, 200), false
	}
	return clip(firstLine(a.text), 200), false
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.NewReplacer("**", "", "`", "").Replace(l)
		if l = strings.Trim(l, "#*-> \t"); l != "" {
			return l
		}
	}
	return ""
}

// closingQuestion returns the question a message ends with, if it does.
func closingQuestion(s string) string {
	s = strings.TrimRight(s, "*_ \t\n")
	if !strings.HasSuffix(s, "?") {
		return ""
	}
	return firstLine(s[strings.LastIndex(s, "\n")+1:])
}

func readActivity(path string) activity {
	var a activity
	if path == "" {
		return a
	}
	for _, size := range tailSizes {
		data, whole, err := readTail(path, size)
		if err != nil {
			return a
		}
		var found bool
		if a, found = parseActivity(data); found || whole {
			break
		}
	}
	return a
}

// readTail returns the complete lines in the last size bytes of a file.
func readTail(path string, size int64) (data []byte, whole bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	start := max(0, info.Size()-size)
	data, err = io.ReadAll(io.NewSectionReader(f, start, info.Size()-start))
	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	return data, start == 0, err
}

func parseActivity(data []byte) (a activity, found bool) {
	for _, line := range bytes.Split(data, []byte("\n")) {
		// Most of a transcript is other entries; skip them without decoding.
		if !bytes.Contains(line, []byte(`"assistant"`)) && !bytes.Contains(line, []byte(`"away_summary"`)) {
			continue
		}
		var e struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			Sidechain bool   `json:"isSidechain"`
			Content   any    `json:"content"`
			Message   struct {
				Content json.RawMessage `json:"content"`
				Usage   struct {
					Input  int64 `json:"input_tokens"`
					Read   int64 `json:"cache_read_input_tokens"`
					Create int64 `json:"cache_creation_input_tokens"`
					Output int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) != nil || e.Sidechain {
			continue
		}
		if e.Type == "system" && e.Subtype == "away_summary" {
			s, _ := e.Content.(string)
			a.recap = strings.TrimSpace(strings.TrimSuffix(s, "(turn off recaps in /config)"))
			continue
		}
		if e.Type != "assistant" {
			continue
		}
		var blocks []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if json.Unmarshal(e.Message.Content, &blocks) != nil {
			continue
		}
		found = true
		a.recap = ""
		if u := e.Message.Usage; u.Input+u.Read+u.Create > 0 {
			a.context = u.Input + u.Read + u.Create + u.Output
		}
		for _, b := range blocks {
			switch {
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				a.text, a.tool, a.question = strings.TrimSpace(b.Text), "", ""
			case b.Type == "tool_use":
				a.text = ""
				a.tool, a.question = describeTool(b.Name, b.Input)
			}
		}
	}
	return a, found
}

// describeTool says what a tool call does, in Claude's own words if it gave any.
func describeTool(name string, input json.RawMessage) (what, question string) {
	var in struct {
		Description string `json:"description"`
		Command     string `json:"command"`
		FilePath    string `json:"file_path"`
		Pattern     string `json:"pattern"`
		Query       string `json:"query"`
		Skill       string `json:"skill"`
		Questions   []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	json.Unmarshal(input, &in) // a field of another type leaves the rest usable
	if i := strings.LastIndex(name, "__"); i >= 0 && strings.HasPrefix(name, "mcp__") {
		return name[i+2:], "" // its "description" may be the content it sends
	}
	if name == "AskUserQuestion" && len(in.Questions) > 0 {
		return name, in.Questions[0].Question
	}
	if name == "Bash" && in.Description != "" || name == "Agent" && in.Description != "" {
		return in.Description, ""
	}
	for _, v := range []string{in.Command, filepath.Base(in.FilePath), in.Pattern, in.Query, in.Skill} {
		if v = firstLine(v); v != "" && v != "." {
			return name + " " + v, ""
		}
	}
	return name, ""
}
