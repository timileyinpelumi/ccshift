package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/timileyinpelumi/ccshift/internal/names"
	"github.com/timileyinpelumi/ccshift/internal/term"
)

type mcpClient struct {
	t  *testing.T
	cs *mcp.ClientSession
}

// serve runs "ccshift mcp" and connects a client to its stdin and stdout.
func (h *harness) serve(t *testing.T, args ...string) mcpClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h.app.In, h.app.Out = inR, outW
	done := make(chan int)
	go func() { done <- h.app.Run(context.Background(), append([]string{"mcp"}, args...)) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatalf("connect: %v\nstderr: %s", err, h.err)
	}
	t.Cleanup(func() {
		cs.Close()
		if code := <-done; code != 0 {
			t.Errorf("the server exited %d after the client left: %s", code, h.err)
		}
	})
	return mcpClient{t, cs}
}

func (c mcpClient) call(tool string, args map[string]any) (text string, failed bool) {
	c.t.Helper()
	res, err := c.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", tool, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

// startedBy makes the server a child of these processes, nearest first.
func (h *harness) startedBy(pids map[int]string, order ...int) {
	h.app.AncestorPIDs = func(int) []int { return order }
	h.app.Comms = func(ps []int) []string {
		var names []string
		for _, p := range ps {
			names = append(names, pids[p])
		}
		return names
	}
}

func said(cwd, who, text string) string {
	b, _ := json.Marshal(map[string]any{"type": who, "cwd": cwd, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
	return string(b)
}

// jsonText is s as it reads inside a JSON string, where a Windows path has its separators doubled.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}

func TestMCPOnlyShowsSessionsInItsRoots(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = "/w/api"
	h.sessions = []liveSession{
		{id: "mine", cwd: "/w/api/worker", name: "mine", pid: 7},
		{id: "client", cwd: "/w/api-client", name: "client work", pid: 8},
	}
	h.transcript(t, "old-mine", "/w/api", said("/w/api", "user", "refund webhook here"))
	h.transcript(t, "old-client", "/w/api-client", said("/w/api-client", "user", "refund webhook there"))
	c := h.serve(t)

	if out, _ := c.call("list_sessions", nil); !strings.Contains(out, `"mine"`) || strings.Contains(out, "client") {
		t.Errorf("list = %s", out)
	}
	if out, _ := c.call("search_sessions", map[string]any{"words": "refund webhook"}); !strings.Contains(out, "old-mine") || !strings.Contains(out, `"total":1`) {
		t.Errorf("search = %s", out)
	}
	if out, failed := c.call("read_session", map[string]any{"session_id": "old-mine"}); failed || !strings.Contains(out, "refund webhook here") {
		t.Errorf("read = %s", out)
	}
	if out, _ := c.call("read_session", map[string]any{"session_id": "mine"}); !strings.Contains(out, "has no transcript") {
		t.Errorf("a running session with no messages: %s", out)
	}
	if out, _ := c.call("search_sessions", map[string]any{"words": "zebra"}); !strings.Contains(out, "Searched 1 sessions started in "+jsonText(filepath.Clean(h.app.Cwd))+".") {
		t.Errorf("an empty search should say what was searched: %s", out)
	}
	// A session outside the roots, running or not, one that does not exist, and ids that try to be a pattern or a path.
	for _, id := range []string{"old-client", "client", "nope", "old-*", "../-w-api-client/old-client"} {
		out, failed := c.call("read_session", map[string]any{"session_id": id})
		if want := fmt.Sprintf("no session %q in the directories this server can read", id); !failed || out != want {
			t.Errorf("read %q = %q", id, out)
		}
	}
}

func TestMCPNeverReturnsCredentials(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = "/w/api"
	key := "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("MIIEsecret\n", 80) + "-----END PRIVATE KEY-----"
	h.sessions = []liveSession{{id: "live", cwd: "/w/api", name: "token=supersecret", pid: 7}}
	h.gits = map[string]names.Git{"/w/api": {Repo: "api", Branch: "password=supersecret", Default: "main"}}
	lines := []string{
		// Long enough to be shortened, once it is no longer among the latest turns: the key's end marker is lost.
		said("/w/api", "user", "deploy with this\n"+key),
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"API_TOKEN=supersecret ./deploy"}},{"type":"tool_use","name":"Read","input":{"file_path":"/w/api/.env"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"STRIPE=supersecret"}]}}`,
		said("/w/api", "assistant", "I deployed with token=supersecret."),
		said("/w/api", "user", "<bash-input>cat customers.csv</bash-input>"),
		said("/w/api", "user", "<bash-stdout>deploy supersecret row</bash-stdout><bash-stderr></bash-stderr>"),
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Grep","input":{"pattern":"secret=supersecret"}},{"type":"tool_use","name":"Edit","input":{"file_path":"/w/api/token=supersecret"}},{"type":"tool_use","name":"Agent","input":{"description":"use password: supersecret"}},{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"rotate api_key=supersecret","status":"pending"}]}}]}}`,
		`{"type":"custom-title","customTitle":"deploy password=supersecret"}`,
	}
	for range 12 {
		lines = append(lines, said("/w/api", "user", "next step"))
	}
	h.transcript(t, "old", "/w/api", lines...)
	c := h.serve(t)

	read, _ := c.call("read_session", map[string]any{"session_id": "old"})
	if !strings.Contains(read, "./deploy") || !strings.Contains(read, "!cat customers.csv") || !strings.Contains(read, "read /w/api/.env") {
		t.Errorf("read lost the work around the secrets:\n%s", read)
	}
	search, _ := c.call("search_sessions", map[string]any{"words": "deploy"})
	if !strings.Contains(search, `"total":1`) {
		t.Errorf("search = %s", search)
	}
	// Searching for a secret must not confirm that it is there.
	guess, _ := c.call("search_sessions", map[string]any{"words": "MIIEsecret"})
	if !strings.Contains(guess, `"total":0`) {
		t.Errorf("guess = %s", guess)
	}
	list, _ := c.call("list_sessions", nil)
	if !strings.Contains(list, `"live"`) {
		t.Errorf("list = %s", list)
	}
	for _, out := range []string{read, search, guess, list} {
		if strings.Contains(out, "supersecret") || strings.Contains(out, "MIIEsecret") {
			t.Errorf("leaked:\n%s", out)
		}
	}
}

