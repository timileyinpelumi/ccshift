package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/timileyinpelumi/ccshift/internal/claude"
	"github.com/timileyinpelumi/ccshift/internal/layout"
	"github.com/timileyinpelumi/ccshift/internal/target"
	"github.com/timileyinpelumi/ccshift/internal/telemetry"
)

const (
	statuslineBudget = 3 * time.Second
	// A statusline reading newer than this wins over an estimate from the transcript.
	contextFresh = 10 * time.Minute
	contextKeep  = 30 * 24 * time.Hour
	// A threshold counts as crossed again only after usage has dropped this far below it.
	warnHysteresis = 10
	// Set for the previous statusline command, so ccshift does not run itself in a loop.
	statuslineGuard = "CCSHIFT_STATUSLINE"
)

// cmdStatusline records context usage, then shows whatever the user's own statusline command prints.
// Like hooks, it never fails.
func (a *App) cmdStatusline(ctx context.Context, _ []string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			a.Store.Log("statusline: panic: %v", r)
		}
		if err != nil {
			a.Store.Log("statusline: %v", err)
		}
		err = nil
	}()
	ctx, cancel := context.WithTimeout(ctx, statuslineBudget)
	defer cancel()
	b := readInput(a.In)
	in := claude.ParseStatusInput(b)
	if in.SessionID != "" && in.ContextWindow.UsedPercentage != nil {
		if err := a.recordContext(in.SessionID, in.SessionName, statuslineReading(in)); err != nil {
			a.Store.Log("statusline: %v", err)
		}
	}
	out := ""
	if a.Env[statuslineGuard] == "" {
		out = a.previousStatusline(ctx, b)
	}
	if strings.TrimSpace(out) == "" {
		out = defaultLine(in)
	}
	fmt.Fprint(a.Out, out)
	return nil
}

func statuslineReading(in claude.StatusInput) storeContext {
	w := in.ContextWindow
	r := storeContext{Percent: *w.UsedPercentage, Tokens: w.InputTokens, WindowSize: w.Size, Limit: w.Size, Source: "statusline"}
	// Since 2.1.336 the percentage is of the point where the session compacts itself, which is not
	// reported. It follows from the other two, closely enough once rounding matters less.
	if r.Percent >= 10 && r.Tokens > 0 {
		r.Limit = min(w.Size, int(float64(r.Tokens)*100/r.Percent))
	}
	return r
}

func defaultLine(in claude.StatusInput) string {
	var parts []string
	if in.SessionName != "" {
		parts = append(parts, in.SessionName)
	}
	if in.ContextWindow.UsedPercentage != nil {
		parts = append(parts, fmt.Sprintf("%d%%", int(*in.ContextWindow.UsedPercentage)))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " · ") + "\n"
}

func (a *App) previousStatusline(ctx context.Context, stdin []byte) string {
	st, err := a.Store.InitState()
	if err != nil || st.PreviousStatusLine == nil {
		return ""
	}
	command := statusLineCommand(st.PreviousStatusLine)
	if command == "" || a.ours(command) {
		return ""
	}
	// Whatever it printed is shown, even when it exits non-zero.
	out, _ := a.Shell(ctx, command, stdin)
	return string(out)
}

