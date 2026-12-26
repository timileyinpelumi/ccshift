// Package redact removes credentials from text before it is given to another program.
//
// It works by pattern, so it is a safety net and not a guarantee: "the password is swordfish" has
// no shape to recognise. Where a value could be a secret or something harmless of the same shape
// (a Solana key and a transaction signature look alike), it is removed.
package redact

import (
	"regexp"
	"slices"
	"strings"
)

const mark = "[redacted]"

// rule replaces what a pattern matches after its first group, or all of it when it has no group.
// The pattern is only tried on text that has one of the hints in it, in lower case: patterns run
// at a megabyte or so a second, and a transcript can hold many of those.
type rule struct {
	hints []string
	re    *regexp.Regexp
}

func (r rule) apply(s, lower string) string {
	if !hasAny(lower, r.hints) {
		return s
	}
	if r.re.NumSubexp() == 0 {
		return r.re.ReplaceAllString(s, mark)
	}
	return r.re.ReplaceAllString(s, "${1}"+mark)
}

// Closing marks and quotes may be missing in all of these, when the text was cut before it got here.
var rules = []rule{
	{[]string{"private key"}, regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)},
	// A seed phrase to the end of its line, or of a numbered list.
	{[]string{"mnemonic", "phrase"}, regexp.MustCompile(`(?i)((?:mnemonic|(?:seed|recovery)[ _-]?phrase)\w*["'` + "`" + `]?\s*(?:is\b|[:=]+)\s*)[^\n]+(?:\n\s*\d{1,2}[.):][^\n]*)*`)},
	{[]string{"bearer", "basic"}, regexp.MustCompile(`(?i)(\b(?:bearer|basic)\s+)[A-Za-z0-9._~+/=-]{20,}`)},
	// curl -u name:password, and mysql -ppassword.
	{[]string{"-u"}, regexp.MustCompile(`(\s(?:-u|--user)[ =]?["']?[^\s:"']+:)[^\s"']+`)},
	{[]string{"mysql", "mariadb"}, regexp.MustCompile(`(\b(?:mysql|mariadb)[^\n]*?\s-p)[^\s-]\S*`)},
	// Addresses that are themselves the credential.
	{[]string{"hooks.slack.com", "/api/webhooks/", "alchemy.com", "infura.io", "quiknode.pro", "ankr.com"}, regexp.MustCompile(`(\bhooks\.slack\.com/services/|\bdiscord(?:app)?\.com/api/webhooks/|(?:alchemy\.com|infura\.io|quiknode\.pro|ankr\.com)/)[^\s"'` + "`" + `]+`)},
	// Tokens that announce themselves with a prefix.
	{[]string{"sk-", "k_live_", "k_test_", "gh", "glpat-", "xox", "akia", "asia", "aiza", "gocspx-", "sg.", "npm_", "hf_", "gsk_", "whsec_", "sbp_", "shpat_", "dop_v1_", "dckr_pat_", "xai-", "pplx-", "pypi-", "age-secret-key-", "eyj", ":aa"}, regexp.MustCompile(`\b(?:` + strings.Join([]string{
		`sk-[\w-]{16,}`,                         // Anthropic, OpenAI
		`(?:sk|pk|rk)_(?:live|test)_\w{10,}`,    // Stripe, Paystack
		`gh[a-z]_\w{20,}`, `github_pat_\w{20,}`, // GitHub
		`glpat-[\w-]{16,}`,                    // GitLab
		`xox[a-z]-[\w-]{10,}`,                 // Slack
		`(?:AKIA|ASIA)[A-Z0-9]{16}`,           // AWS
		`AIza[\w-]{30,}`, `GOCSPX-[\w-]{20,}`, // Google
		`SG\.[\w-]{16,}(?:\.[\w-]+)?`,                            // SendGrid
		`(?:npm|hf|gsk|whsec|sbp|shpat|dop_v1|dckr_pat)_\w{20,}`, // npm, Hugging Face, Groq, webhook secrets, Supabase, Shopify, DigitalOcean, Docker
		`(?:xai|pplx|pypi)-[\w-]{20,}`,                           // xAI, Perplexity, PyPI
		`AGE-SECRET-KEY-\w+`,                                     // age
		`eyJ[\w-]{10,}(?:\.[\w-]*)*`,                             // JSON web tokens
		`\d{8,10}:[\w-]{35}`,                                     // Telegram bots
	}, "|") + `)`)},
	// A YAML block under a secret's name.
	{secretHints, regexp.MustCompile(`([\w.-]*(?:` + secretName + `)[\w.-]*:[ \t]*[|>][+-]?[ \t]*\n)(?:[ \t]+\S[^\n]*(?:\n|\z))+`)},
}

const (
	secretName = `(?i:passw(?:or)?d|passphrase|secret|token|credential|api[_-]?key|private[_-]?key|access[_-]?key|auth[_-]?key)`
	// Names that hold a secret only as a whole word: DB_PASS and pwd, but not bypass.
	secretWord = `(?i:\b|_)(?i:pass|pwd)|[A-Z]PASS|(?i:_key)`
	value      = `(\\"[^"\n]*"?|"(?:[^"\\\n]|\\.)*"?|\\?'[^'\n]*'?|[^\s"'` + "`" + `]+)`
)