func TestMCPReadStaysWithinItsLimit(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = "/w/api"
	h.transcript(t, "big", "/w/api", said("/w/api", "user", strings.Repeat("old ", 50000)), said("/w/api", "user", "the latest question"))
	out, _ := h.serve(t).call("read_session", map[string]any{"session_id": "big"})
	if len(out) > mcpReadLimit+100 || !strings.Contains(out, "the latest question") {
		t.Fatalf("%d bytes, ending %q", len(out), out[max(0, len(out)-100):])
	}
}

func TestMCPHandOffIsOffByDefault(t *testing.T) {
	h, _ := handoffApp(t)
	h.app.Cwd = "/w/api"
	tools, err := h.serve(t).cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s can write", tool.Name)
		}
	}
}

func TestMCPHandOff(t *testing.T) {
	h, prompts := handoffApp(t)
	h.app.Cwd = "/w/web"
	h.startedBy(map[int]string{50: "sh", 2: "claude"}, 50, 2) // session s2
	c := h.serve(t, "--allow-handoff")

	if out, failed := c.call("hand_off", map[string]any{"brief": "## Goal\nStyle the header."}); failed || !strings.Contains(out, "web (2)") {
		t.Fatalf("out = %s", out)
	}
	briefPath := filepath.Join(h.app.Store.Dir, "handoffs", "s2.md")
	if b, _ := os.ReadFile(briefPath); string(b) != "## Goal\nStyle the header.\n" {
		t.Errorf("brief = %q", b)
	}
	if l := h.term.opened[0][0]; l.CWD != "/w/web" || !slices.Contains(l.Argv, "Read "+briefPath+" and continue from it.") {
		t.Errorf("launch = %+v", l)
	}
	if got := latestIDs(t, h, "default"); !slices.Equal(got, []string{"s1", "new-id"}) {
		t.Errorf("save = %v", got)
	}
	if len(*prompts) != 0 {
		t.Error("a second model was asked to write the brief")
	}
	// A client that timed out calls again.
	if out, failed := c.call("hand_off", map[string]any{"brief": "again"}); !failed || !strings.Contains(out, "already handed off") || len(h.term.opened) != 1 {
		t.Errorf("second call: %s, %d opened", out, len(h.term.opened))
	}
}

