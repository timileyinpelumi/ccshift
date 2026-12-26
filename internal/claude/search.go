package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Match is a past session whose conversation contains every search word in one message.
type Match struct {
	SessionID string
	CWD       string
	Title     string // the session's custom name, or Claude's own title for it
	Modified  time.Time
	Snippet   string // the matching message around the first word, on one line
}

// Query says what Search looks for.
type Query struct {
	Words  []string              // matched without regard to case; all must be in the same message
	Limit  int                   // 0 for no limit
	Filter Filter                // messages are matched and quoted as they read after it
	In     func(cwd string) bool // which directories' sessions to look at; nil for all
}

// Search looks through every transcript under projectsDir, newest first.
func Search(ctx context.Context, projectsDir string, q Query) ([]Match, error) {
	files, err := filepath.Glob(filepath.Join(projectsDir, "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	words := make([][]byte, len(q.Words))
	for i, w := range q.Words {
		words[i] = bytes.ToLower([]byte(w))
	}
	var (
		mu  sync.Mutex
		out []Match
		wg  sync.WaitGroup
	)
	jobs := make(chan string)
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if m, ok := searchFile(ctx, f, words, q); ok {
					mu.Lock()
					out = append(out, m)
					mu.Unlock()
				}
			}
		}()
	}
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func containsAll(s []byte, words [][]byte) bool {
	for _, w := range words {
		if !bytes.Contains(s, w) {
			return false
		}
	}
	return true
}

func searchFile(ctx context.Context, path string, words [][]byte, q Query) (Match, bool) {
	if ctx.Err() != nil {
		return Match{}, false
	}
	m := Match{SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
	if q.In != nil {
		if m.CWD = TranscriptCWD(path); !q.In(m.CWD) {
			return Match{}, false
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return Match{}, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil {
		m.Modified = fi.ModTime()
	}
	var custom, ai string
	// The latest match is quoted. Filtering is slow, so the matches are only located here and
	// filtered afterwards, latest first, until one still matches.
	type span struct {
		at  int64
		len int
	}
	var hits []span
	var at int64
	r := bufio.NewReaderSize(f, 1<<20)
	for ctx.Err() == nil {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			switch {
			case bytes.Contains(line, []byte(`"custom-title"`)):
				var rec struct {
					CustomTitle string `json:"customTitle"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.CustomTitle != "" {
					custom = rec.CustomTitle
				}
			case bytes.Contains(line, []byte(`"ai-title"`)):
				var rec struct {
					AITitle string `json:"aiTitle"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.AITitle != "" {
					ai = rec.AITitle
				}
			}
			if m.CWD == "" && bytes.Contains(line, []byte(`"cwd"`)) {
				var rec struct {
					CWD string `json:"cwd"`
				}
				if json.Unmarshal(line, &rec) == nil {
					m.CWD = rec.CWD
				}
			}
			// A cheap test on the raw line first; most lines never need decoding.
			if containsAll(bytes.ToLower(line), words) && containsAll([]byte(strings.ToLower(messageText(line))), words) {
				hits = append(hits, span{at, len(line)})
			}
			at += int64(len(line))
		}
		if err != nil {
			break
		}
	}
	m.Title = custom
	if m.Title == "" {
		m.Title = ai
	}
	for i := len(hits) - 1; i >= 0 && ctx.Err() == nil; i-- {
		line := make([]byte, hits[i].len)
		if _, err := f.ReadAt(line, hits[i].at); err != nil {
			break
		}
		if text := q.Filter.apply(messageText(line)); containsAll([]byte(strings.ToLower(text)), words) {
			m.Snippet = snippet(text, q.Words[0])
			return m, true
		}
	}
	return Match{}, false
}

// messageText is the text of a user or main-thread assistant message, or "".
func messageText(line []byte) string {
	var rec record
	if json.Unmarshal(line, &rec) != nil || rec.IsSidechain || rec.IsMeta || (rec.Type != "user" && rec.Type != "assistant") {
		return ""
	}
	var plain string
	if json.Unmarshal(rec.Message.Content, &plain) == nil {
		return cleanText(plain)
	}
	var blocks []block
	if json.Unmarshal(rec.Message.Content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return cleanText(strings.Join(parts, " "))
}

const snippetMax = 300 // bytes; text without spaces has no other end

func snippet(text, word string) string {
	flat := strings.Join(strings.Fields(text), " ")
	i := 0
	// Not an index into the lowercased text: some letters change length with their case.
	if at := regexp.MustCompile("(?i)" + regexp.QuoteMeta(word)).FindStringIndex(flat); at != nil {
		i = at[0]
	}
	start, end := max(0, i-50), min(len(flat), i+90)
	for start > 0 && i-start < snippetMax/2 && !isBoundary(flat, start) {
		start--
	}
	for end < len(flat) && end-i < snippetMax/2 && !isBoundary(flat, end) {
		end++
	}
	for start < i && !utf8.RuneStart(flat[start]) {
		start++
	}
	for end > i && end < len(flat) && !utf8.RuneStart(flat[end]) {
		end--
	}
	s := flat[start:end]
	if start > 0 {
		s = "…" + s
	}
	if end < len(flat) {
		s += "…"
	}
	return s
}

func isBoundary(s string, i int) bool { return i >= len(s) || s[i] == ' ' }