var secretHints = []string{"pass", "pwd", "secret", "token", "credential", "key"}

var (
	// Raw key material: 64 bytes as base58, 32 or 64 bytes as hex, and keys as a list of bytes.
	rawKey   = regexp.MustCompile(`\b[1-9A-HJ-NP-Za-km-z]{86,88}\b|\b(?:0x)?(?:[0-9a-fA-F]{64}){1,2}\b|\[\s*(?:\d{1,3}\s*,\s*){31,}\d{1,3}\s*\]`)
	urlLogin = regexp.MustCompile(`(\b[A-Za-z][A-Za-z0-9+.-]*://[^\s:/@]*:)([^\s"'<>]+)@`)
	port     = regexp.MustCompile(`^\d{1,5}/`)

	// name=value, name: value, "name": "value", --name value and "the password is value1".
	assignments = []*regexp.Regexp{
		regexp.MustCompile(`([\w.-]*(?:` + secretName + `[\w.-]*|(?:` + secretWord + `)\b))(\\?["']?\s*(?::=|[:=]=?)\s*)` + value),
		regexp.MustCompile(`(--[\w-]*` + secretName + `[\w-]*)(\s+)` + value),
	}
	prose     = regexp.MustCompile(`(?i)(\b(?:password|passphrase|passcode|secret|token|api key)\s+(?:is|was)\s*:?\s+["'` + "`" + `]?)([^\s"'` + "`" + `]{4,})`)
	unlikely  = regexp.MustCompile(`[0-9!@#$%^&*]`)
	number    = regexp.MustCompile(`^[\d.,_]+[kKmM]?$`)
	variable  = regexp.MustCompile(`^\$(?:[A-Za-z_]\w*[,;]?$|[{(])`)
	call      = regexp.MustCompile(`^[\w.]+\((?:$|.*\)[,;]?$)`)
	quoteMark = `\"'`
)

// Text returns s with everything that looks like a credential replaced by a marker.
func Text(s string) string {
	lower := strings.ToLower(s)
	for _, r := range rules {
		s = r.apply(s, lower)
	}
	// What is left never spans a blank line, and most paragraphs have nothing to look at.
	parts := strings.Split(s, "\n\n")
	for i, p := range parts {
		parts[i] = paragraph(p)
	}
	return strings.Join(parts, "\n\n")
}

func paragraph(s string) string {
	if hasLongRun(s) {
		s = rawKey.ReplaceAllString(s, mark)
	}
	if strings.Contains(s, "://") {
		s = replace(urlLogin, s, func(p []string) string {
			if port.MatchString(p[2]) {
				return p[0]
			}
			return p[1] + mark + "@"
		})
	}
	if !hasAny(strings.ToLower(s), secretHints) {
		return s
	}
	for _, re := range assignments {
		s = replace(re, s, func(p []string) string {
			if harmless(p[1], p[3]) {
				return p[0]
			}
			return p[1] + p[2] + mark
		})
	}
	return replace(prose, s, func(p []string) string {
		if !unlikely.MatchString(p[2]) || strings.HasPrefix(p[2], mark) {
			return p[0]
		}
		return p[1] + mark
	})
}

func hasAny(s string, subs []string) bool {
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(s, sub) })
}

// hasLongRun reports whether s has 64 characters in a row that could be a key: letters and
// digits, or numbers in a list.
func hasLongRun(s string) bool {
	word, list := 0, 0
	for i := range len(s) {
		c := s[i]
		digit := c >= '0' && c <= '9'
		if digit || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			word++
		} else {
			word = 0
		}
		if digit || c == ',' || c == ' ' || c == '\n' || c == '\t' || c == '\r' {
			list++
		} else {
			list = 0
		}
		if word >= 64 || list >= 64 {
			return true
		}
	}
	return false
}

func replace(re *regexp.Regexp, s string, f func(groups []string) string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string { return f(re.FindStringSubmatch(m)) })
}

// harmless reports whether a value given to a secret-sounding name is plainly not the secret:
// a token count, a variable, a call, a placeholder.
func harmless(name, value string) bool {
	v := strings.Trim(value, quoteMark)
	switch {
	case len(v) < 4, strings.HasPrefix(v, mark), strings.HasPrefix(v, "<"), strings.HasPrefix(v, "{{"), call.MatchString(v):
		return true
	// A shell leaves $ alone inside single quotes, so there it is part of the secret.
	case variable.MatchString(v) && !strings.HasPrefix(value, "'"):
		return true
	case strings.HasSuffix(strings.ToLower(name), "tokens"):
		return number.MatchString(v) || !unlikely.MatchString(v)
	case strings.HasSuffix(strings.ToLower(name), "pwd"):
		return strings.HasPrefix(v, "/") || strings.HasPrefix(v, "~") // the working directory
	case strings.HasSuffix(name, "_key") && !namedSecret.MatchString(name):
		return len(v) < 16 || !unlikely.MatchString(v) // primary_key: user_id, unlike HELIUS_KEY
	}
	switch strings.ToLower(strings.TrimRight(v, ",;")) {
	case "true", "false", "null", "none", "string":
		return true
	}
	return false
}

var namedSecret = regexp.MustCompile(secretName)