func TestMCPHandOffWithoutATabGivesTheCommand(t *testing.T) {
	h, _ := handoffApp(t)
	h.app.Cwd = "/w/web"
	h.startedBy(map[int]string{2: "claude"}, 2)
	// This adapter prints when it can't open a window. On stdout that would end the connection.
	h.app.Terms = []term.Adapter{printingTerm{h.term, appOut{h.app}}}
	out, failed := h.serve(t, "--allow-handoff").call("hand_off", map[string]any{"brief": "carry on"})
	if !failed || !strings.Contains(out, "cd /w/web && /bin/claude --session-id new-id") {
		t.Fatalf("out = %s", out)
	}
	if !strings.Contains(h.err.String(), "Can't open a terminal window") {
		t.Errorf("the adapter's own message was lost: %q", h.err)
	}
	if got := latestIDs(t, h, "default"); !slices.Equal(got, []string{"s1", "s2"}) {
		t.Errorf("the save changed though nothing started: %v", got)
	}
}

// printingTerm can't open a window, and says so itself.
type printingTerm struct {
	*fakeTerm
	out io.Writer
}

func (p printingTerm) OpenWindow(context.Context, string, []term.Launch) error {
	fmt.Fprintln(p.out, "Can't open a terminal window")
	return term.ErrPrinted
}

// slowTerm takes a while to open a window, and fails if the caller gives up meanwhile.
type slowTerm struct{ *fakeTerm }

func (s slowTerm) OpenWindow(ctx context.Context, title string, ls []term.Launch) error {
	s.fakeTerm.OpenWindow(ctx, title, ls)
	time.Sleep(100 * time.Millisecond)
	return ctx.Err()
}

func TestMCPHandOffIsRememberedWhenItCannotBeSaved(t *testing.T) {
	h, _ := handoffApp(t)
	h.app.Cwd = "/w/web"
	h.startedBy(map[int]string{2: "claude"}, 2)
	os.MkdirAll(filepath.Join(h.app.Store.Dir, lineageFile, "in the way"), 0o755)
	c := h.serve(t, "--allow-handoff")
	if out, failed := c.call("hand_off", map[string]any{"brief": "carry on"}); !failed || !strings.Contains(out, "has started, but") {
		t.Errorf("first call = %s", out)
	}
	if out, _ := c.call("hand_off", map[string]any{"brief": "carry on"}); !strings.Contains(out, "already handed off") || len(h.term.opened) != 1 {
		t.Errorf("second call = %s, %d sessions opened", out, len(h.term.opened))
	}
}

func TestMCPHandOffSurvivesAnImpatientClient(t *testing.T) {
	h, _ := handoffApp(t)
	h.app.Cwd = "/w/web"
	h.startedBy(map[int]string{2: "claude"}, 2)
	h.app.Terms = []term.Adapter{slowTerm{h.term}}
	c := h.serve(t, "--allow-handoff")
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, err := c.cs.CallTool(ctx, &mcp.CallToolParams{Name: "hand_off", Arguments: map[string]any{"brief": "carry on"}}); err == nil {
		t.Fatal("the first call should have timed out")
	}
	if out, failed := c.call("hand_off", map[string]any{"brief": "carry on"}); !failed || !strings.Contains(out, "already handed off") {
		t.Errorf("second call = %s", out)
	}
	if len(h.term.opened) != 1 {
		t.Errorf("%d sessions opened", len(h.term.opened))
	}
}