func (a *App) recordContext(id, name string, r storeContext) error {
	unlock, err := a.Store.TryLock(200 * time.Millisecond)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := a.Store.Context()
	if err != nil || all == nil {
		all = map[string]storeContext{}
	}
	now := a.Now()
	e := all[id]
	age := now.Sub(time.Unix(e.UpdatedAt, 0))
	if r.Source == "transcript" {
		if e.Source == "statusline" && age < contextFresh {
			return nil
		}
		r.WindowSize, r.Limit = e.WindowSize, e.Limit
		// More tokens than the window holds means it is not the window any more: the model changed.
		if r.Tokens > r.WindowSize {
			r.WindowSize, r.Limit = 0, 0
		}
		if r.Limit > 0 {
			r.Percent = min(100, float64(r.Tokens)*100/float64(r.Limit))
		}
	}
	pct := r.Percent
	if name == "" {
		name = e.Name
	}

	var warned, fresh []int
	for _, th := range a.Config.WarnThresholds {
		already := slices.Contains(e.Warned, th)
		switch {
		case pct >= float64(th):
			warned = append(warned, th)
			if !already {
				fresh = append(fresh, th)
			}
		case already && pct >= float64(th-warnHysteresis):
			warned = append(warned, th)
		}
	}
	unchanged := int(e.Percent) == int(pct) && (r.Known() || e.Tokens == r.Tokens) && e.Name == name && e.Source == r.Source && slices.Equal(e.Warned, warned)
	if unchanged && age < time.Minute {
		return nil
	}
	r.Name, r.UpdatedAt, r.Warned = name, now.Unix(), warned
	all[id] = r
	for k, v := range all {
		if now.Sub(time.Unix(v.UpdatedAt, 0)) > contextKeep {
			delete(all, k)
		}
	}
	if err := a.Store.SetContext(all); err != nil {
		return err
	}
	if len(fresh) > 0 {
		a.record(telemetry.Event{Command: "warn", N: fresh[len(fresh)-1]})
		label := name
		if label == "" {
			label, _ = a.savedName(id)
		}
		last := a.Config.WarnThresholds[len(a.Config.WarnThresholds)-1]
		if a.Config.AutoHandoff && slices.Contains(fresh, last) {
			a.autoHandoff(id, label)
		} else {
			body := fmt.Sprintf("%s is at %d%% of its context window. Hand it off with: ccshift handoff %s", label, int(pct), target.Code(id))
			a.Notify("ccshift", body, []string{a.Executable, "handoff", id, "--auto"})
		}
	}
	return nil
}

// savedName looks a session up in the saved layouts. Headless runs (claude -p) are never saved.
func (a *App) savedName(id string) (string, bool) {
	wss, _ := a.Store.Workspaces()
	for _, ws := range wss {
		if snap, ok, err := a.Store.Latest(ws); err == nil && ok {
			for _, e := range snap.Sessions {
				if e.SessionID == id {
					return layout.Title(e), true
				}
			}
		}
	}
	if len(id) > 8 {
		return id[:8], false
	}
	return id, false
}

// contextFromTranscript covers sessions whose statusline is not wired through ccshift. The
// transcript says how many tokens are in use and not how many fit, and nothing here guesses: a
// guess of 200,000 for a session with a window of a million reads 170% and warns at 14%.
func (a *App) contextFromTranscript(in claude.HookInput) {
	if in.SessionID == "" || in.TranscriptPath == "" {
		return
	}
	if _, saved := a.savedName(in.SessionID); !saved {
		return
	}
	tokens, ok := claude.LastUsage(in.TranscriptPath)
	if !ok {
		return
	}
	if err := a.recordContext(in.SessionID, "", storeContext{Tokens: tokens, Source: "transcript"}); err != nil {
		a.Store.Log("context from transcript: %v", err)
	}
}

// contextCompacted forgets a session's reading after a compaction, which made it untrue.
func (a *App) contextCompacted(id string) error {
	unlock, err := a.Store.TryLock(hookBudget / 4)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := a.Store.Context()
	if err != nil {
		return err
	}
	e, ok := all[id]
	if !ok {
		return nil
	}
	e.Percent, e.Tokens, e.Warned = 0, 0, nil
	all[id] = e
	return a.Store.SetContext(all)
}

func contextCell(e storeContext, known bool, thresholds []int) string {
	switch {
	case !known, e.Tokens == 0 && (e.Percent == 0 || !e.Known()):
		return "-"
	case !e.Known():
		return fmt.Sprintf("%dk", (e.Tokens+500)/1000)
	}
	s := fmt.Sprintf("%d%%", int(e.Percent))
	if e.Source == "transcript" {
		s = "~" + s
	}
	if len(thresholds) > 0 && e.Percent >= float64(thresholds[0]) {
		s += "!"
	}
	return s
}

// autoHandoff starts "ccshift handoff" in the background when a session crosses the last warning
// threshold. It runs detached because writing the brief takes a minute and the statusline must not wait.
func (a *App) autoHandoff(id, label string) {
	if _, done := a.superseded()[id]; done {
		return
	}
	if err := a.Detach([]string{a.Executable, "handoff", id, "--auto"}); err != nil {
		a.Store.Log("auto handoff of %s: %v", label, err)
		return
	}
	a.Notify("ccshift", fmt.Sprintf("Handing %s off to a fresh session. The new tab opens when the brief is written.", label), nil)
}
