package asc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// This test exercises only the pinned CLI's offline schema index. It never
// uses an Apple credential or sends an API request.
func TestPinnedCLISchema(t *testing.T) {
	binary := os.Getenv("ASC_TEST_CLI_PATH")
	if binary == "" {
		t.Skip("set ASC_TEST_CLI_PATH to the reviewed upstream binary")
	}
	key := filepath.Join(t.TempDir(), "fixture.p8")
	if err := os.WriteFile(key, []byte("not a real credential"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := New(Config{Executable: binary, KeyID: "TESTKEY123", IssuerID: "00000000-0000-0000-0000-000000000000", PrivateKeyPath: key})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ops, err := r.ListOperations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) < 1000 {
		t.Fatalf("unexpectedly small schema: %d", len(ops))
	}
	seen := make(map[string]bool, len(ops))
	nonJSON := 0
	for _, op := range ops {
		if !validTemplate(op.Path) || !isMethod(op.Method) || seen[op.ID()] {
			t.Fatalf("invalid or duplicate operation: %+v", op)
		}
		seen[op.ID()] = true
		if !op.SupportsJSON() {
			nonJSON++
		}
	}
	if nonJSON != 8 {
		t.Fatalf("expected eight specialized endpoints; found %d", nonJSON)
	}
	if !seen["GET /v1/apps"] || !seen["POST /v1/betaGroups"] {
		t.Fatal("expected read and write operations in catalog")
	}
	data, err := r.DescribeOperation(ctx, Operation{Method: "GET", Path: "/v1/apps"})
	if err != nil {
		t.Fatal(err)
	}
	var details []struct {
		Method     string            `json:"method"`
		Path       string            `json:"path"`
		Parameters []json.RawMessage `json:"parameters"`
	}
	if err := json.Unmarshal(data, &details); err != nil || len(details) != 1 || details[0].Path != "/v1/apps" || len(details[0].Parameters) == 0 {
		t.Fatalf("unexpected schema: %s, %v", data, err)
	}
	t.Logf("verified %d indexed operations, including %d requiring specialized adapters", len(ops), nonJSON)
}
