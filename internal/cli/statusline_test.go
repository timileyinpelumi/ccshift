package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/timileyinpelumi/ccshift/internal/store"
	"github.com/timileyinpelumi/ccshift/internal/term"
)

func statusJSON(id, name string, pct float64) string {
	b, _ := json.Marshal(map[string]any{
		"session_id": id, "session_name": name,
		"context_window": map[string]any{"used_percentage": pct, "context_window_size": 200000},
	})
	return string(b)
}

func (h *harness) status(t *testing.T, stdin string) string {
	t.Helper()
	h.app.In = strings.NewReader(stdin)
	return h.must(t, "statusline")
}

func TestStatuslineRecordsAndRunsThePreviousCommand(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Store.SetInitState(store.InitState{PreviousStatusLine: json.RawMessage(`{"type":"command","command":"node x.js"}`)})
	var gotCmd, gotStdin string
	h.app.Shell = func(_ context.Context, cmd string, stdin []byte) ([]byte, error) {
		gotCmd, gotStdin = cmd, string(stdin)
		return []byte("their line\n"), nil
	}
	in := statusJSON("s1", "api", 41.5)
	if out := h.status(t, in); out != "their line\n" {
		t.Fatalf("out = %q", out)
	}
	if gotCmd != "node x.js" || gotStdin != in {
		t.Fatalf("previous command got %q / %q", gotCmd, gotStdin)
	}
	c, _ := h.app.Store.Context()
	if c["s1"].Percent != 41.5 || c["s1"].Name != "api" || c["s1"].WindowSize != 200000 {
		t.Fatalf("context = %+v", c)
	}
}

func TestStatuslineDefaultLine(t *testing.T) {
	h := testApp(t, term.Exact)
	if out := h.status(t, statusJSON("s1", "api", 41.5)); out != "api · 41%\n" {
		t.Fatalf("out = %q", out)
	}
	h.app.Store.SetInitState(store.InitState{PreviousStatusLine: json.RawMessage(`{"type":"command","command":"broken"}`)})
	h.app.Shell = func(context.Context, string, []byte) ([]byte, error) { return nil, errors.New("exit 1") }
	if out := h.status(t, statusJSON("s1", "api", 41.5)); out != "api · 41%\n" {
		t.Fatalf("failing previous command: out = %q", out)
	}
	h.app.Shell = func(context.Context, string, []byte) ([]byte, error) { return []byte("  \n"), nil }
	if out := h.status(t, statusJSON("s1", "api", 41.5)); out != "api · 41%\n" {
		t.Fatalf("empty previous output: out = %q", out)
	}
}

func TestStatuslineNeverFails(t *testing.T) {
	h := testApp(t, term.Exact)
	for _, in := range []string{"", "garbage", `{"session_id":"s1"}`, `{"context_window":{"used_percentage":null}}`} {
		h.status(t, in)
	}
	if c, _ := h.app.Store.Context(); len(c) != 0 {
		t.Fatalf("recorded context from bad input: %+v", c)
	}
}

func TestContextWarningFiresOncePerThreshold(t *testing.T) {
	h := testApp(t, term.Exact)
	var notes []string
	h.app.Notify = func(title, body string, _ []string) { notes = append(notes, body) }
	for _, pct := range []float64{50, 72, 74, 86, 88} {
		h.status(t, statusJSON("s1", "api", pct))
	}
	if len(notes) != 2 || !strings.Contains(notes[0], "api is at 72%") || !strings.Contains(notes[1], "86%") {
		t.Fatalf("notes = %q", notes)
	}
	// After /compact the percentage drops; crossing again warns again.
	h.status(t, statusJSON("s1", "api", 30))
	h.status(t, statusJSON("s1", "api", 90))
	if len(notes) != 3 || !strings.Contains(notes[2], "90%") {
		t.Fatalf("notes after re-crossing = %q", notes)
	}
}

func TestLsShowsContext(t *testing.T) {
	h := testApp(t, term.Exact)
	h.sessions = twoSessions()
	h.app.Store.SetContext(map[string]store.ContextEntry{"s1": {Percent: 72.4, Source: "statusline"}, "zz": {Percent: 5, Source: "statusline"}})
	lines := strings.Split(strings.TrimSpace(h.must(t, "ls")), "\n")
	if !strings.Contains(lines[0], "CTX") || !strings.Contains(lines[1], " 72%! ") || !strings.Contains(lines[2], " - ") {
		t.Fatalf("ls:\n%s", strings.Join(lines, "\n"))
	}
}

func TestStopHookReadsContextFromTranscript(t *testing.T) {
	h := testApp(t, term.Exact)
	var notes []string
	h.app.Notify = func(_, body string, _ []string) { notes = append(notes, body) }
	p := filepath.Join(t.TempDir(), "s1.jsonl")
	os.WriteFile(p, []byte(`{"type":"assistant","message":{"usage":{"input_tokens":1000,"cache_read_input_tokens":149000}}}`+"\n"), 0o644)
	h.sessions = twoSessions()
	h.hook(t, "stop", stopInput("s1", p))
	c, _ := h.app.Store.Context()
	// The transcript doesn't say how large the window is, so there is no percentage.
	if c["s1"].Known() || c["s1"].Tokens != 150000 || len(notes) != 0 {
		t.Fatalf("context = %+v notes = %q", c["s1"], notes)
	}
	if out := h.must(t, "ls"); !strings.Contains(out, " 150k ") || !strings.Contains(out, "ccshift doctor") {
		t.Fatalf("ls should show tokens and say why:\n%s", out)
	}
	// A headless run (claude -p) is not a saved session and gets no entry.
	h.hook(t, "stop", stopInput("headless", p))
	if c, _ = h.app.Store.Context(); len(c) != 1 {
		t.Fatalf("context = %+v", c)
	}
	// A fresh statusline reading wins over the estimate.
	h.status(t, statusJSON("s1", "one", 20))
	h.hook(t, "stop", stopInput("s1", p))
	if c, _ = h.app.Store.Context(); c["s1"].Percent != 20 {
		t.Fatalf("estimate overwrote the statusline reading: %+v", c["s1"])
	}
}

