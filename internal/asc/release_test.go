package asc

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	specialized := 0
	for _, op := range ops {
		if !validTemplate(op.Path) || !isMethod(op.Method) || seen[op.ID()] {
			t.Fatalf("invalid or duplicate operation: %+v", op)
		}
		seen[op.ID()] = true
		if !op.SupportsJSON() {
			nonJSON++
		}
		if op.Adapter() == "specialized_cli" {
			specialized++
		}
	}
	if specialized != 8 {
		t.Fatalf("expected eight implemented specialized adapters; found %d", specialized)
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
	for _, item := range []struct {
		path    string
		filters []string
	}{
		{"/v1/salesReports", []string{"filter[vendorNumber]", "filter[reportType]", "filter[reportSubType]", "filter[frequency]", "filter[reportDate]", "filter[version]"}},
		{"/v1/financeReports", []string{"filter[vendorNumber]", "filter[reportType]", "filter[regionCode]", "filter[reportDate]"}},
	} {
		schema, err := r.DescribeOperation(ctx, Operation{Method: "GET", Path: item.path})
		if err != nil {
			t.Fatal(err)
		}
		for _, filter := range item.filters {
			if !strings.Contains(string(schema), filter) {
				t.Fatalf("report schema %s does not contain %s", item.path, filter)
			}
		}
	}
	for _, id := range []string{
		"GET /v1/appStoreVersionLocalizations/{id}/appScreenshotSets",
		"GET /v1/appStoreVersionLocalizations/{id}/appPreviewSets",
		"GET /v2/inAppPurchases/{id}/appStoreReviewScreenshot",
		"GET /v1/subscriptions/{id}/appStoreReviewScreenshot",
		"GET /v1/appStoreVersions/{id}",
		"GET /v1/apps/{id}/reviewSubmissions",
		"GET /v1/apps/{id}/appStoreVersions",
		"GET /v1/apps/{id}/appInfos",
		"GET /v1/builds/{id}",
		"GET /v1/apps/{id}/buildUploads",
		"GET /v1/apps/{id}/builds",
	} {
		if !seen[id] {
			t.Fatalf("missing reconciliation operation: %s", id)
		}
	}
	// Help is resolved entirely offline; no API calls or real credentials are used.
	for _, item := range []struct {
		command []string
		flag    string
	}{
		{[]string{"screenshots", "upload"}, "--no-wait"},
		{[]string{"video-previews", "upload"}, "--no-wait"},
		{[]string{"iap", "review-screenshots", "create"}, "--file"},
		{[]string{"subscriptions", "review-screenshots", "create"}, "--file"},
		{[]string{"review", "submit"}, "--build-id"},
		{[]string{"release", "stage"}, "--copy-metadata-from"},
		{[]string{"release", "stage"}, "--metadata-dir"},
		{[]string{"release", "stage"}, "--checkpoint-file"},
		{[]string{"builds", "upload"}, "--ipa"},
		{[]string{"builds", "upload"}, "--pkg"},
		{[]string{"builds", "upload"}, "--if-exists"},
		{[]string{"builds", "upload"}, "--checksum"},
		{[]string{"analytics", "sales"}, "--output-format"},
		{[]string{"finance", "reports"}, "--output-format"},
		{[]string{"performance", "metrics", "list"}, "--app"},
		{[]string{"performance", "metrics", "view"}, "--build-id"},
		{[]string{"performance", "overview"}, "--app"},
		{[]string{"performance", "diagnostics", "view"}, "--id"},
		{[]string{"subscriptions", "offers", "offer-codes", "values"}, "--batch-id"},
		{[]string{"iap", "offer-codes", "one-time-codes", "values"}, "--one-time-code-id"},
	} {
		cmd := exec.CommandContext(ctx, binary, append(item.command, "--help")...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "ASC_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", "ASC_BYPASS_KEYCHAIN=1", "ASC_READ_ONLY=1"}
		output, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(output), item.flag) {
			t.Fatalf("released CLI help mismatch for %v: %s, %v", item.command, output, err)
		}
	}
	t.Logf("verified %d indexed operations, %d requiring specialized adapters, and %d implemented CLI help surfaces", len(ops), nonJSON, specialized)
}
