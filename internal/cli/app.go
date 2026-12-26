package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/timileyinpelumi/ccshift/internal/claude"
	"github.com/timileyinpelumi/ccshift/internal/config"
	"github.com/timileyinpelumi/ccshift/internal/names"
	"github.com/timileyinpelumi/ccshift/internal/proc"
	"github.com/timileyinpelumi/ccshift/internal/store"
	"github.com/timileyinpelumi/ccshift/internal/telemetry"
	"github.com/timileyinpelumi/ccshift/internal/term"
	"github.com/timileyinpelumi/ccshift/internal/ui"
	"github.com/timileyinpelumi/ccshift/internal/update"
)

// version is set at release time with -ldflags.
var version = "dev"

type App struct {
	Out io.Writer
	Err io.Writer
	In  io.Reader

	Claude       *claude.Reader
	Store        *store.Store
	Config       config.Config
	Terms        []term.Adapter
	Env          map[string]string
	SelfPID      int
	EnvOf        func(pid int) (map[string]string, error)
	TTYOf        func(pid int) string
	hookSession  string // the session a running hook belongs to
	AncestorPIDs func(pid int) []int
	Comms        func(pids []int) []string
	Git          func(ctx context.Context, cwd string) (names.Git, error)
	AITitle      func(sessionID string) string
	Exec         func(argv []string) error
	RunClaude    func(ctx context.Context, cwd string, args []string, stdin string) (string, error)
	GitSummary   func(ctx context.Context, cwd string) string
	NewID        func() string
	Cwd          string
	DirExists    func(path string) bool
	ClaudeBin    string
	Now          func() time.Time
	Editor       func(path string) error
	ClaudeDir    string
	ConfigPath   string
	AgentHomes   map[string]string
	Releases     releases
	Interactive  func() bool
	Chdir        func(dir string) error
	Detach       func(argv []string) error
	Executable   string
	Telemetry    *telemetry.Client // nil when usage data is off
	tally        int               // a count the running command reports, such as sessions restored
	HasCommand   func(name string) bool
	NotifySend   func(args []string) (string, error)
	OpenURL      func(string) error
	Notify       func(title, body string, onClick []string) // onClick runs when the notification is clicked, where the desktop allows it
	Shell        func(ctx context.Context, command string, stdin []byte) ([]byte, error)
}

// appOut lets terminal adapters print wherever the app does. A command that moves its output,
// because stdout belongs to a protocol or there is no one to read it, moves theirs with it.
type appOut struct{ app *App }

func (o appOut) Write(p []byte) (int, error) { return o.app.Out.Write(p) }

type storeContext = store.ContextEntry

func NewApp() (*App, error) {
	scrubSessionEnv()
	cfg, err := config.Load(config.DefaultPath())
	if err != nil {
		return nil, err
	}
	st, err := store.Open(store.DefaultDir())
	if err != nil {
		return nil, err
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		bin = "claude"
	}
	app := &App{}
	x := term.SystemExec()
	x.Out = appOut{app}
	cwd, _ := os.Getwd()
	exe, err := os.Executable()
	if err != nil {
		exe = "ccshift"
	}
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		home, _ := os.UserHomeDir()
		claudeDir = filepath.Join(home, ".claude")
	}
	*app = App{
		Out: os.Stdout, Err: os.Stderr, In: os.Stdin,
		Claude: claude.NewReader(), Store: st, Config: cfg, Terms: term.All(x), Env: x.Env,
		SelfPID: os.Getpid(), EnvOf: proc.Environ, TTYOf: proc.TTY, AncestorPIDs: proc.Ancestors, Comms: comms,
		Git: gitInfo, Exec: execReplace, GitSummary: gitSummary, NewID: newSessionID, Cwd: cwd, DirExists: dirExists, ClaudeBin: bin, Now: time.Now, Editor: runEditor,
		NotifySend: notifySend, OpenURL: openURL, Notify: func(title, body string, onClick []string) { notify(exe, title, body, onClick) }, Shell: runShell, ClaudeDir: claudeDir, ConfigPath: config.DefaultPath(), AgentHomes: defaultAgentHomes(), Interactive: stdoutIsTerminal, Chdir: os.Chdir, Detach: term.Start,
		Releases: update.Releases{Base: update.DefaultBase, OS: runtime.GOOS, Arch: runtime.GOARCH}, Executable: exe,
		HasCommand: func(name string) bool { _, err := exec.LookPath(name); return err == nil },
	}
	app.Telemetry = newTelemetry(cfg.Telemetry, os.Getenv, st.Dir)
	app.RunClaude = func(ctx context.Context, cwd string, args []string, stdin string) (string, error) {
		cmd := exec.CommandContext(ctx, app.ClaudeBin, args...)
		cmd.Dir = cwd
		cmd.Stdin = strings.NewReader(stdin)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return string(out), nil
	}
	app.AITitle = func(id string) string {
		if p, ok := app.Claude.TranscriptPath(id); ok {
			return claude.LastAITitle(p)
		}
		return ""
	}
	return app, nil
}

