package orca

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCleanTextDropsEscapesAndControls(t *testing.T) {
	cases := map[string]string{
		"plain ação 🚀\n\tok":                "plain ação 🚀\n\tok",
		"a\x1b]52;c;QUJD\x07b":              "ab",
		"\x1b[31mred\x1b[0m":                "red",
		"x\x1b]8;;https://evil.test\x1b\\y": "xy",
		"line\r\nnext":                      "line\nnext",
		"bell\x07 back\x08 del\x7f nul\x00": "bell back del nul",
		"c1\u009b31m csi":                   "c131m csi",
		"safe\u202Eevil\u2066x\u2069":       "safeevilx",
		// ESC plus one byte is a complete two-byte escape sequence.
		"lone\x1bescape": "lonescape",
	}
	for in, want := range cases {
		if got := CleanText(in); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecodeResultSanitizesEveryString(t *testing.T) {
	raw := json.RawMessage(`{"title":"T\u001b]0;pwn\u0007itle","entries":[{"text":"hi\u001b]52;c;QUJD\u0007 there","n":3}],"m":{"k\u001b[1m":"v\u0007"}}`)
	var out struct {
		Title   string `json:"title"`
		Entries []struct {
			Text string `json:"text"`
			N    int    `json:"n"`
		} `json:"entries"`
		M map[string]string `json:"m"`
	}
	if err := decodeResult("x", raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Title != "Title" || out.Entries[0].Text != "hi there" || out.Entries[0].N != 3 || out.M["k"] != "v" {
		t.Fatalf("not sanitized: %+v", out)
	}
}

func TestDecodeResultKeepsLargeNumbers(t *testing.T) {
	var out struct {
		At int64 `json:"at"`
	}
	if err := decodeResult("x", json.RawMessage(`{"at":1801234567890123}`), &out); err != nil || out.At != 1801234567890123 {
		t.Fatalf("at=%d err=%v", out.At, err)
	}
}

func TestLoadMetadataRefusesFileOthersCanWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orca-runtime.json")
	body := `{"transports":[{"kind":"unix","endpoint":"/tmp/x.sock"}],"authToken":"secret-token"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetadata(path); err != nil {
		t.Fatalf("private file refused: %v", err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	_, err := LoadMetadata(path)
	if err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatal("error leaks the token")
	}
}

func TestSendMessageKeepsDashTextAsOneFlag(t *testing.T) {
	r := &fakeRunner{}
	w := &CLIWriter{Runner: r}
	_ = w.SendMessage(context.Background(), "c1", "--now please")
	want := []string{"agent", "send", "--id=c1", "--text=--now please", "--json"}
	if len(r.calls) != 1 || !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("argv = %q, want %q", r.calls, want)
	}
}

func TestResolveBinary(t *testing.T) {
	exists := func(ok ...string) func(string) bool {
		return func(p string) bool {
			for _, o := range ok {
				if o == p {
					return true
				}
			}
			return false
		}
	}
	look := func(found bool) func(string) (string, error) {
		return func(string) (string, error) {
			if found {
				return "/usr/local/bin/orca", nil
			}
			return "", os.ErrNotExist
		}
	}
	if got := resolveBinary("/custom/orca", look(true), exists("/custom/orca")); got != "/custom/orca" {
		t.Errorf("env override: %q", got)
	}
	if got := resolveBinary("relative-or-missing", look(true), exists()); got != "/usr/local/bin/orca" {
		t.Errorf("bad env falls to PATH: %q", got)
	}
	if got := resolveBinary("", look(false), exists(appBundleCLI)); got != appBundleCLI {
		t.Errorf("app bundle fallback: %q", got)
	}
	if got := resolveBinary("", look(false), exists()); got != "orca" {
		t.Errorf("last resort: %q", got)
	}
}