// stopInput builds the hook's JSON with the path encoded, since Windows paths contain backslashes.
func stopInput(id, transcript string) string {
	b, _ := json.Marshal(map[string]string{"session_id": id, "transcript_path": transcript})
	return string(b)
}

func TestAutoHandoffAtTheLastThreshold(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Config.AutoHandoff = true
	h.app.Executable = "/bin/ccshift"
	var started [][]string
	h.app.Detach = func(argv []string) error { started = append(started, argv); return nil }
	var notes []string
	h.app.Notify = func(_, body string, _ []string) { notes = append(notes, body) }
	for _, pct := range []float64{50, 72, 86, 88, 90} {
		h.status(t, statusJSON("s1-abcdef", "api", pct))
	}
	if len(started) != 1 || strings.Join(started[0], " ") != "/bin/ccshift handoff s1-abcdef --auto" {
		t.Fatalf("started = %q", started)
	}
	if len(notes) != 2 || !strings.Contains(notes[1], "Handing api off") {
		t.Fatalf("notes = %q", notes)
	}
	// Off by default.
	h2 := testApp(t, term.Exact)
	h2.app.Detach = func(argv []string) error { t.Fatal("started without auto_handoff"); return nil }
	h2.status(t, statusJSON("s2", "web", 90))
}

func usageLine(tokens int) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"usage":{"input_tokens":%d}}}`+"\n", tokens)
}

// A session with a window of a million tokens and no statusline used to be measured against a
// guess of 200,000: 340,000 tokens read 170%, and the handoff started at 170,000.
func TestUnknownWindowIsNeverGuessed(t *testing.T) {
	h := testApp(t, term.Exact)
	h.sessions = twoSessions()
	h.app.Config.AutoHandoff = true
	h.app.Detach = func([]string) error { t.Error("handed off"); return nil }
	h.app.Notify = func(_, body string, _ []string) { t.Errorf("warned: %s", body) }
	p := filepath.Join(t.TempDir(), "s1.jsonl")
	for _, tokens := range []int{60000, 150000, 180000, 340000} {
		os.WriteFile(p, []byte(usageLine(tokens)), 0o644)
		h.hook(t, "stop", stopInput("s1", p))
	}
	if out := h.must(t, "ls"); !strings.Contains(out, " 340k ") {
		t.Errorf("ls:\n%s", out)
	}
	// What 0.7.1 saved is not taken for a real size either.
	h.app.Store.SetContext(map[string]store.ContextEntry{"s1": {Percent: 170, WindowSize: 200000, Source: "transcript"}})
	if out := h.must(t, "ls"); strings.Contains(out, "170%") {
		t.Errorf("ls shows an old guess:\n%s", out)
	}
	h.hook(t, "stop", stopInput("s1", p))
	if out := h.must(t, "ls"); !strings.Contains(out, " 340k ") {
		t.Errorf("ls after an old guess:\n%s", out)
	}
}

// Once the statusline has reported, a reading from the transcript has to agree with it.
func TestTranscriptReadingUsesTheReportedLimit(t *testing.T) {
	h := testApp(t, term.Exact)
	h.sessions = twoSessions()
	var notes []string
	h.app.Notify = func(_, body string, _ []string) { notes = append(notes, body) }
	// The session compacts at 800,000 of a million, and Claude Code counts towards that.
	h.status(t, `{"session_id":"s1","context_window":{"used_percentage":50,"total_input_tokens":400000,"context_window_size":1000000}}`)
	p := filepath.Join(t.TempDir(), "s1.jsonl")
	read := func(tokens int) store.ContextEntry {
		os.WriteFile(p, []byte(usageLine(tokens)), 0o644)
		h.hook(t, "stop", stopInput("s1", p))
		c, _ := h.app.Store.Context()
		return c["s1"]
	}
	h.at(contextFresh + time.Minute)
	if e := read(600000); e.Percent != 75 || len(notes) != 1 {
		t.Errorf("600,000 of 800,000: %+v, notes %q", e, notes)
	}
	// More than the window can hold: the session has moved to a model with a larger one.
	if e := read(1200000); e.Known() {
		t.Errorf("1,200,000 in a window of 1,000,000: %+v", e)
	}
}

func TestCompactionClearsTheReading(t *testing.T) {
	h := testApp(t, term.Exact)
	h.sessions = twoSessions()
	var notes int
	h.app.Notify = func(string, string, []string) { notes++ }
	h.status(t, statusJSON("s1", "one", 90))
	h.hook(t, "session-start", `{"session_id":"s1","source":"compact"}`)
	if out := h.must(t, "ls"); strings.Contains(out, "90%") {
		t.Errorf("ls:\n%s", out)
	}
	h.status(t, statusJSON("s1", "one", 90))
	if notes != 2 {
		t.Errorf("%d warnings; filling up again should warn again", notes)
	}
}

func TestDoctorFindsAProjectStatusline(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = t.TempDir()
	os.Mkdir(filepath.Join(h.app.Cwd, ".claude"), 0o755)
	os.WriteFile(filepath.Join(h.app.Cwd, ".claude", "settings.json"), []byte(`{"statusLine":{"type":"command","command":"node bar.js"}}`), 0o644)
	h.run("doctor")
	if !strings.Contains(h.out.String(), "sets another statusline") {
		t.Errorf("doctor:\n%s", h.out)
	}
}