func (a *App) commands() []command {
	return []command{
		{"new", "start a named Claude session in this tab", (*App).cmdNew},
		{"ls", "list running Claude sessions in tab order", (*App).cmdLs},
		{"rename", "give a session a name", (*App).cmdRename},
		{"find", "search past sessions and resume one", (*App).cmdFind},
		{"pick", "choose a session from a list (also plain ccshift)", (*App).cmdPick},
		{"handoff", "continue a session in a fresh one, from a written brief", (*App).cmdHandoff},
		{"save", "save the open sessions of each workspace", (*App).cmdSave},
		{"restore", "reopen saved sessions in the current terminal", (*App).cmdRestore},
		{"focus", "switch to a session's tab", (*App).cmdFocus},
		{"forget", "remove a session from the latest save", (*App).cmdForget},
		{"ws", "list workspaces", (*App).cmdWs},
		{"mcp", "serve past and running sessions to a coding agent over MCP", (*App).cmdMCP},
		{"init", "add autosave hooks and the statusline to Claude Code", (*App).cmdInit},
		{"doctor", "check the setup", (*App).cmdDoctor},
		{"update", "install the latest version", (*App).cmdUpdate},
		{"uninstall", "remove ccshift, its hooks and its saved data", (*App).cmdUninstall},
		{"exec", "run a command outside any Claude session (used by restore on Windows)", (*App).cmdExec},
		{"hook", "called by Claude Code hooks", (*App).cmdHook},
		{"statusline", "called by Claude Code as the status line command", (*App).cmdStatusline},
		{"notify", "shows a notification and runs a command when it is clicked", (*App).cmdNotify},
		{"telemetry", "sends queued usage data", (*App).cmdTelemetry},
		{"feedback", "tell us what works and what doesn't", (*App).cmdFeedback},
		{"version", "print the version", func(a *App, _ context.Context, _ []string) error {
			fmt.Fprintln(a.Out, version)
			return nil
		}},
	}
}

// quiet commands never trigger an automatic update: they are run by Claude Code, change the
// binary themselves, or print output meant for another program.
var quiet = map[string]bool{"hook": true, "statusline": true, "notify": true, "telemetry": true, "exec": true, "mcp": true, "update": true, "uninstall": true, "version": true}

type command struct {
	name    string
	summary string
	run     func(a *App, ctx context.Context, args []string) error
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func (a *App) Run(ctx context.Context, args []string) int {
	// Plain "ccshift" in a terminal opens the picker.
	if len(args) == 0 && a.Interactive != nil && a.Interactive() && a.In == os.Stdin {
		args = []string{"pick"}
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		a.usage(a.Out)
		return 0
	}
	for _, c := range a.commands() {
		if c.name != args[0] {
			continue
		}
		start := time.Now()
		err := c.run(a, ctx, args[1:])
		if !quiet[c.name] && c.name != "telemetry" {
			a.track(c.name, err, start)
		}
		if err == nil {
			if !quiet[c.name] && !slices.Contains(args, "--json") {
				a.autoUpdate(ctx)
			}
			return 0
		}
		a.errorf("%v", err)
		var ue usageError
		if errors.As(err, &ue) {
			return 2
		}
		return 1
	}
	fmt.Fprintf(a.Err, "ccshift: unknown command %q\n\n", args[0])
	a.usage(a.Err)
	return 2
}

func (a *App) usage(w io.Writer) {
	u := ui.For(w, func(k string) string { return a.Env[k] })
	u.Banner()
	fmt.Fprintln(w, u.Paint(ui.Bold, "usage:")+" ccshift <command> [args]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, u.Paint(ui.Bold, "commands:"))
	for _, c := range a.commands() {
		if c.name == "notify" || c.name == "telemetry" {
			continue
		}
		fmt.Fprintf(w, "  %s %s\n", u.Paint(ui.Cyan, fmt.Sprintf("%-11s", c.name)), c.summary)
	}
	fmt.Fprintf(w, "\n%s\n", u.Paint(ui.Dim, "Run ccshift on its own to pick a session. Docs: https://www.timileyin.dev/ccshift"))
}