func TestMCPKnowsWhichSessionIsCalling(t *testing.T) {
	setup := func() *harness {
		h, _ := handoffApp(t)
		h.app.Cwd = "/w"
		h.transcript(t, "s2", "/w/web", said("/w/web", "user", "find the limiter"))
		h.transcript(t, "old", "/w/web", said("/w/web", "user", "wrote the limiter"))
		return h
	}
	// s1 runs a shell that runs s2: the nearest one is calling.
	h := setup()
	h.startedBy(map[int]string{2: "claude", 60: "bash", 1: "claude"}, 2, 60, 1)
	c := h.serve(t)
	out, _ := c.call("list_sessions", nil)
	var list mcpSessions
	json.Unmarshal([]byte(out), &list)
	if len(list.Sessions) != 2 {
		t.Fatalf("list = %s", out)
	}
	for _, s := range list.Sessions {
		if s.This != (s.ID == "s2") {
			t.Errorf("%s: this_session = %v", s.ID, s.This)
		}
	}
	if out, _ := c.call("search_sessions", map[string]any{"words": "limiter"}); !strings.Contains(out, `"old"`) || strings.Contains(out, `"s2"`) {
		t.Errorf("search should leave the caller out: %s", out)
	}
	// A headless run inside s2 is in no list, and must not pass for s2.
	h = setup()
	h.startedBy(map[int]string{77: "claude", 60: "bash", 2: "claude"}, 77, 60, 2)
	c = h.serve(t, "--allow-handoff")
	if out, _ := c.call("list_sessions", nil); strings.Contains(out, "this_session") {
		t.Errorf("list = %s", out)
	}
	if out, failed := c.call("hand_off", map[string]any{"brief": "x"}); !failed || len(h.term.opened) != 0 {
		t.Errorf("handed off someone else's session: %s", out)
	}
}

func TestMCPGoesByWhereASessionStarted(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = "/w/api"
	h.sessions = []liveSession{{id: "visitor", cwd: "/w/api", name: "visitor", pid: 7}}
	h.transcript(t, "visitor", "/w/client", said("/w/client", "user", "hello"))
	if out, _ := h.serve(t).call("list_sessions", nil); strings.Contains(out, "visitor") {
		t.Errorf("list = %s", out)
	}
}

func TestMCPSearchReturnsTheNewestTen(t *testing.T) {
	h := testApp(t, term.Exact)
	h.app.Cwd = "/w/api"
	for i := range 12 {
		h.transcript(t, fmt.Sprintf("s%02d", i), "/w/api", said("/w/api", "user", "limiter"))
	}
	if out, _ := h.serve(t).call("search_sessions", map[string]any{"words": "limiter"}); !strings.Contains(out, `"total":12`) || strings.Count(out, "session_id") != 10 {
		t.Errorf("search = %s", out)
	}
}

func TestMCPRoots(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := func(name string) string {
		p := filepath.Join(base, name)
		os.MkdirAll(p, 0o755)
		return p
	}
	home, project, other := dir("home"), dir("home/project"), dir("other")
	link := filepath.Join(base, "link")
	if err := os.Symlink(home, link); err != nil {
		t.Skip("no symlinks here")
	}
	for _, c := range []struct {
		name, home, cwd, env string
		args, want           []string
	}{
		{name: "the working directory", home: home, cwd: project, want: []string{project}},
		{name: "the client's project comes first", home: home, cwd: other, env: project, want: []string{project}},
		{name: "a named directory", home: home, cwd: project, args: []string{other}, want: []string{other}},
		{name: "a relative one", home: home, cwd: home, args: []string{"project"}, want: []string{project}},
		{name: "a link and what it points to", home: home, cwd: project, args: []string{link}, want: []string{link, home}},
		{name: "home", home: home, cwd: home},
		{name: "above home", home: home, cwd: base},
		{name: "home is a link", home: link, cwd: home},
		{name: "home is unknown", home: "", cwd: other},
		{name: "an unset variable", home: home, cwd: project, args: []string{""}},
		{name: "a missing directory", home: home, cwd: project, args: []string{filepath.Join(base, "none")}},
	} {
		t.Setenv("HOME", c.home)
		t.Setenv("USERPROFILE", c.home)
		h := testApp(t, term.Exact)
		h.app.DirExists = dirExists
		h.app.Cwd = c.cwd
		h.app.Env = map[string]string{"CLAUDE_PROJECT_DIR": c.env}
		got, err := h.app.mcpRoots(c.args)
		if !slices.Equal(got, c.want) || (err == nil) != (c.want != nil) {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
}
