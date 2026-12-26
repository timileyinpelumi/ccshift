package redact

import (
	"strings"
	"testing"
)

func TestTextRemovesCredentials(t *testing.T) {
	// Built from parts so that secret scanners leave this file alone.
	base58 := strings.Repeat("5KJvsngHeMpm884wtkJN", 5)[:88]
	hex := strings.Repeat("9f86d081", 8)
	jwt := "eyJ" + "hbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N"
	for _, c := range []struct{ name, in, secret, keep string }{
		{"known prefix in prose", "use sk-ant-" + "api03-abcdefghijklmnop for now", "abcdefghijklmnop", "for now"},
		{"Paystack key", "sk_live_" + "0123456789abcdef", "0123456789abcdef", ""},
		{"GitHub token", "clone with ghp_" + "abcdefghijklmnopqrstuvwxyz0123456789", "abcdefghij", "clone with"},
		{"JSON web token", "Authorization: Bearer " + jwt, "hbGci", "Bearer"},
		{"JSON web token cut short", jwt[:40], "hbGci", ""},
		{"login in a URL", "psql postgres://app:hunter2@db.internal/shop", "hunter2", "db.internal/shop"},
		{"API key in a URL", "curl https://rpc.example.com/?api-key=0b7c2a11-77aa", "0b7c2a11", "rpc.example.com"},
		{"exported variable", "export DB_PASSWORD=swordfish && make up", "swordfish", "make up"},
		{"variable ending in _KEY", "HELIUS_KEY=abcd-efgh go run .", "abcd-efgh", "go run ."},
		{"JSON", `{"apiKey": "correct horse", "port": 5432}`, "correct horse", `"port": 5432`},
		{"JSON inside a shell string", `curl -d "{\"password\":\"hunter2 x\"}"`, "hunter2", "curl"},
		{"quote cut off", `client_secret = "abc def ghi`, "abc def", "client_secret"},
		{"flag", "mysql --password hunter2 shop", "hunter2", "shop"},
		{"Go assignment", `token := "abc123xyz"`, "abc123xyz", "token"},
		{"private key", "a\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNz\n-----END OPENSSH PRIVATE KEY-----\nz", "b3BlbnNz", "\nz"},
		{"private key cut short", "-----BEGIN PRIVATE KEY-----\nMIIEvQ", "MIIEvQ", ""},
		{"Solana key", "wallet " + base58 + " funded", base58[:20], "funded"},
		{"Solana key file", "[" + strings.Repeat("12, 200, ", 31) + "7, 9]", "200", ""},
		{"EVM key", "0x" + hex, hex[:8], ""},
		{"64 bytes as hex", hex + hex, hex[:8], ""},
		{"numbered seed phrase", "Seed phrase:\n1. apple\n2. brave\n3. cat\ndone", "brave", "done"},
		{"dollar in single quotes", `DB_PASSWORD='$uper$ecret99'`, "uper", "DB_PASSWORD"},
		{"bracket in a password", "password=Tr0ub(dor3 ok", "dor3", "ok"},
		{"escaped quote", `{"password": "abc\"defSECRET", "port": 1}`, "defSECRET", `"port": 1`},
		{"YAML block", "db:\n  password: |\n    hunter2\n  host: db1\n", "hunter2", "db:"},
		{"lower case key name", "helius_key=0b7c2a11-77aa-4c1d", "0b7c2a11", "helius_key"},
		{"PASS", "DB_PASS=swordfish PGPASS=marlin", "swordfish", "PGPASS"},
		{"pwd", `{"pwd":"swordfish"}`, "swordfish", "pwd"},
		{"list of tokens", "auth_tokens=abc123,def456", "abc123", "auth_tokens"},
		{"slash in a URL password", "postgres://u:p@ss/word@db1/shop", "ss/word", "db1/shop"},
		{"curl login", "curl -u bob:hunter2 https://x.test", "hunter2", "https://x.test"},
		{"mysql password", "mysql -uroot -phunter2 shop", "hunter2", "shop"},
		{"key in an RPC address", "https://solana-mainnet.g.alchemy.com/v2/AbCdEf123456", "AbCdEf", "alchemy.com"},
		{"in a sentence", "the password is hunter2, try it", "hunter2", "try it"},
		{"seed phrase", "mnemonic: apple brave cat dog\nnext line", "brave", "next line"},
	} {
		got := Text(c.in)
		if strings.Contains(got, c.secret) || !strings.Contains(got, c.keep) {
			t.Errorf("%s: %q became %q", c.name, c.in, got)
		}
		if again := Text(got); again != got {
			t.Errorf("%s: a second pass changed %q to %q", c.name, got, again)
		}
	}
}

// Redaction that eats ordinary work makes the tool useless, so these must come through whole.
func TestTextKeepsOrdinaryText(t *testing.T) {
	for _, s := range []string{
		"The token is refreshed in session.go before it expires.",
		"set max_tokens: 4096 and input_tokens = 150000",
		"token := lexer.Next()",
		"password = os.Getenv(\"DB_PASSWORD\")",
		"export API_KEY=$HELIUS_API_KEY",
		"api_key: <your key>",
		"Basic authentication is off; see http://localhost:8080/login",
		"commit 9fceb02d0ae598e95dc970b74767f19372d61af8",
		"session 6f1c2b9e-0d4f-4f43-9a51-0f8a8f1f2f10",
		"The password is required and the token was rejected.",
		"PWD=/home/me/shop make",
		"bypass=true compass: north",
		"primary_key: user_id",
		"https://registry.test:443/@scope/pkg",
		"primary_key: id, port 5432, ratio [1, 2, 3]",
	} {
		if got := Text(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

// Each kind of token has a hint that decides whether its pattern is tried at all. One without a
// matching hint would never be removed, and nothing else would show it.
func TestTextKnowsEachKindOfToken(t *testing.T) {
	const body = "Ab1Cd2Ef3Gh4Jk5Lm6Np7Qr8St9Uv0Wx1Yz"
	for _, prefix := range []string{
		"sk-", "sk-ant-api03-", "sk_live_", "pk_test_", "rk_live_", "ghp_", "gho_", "github_pat_", "glpat-", "xoxb-",
		"AIza", "GOCSPX-", "SG.", "npm_", "hf_", "gsk_", "whsec_", "sbp_", "shpat_", "dop_v1_", "dckr_pat_",
		"xai-", "pplx-", "pypi-", "AGE-SECRET-KEY-", "eyJ", "123456789:AA",
		"https://hooks.slack.com/services/", "https://discord.com/api/webhooks/", "https://eth.g.alchemy.com/v2/",
		"https://mainnet.infura.io/v3/", "https://x.solana-mainnet.quiknode.pro/", "https://rpc.ankr.com/eth/",
	} {
		if got := Text("use " + prefix + body + " now"); strings.Contains(got, body[4:12]) || !strings.HasSuffix(got, " now") {
			t.Errorf("%s: %q", prefix, got)
		}
	}
	if got := Text("AKIA" + "ABCDEFGHIJKLMNOP"); got != mark {
		t.Errorf("AWS: %q", got)
	}
}
