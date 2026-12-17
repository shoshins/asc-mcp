package asc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fakeRunner(t *testing.T, script string, configure func(*Config)) *Runner {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX script fixture")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "asc")
	key := filepath.Join(dir, "dummy.p8")
	content := []byte("#!/bin/sh\n" + script + "\n")
	if err := os.WriteFile(binary, content, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("not a real credential"), 0600); err != nil {
		t.Fatal(err)
	}
	config := Config{
		Executable:     binary,
		KeyID:          "TESTKEY123",
		IssuerID:       "00000000-0000-0000-0000-000000000000",
		PrivateKeyPath: key,
	}
	if configure != nil {
		configure(&config)
	}
	hash := sha256.Sum256(content)
	r, err := newRunner(config, hex.EncodeToString(hash[:]))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestListAppsIsolatedEnvironment(t *testing.T) {
	t.Setenv("ASC_BEARER_TOKEN", "do-not-inherit")
	t.Setenv("ASC_TELEMETRY_ENDPOINT", "do-not-inherit")
	r := fakeRunner(t, `[ "$1" = api ] && [ "$2" = GET ] && [ "$3" = /v1/apps ] || exit 10
[ "$4" = --query ] && [ "$5" = limit=42 ] || exit 11
[ "$ASC_READ_ONLY" = 1 ] && [ "$DO_NOT_TRACK" = 1 ] || exit 12
[ -z "$ASC_BEARER_TOKEN" ] && [ -z "$ASC_TELEMETRY_ENDPOINT" ] || exit 13
printf '{"data":[]}'`, nil)
	got, err := r.ListApps(context.Background(), 42)
	if err != nil || string(got) != `{"data":[]}` {
		t.Fatalf("got %s, err %v", got, err)
	}
}

func TestValidationBlocksExecution(t *testing.T) {
	r := fakeRunner(t, "exit 99", nil)
	if _, err := r.GetApp(context.Background(), "../../auth"); err == nil {
		t.Fatal("invalid identifier accepted")
	}
	if _, err := r.ListApps(context.Background(), 201); err == nil {
		t.Fatal("invalid limit accepted")
	}
	if _, err := r.CreateBetaGroup(context.Background(), "123", "QA", false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("expected confirmation error, got %v", err)
	}
}

func TestConfirmedWriteUsesStdin(t *testing.T) {
	t.Setenv("ASC_READ_ONLY", "1")
	r := fakeRunner(t, `[ "$1" = api ] && [ "$2" = POST ] && [ "$3" = /v1/betaGroups ] || exit 10
[ "$4" = --confirm ] && [ "$5" = --body-file ] && [ "$6" = - ] || exit 11
[ -z "$ASC_READ_ONLY" ] || exit 12
IFS= read -r body || :
printf '%s' "$body"`, nil)
	got, err := r.CreateBetaGroup(context.Background(), "123", "QA", true)
	if err != nil {
		t.Fatal(err)
	}
	var value struct {
		Data struct {
			Type       string            `json:"type"`
			Attributes map[string]string `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got, &value); err != nil || value.Data.Type != "betaGroups" || value.Data.Attributes["name"] != "QA" {
		t.Fatalf("unexpected request body: %s", got)
	}
}

func TestErrorsDoNotExposeStderr(t *testing.T) {
	r := fakeRunner(t, "printf 'secret-marker' >&2; exit 3", nil)
	_, err := r.ListApps(context.Background(), 1)
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 3 || strings.Contains(err.Error(), "secret-marker") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOutputLimit(t *testing.T) {
	r := fakeRunner(t, "printf '123456789'", func(c *Config) { c.MaxOutputBytes = 8 })
	if _, err := r.ListApps(context.Background(), 1); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("expected output limit, got %v", err)
	}
}

func TestInvalidJSON(t *testing.T) {
	r := fakeRunner(t, "printf 'not json'", nil)
	if _, err := r.ListApps(context.Background(), 1); !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("expected invalid JSON, got %v", err)
	}
}

func TestTimeout(t *testing.T) {
	r := fakeRunner(t, "while :; do :; done", func(c *Config) { c.Timeout = 100 * time.Millisecond })
	if _, err := r.ListApps(context.Background(), 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestChecksumMismatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	path := filepath.Join(t.TempDir(), "asc")
	if err := os.WriteFile(path, []byte("wrong file"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutable(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("invalid executable accepted")
	}
}

func TestWriteDispatchClassification(t *testing.T) {
	req := Request{Operation: Operation{Method: "PATCH", Path: "/v1/apps/{id}"}, IDs: []string{"123"}}
	ctx := context.Background()
	t.Run("start failure", func(t *testing.T) {
		r := fakeRunner(t, "exit 0", nil)
		if err := os.Remove(r.config.Executable); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Execute(ctx, req, true); !errors.Is(err, ErrNotDispatched) {
			t.Fatalf("expected pre-dispatch error, got %v", err)
		}
	})
	for _, item := range []struct {
		name, script string
		want         error
	}{
		{"invalid output", "printf 'invalid'", ErrInvalidJSON},
		{"output limit", "printf '123456789'", ErrOutputLimit},
		{"timeout", "while :; do :; done", context.DeadlineExceeded},
		{"nonzero exit", "exit 3", nil},
	} {
		t.Run(item.name, func(t *testing.T) {
			r := fakeRunner(t, item.script, func(c *Config) {
				c.MaxOutputBytes = 8
				c.Timeout = time.Second
			})
			_, err := r.Execute(ctx, req, true)
			if err == nil || errors.Is(err, ErrNotDispatched) {
				t.Fatalf("launched CLI failure was misclassified: %v", err)
			}
			if item.want != nil && !errors.Is(err, item.want) {
				t.Fatalf("expected %v, got %v", item.want, err)
			}
			if item.want == nil {
				var exit *ExitError
				if !errors.As(err, &exit) || exit.Code != 3 {
					t.Fatalf("expected exit code 3, got %v", err)
				}
			}
		})
	}
}
