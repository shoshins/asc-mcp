package asc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const workflowFixtureID = "12345678-1234-1234-1234-123456789abc"

var pngFixture = []byte("\x89PNG\r\n\x1a\nfixture")

func stageFixture(t *testing.T, root, principal, ext string, data []byte) (string, string) {
	t.Helper()
	dir := filepath.Join(root, principal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	id := hex.EncodeToString(digest[:]) + "." + ext
	path := filepath.Join(dir, id)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return id, path
}

func TestWorkflowCommands(t *testing.T) {
	imageID := strings.Repeat("a", 64) + ".png"
	videoID := strings.Repeat("b", 64) + ".mp4"
	ipaID := strings.Repeat("c", 64) + ".ipa"
	pkgID := strings.Repeat("d", 64) + ".pkg"
	for _, item := range []struct {
		req  WorkflowRequest
		want string
	}{
		{WorkflowRequest{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: imageID, DeviceType: "IPHONE_65"}, "screenshots upload --version-localization " + workflowFixtureID + " --path fixture --device-type IPHONE_65 --no-wait --output json"},
		{WorkflowRequest{Kind: "video_preview", TargetID: workflowFixtureID, ArtifactID: videoID, DeviceType: "IPHONE_65"}, "video-previews upload --version-localization " + workflowFixtureID + " --path fixture --device-type IPHONE_65 --no-wait --output json"},
		{WorkflowRequest{Kind: "iap_review_screenshot", TargetID: "123", ArtifactID: imageID}, "iap review-screenshots create --iap-id 123 --file fixture --output json"},
		{WorkflowRequest{Kind: "subscription_review_screenshot", TargetID: "123", ArtifactID: imageID}, "subscriptions review-screenshots create --subscription-id 123 --file fixture --output json"},
		{WorkflowRequest{Kind: "build_upload", TargetID: "123", ArtifactID: ipaID, Version: "2.4.0", BuildNumber: "42", Platform: "IOS"}, "builds upload --app 123 --ipa fixture --version 2.4.0 --build-number 42 --platform IOS --if-exists fail --checksum --concurrency 2 --output json"},
		{WorkflowRequest{Kind: "build_upload", TargetID: "123", ArtifactID: pkgID, Version: "2.4.0", BuildNumber: "42", Platform: "MAC_OS"}, "builds upload --app 123 --pkg fixture --version 2.4.0 --build-number 42 --platform MAC_OS --if-exists fail --checksum --concurrency 2 --output json"},
		{WorkflowRequest{Kind: "stage_release", TargetID: "123", Version: "2.4.0", BuildID: workflowFixtureID, SourceVersionID: workflowFixtureID, Platform: "IOS"}, "release stage --app 123 --version 2.4.0 --build-id " + workflowFixtureID + " --copy-metadata-from " + workflowFixtureID + " --platform IOS --checkpoint-file stage-checkpoint.json --confirm --output json"},
		{WorkflowRequest{Kind: "submit_review", TargetID: workflowFixtureID, AppID: "123", BuildID: workflowFixtureID, Platform: "IOS"}, "review submit --app 123 --version-id " + workflowFixtureID + " --build-id " + workflowFixtureID + " --platform IOS --confirm --output json"},
	} {
		args, p, err := workflowCommand(item.req, "fixture")
		if err != nil || strings.Join(args, " ") != item.want || len(p.Reconcile) == 0 || len(p.Effects) == 0 {
			t.Fatalf("incorrect workflow: %v, %v", args, err)
		}
	}
	for _, req := range []WorkflowRequest{
		{Kind: "screenshot", TargetID: "../../key", ArtifactID: imageID, DeviceType: "IPHONE_65"},
		{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: "../secret.png", DeviceType: "IPHONE_65"},
		{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: imageID, DeviceType: "--replace"},
		{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: videoID, DeviceType: "IPHONE_65"},
		{Kind: "build_upload", TargetID: "123", ArtifactID: ipaID, Version: "2.4.0", BuildNumber: "42", Platform: "MAC_OS"},
		{Kind: "build_upload", TargetID: "123", ArtifactID: pkgID, Version: "2.4.0", BuildNumber: "42", Platform: "IOS"},
		{Kind: "build_upload", TargetID: "123", ArtifactID: imageID, Version: "2.4.0", BuildNumber: "42", Platform: "IOS"},
		{Kind: "build_upload", TargetID: "123", ArtifactID: ipaID, Version: "2.4.0", BuildNumber: "--wait", Platform: "IOS"},
		{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: ipaID, DeviceType: "IPHONE_65"},
		{Kind: "stage_release", TargetID: "123", Version: "--confirm", BuildID: workflowFixtureID, SourceVersionID: workflowFixtureID, Platform: "IOS"},
		{Kind: "stage_release", TargetID: "123", Version: "2.4.0", BuildID: workflowFixtureID, SourceVersionID: "2.3.2", Platform: "IOS"},
		{Kind: "stage_release", TargetID: "123", Version: "2.4.0", BuildID: workflowFixtureID, SourceVersionID: workflowFixtureID, Platform: "IOS", ArtifactID: imageID},
		{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: imageID, DeviceType: "IPHONE_65", Version: "2.4.0"},
		{Kind: "submit_review", TargetID: workflowFixtureID, AppID: "bundle.id", BuildID: workflowFixtureID, Platform: "IOS"},
	} {
		if _, _, err := workflowCommand(req, "fixture"); err == nil {
			t.Fatalf("invalid workflow accepted: %+v", req)
		}
	}
}

func TestArtifactBoundary(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	principal := strings.Repeat("a", 64)
	id, path := stageFixture(t, root, principal, "png", pngFixture)
	r := fakeRunner(t, "exit 99", func(c *Config) { c.ArtifactDir = root })
	req := WorkflowRequest{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: id, DeviceType: "IPHONE_65"}
	ctx := context.Background()
	plan, err := r.PrepareWorkflow(ctx, principal, req)
	if err != nil || plan.Artifact == nil || plan.Artifact.ID != id || plan.Artifact.SizeBytes != int64(len(pngFixture)) {
		t.Fatalf("unexpected preview: %+v, %v", plan, err)
	}
	if _, err := r.PrepareWorkflow(ctx, strings.Repeat("b", 64), req); !errors.Is(err, errArtifact) {
		t.Fatalf("cross-principal access accepted: %v", err)
	}
	if _, err := r.ExecuteWorkflow(ctx, principal, plan, false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("unconfirmed upload accepted: %v", err)
	}
	if err := os.WriteFile(path, append(append([]byte{}, pngFixture...), 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ExecuteWorkflow(ctx, principal, plan, true); !errors.Is(err, errArtifact) {
		t.Fatalf("changed artifact reached CLI: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, pngFixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PrepareWorkflow(ctx, principal, req); !errors.Is(err, errArtifact) {
		t.Fatalf("symbolic link accepted: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, path); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PrepareWorkflow(ctx, principal, req); !errors.Is(err, errArtifact) {
		t.Fatalf("hard link accepted: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	_, path = stageFixture(t, root, principal, "png", pngFixture)
	old := time.Now().Add(-artifactTTL - time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PrepareWorkflow(ctx, principal, req); !errors.Is(err, errArtifact) {
		t.Fatalf("expired artifact accepted: %v", err)
	}
	bad, _ := stageFixture(t, root, principal, "png", []byte("not a PNG"))
	req.ArtifactID = bad
	if _, err := r.PrepareWorkflow(ctx, principal, req); !errors.Is(err, errArtifact) {
		t.Fatalf("wrong media type accepted: %v", err)
	}
	big, bigPath := stageFixture(t, root, principal, "png", []byte("oversized"))
	if err := os.Truncate(bigPath, maxImageBytes+1); err != nil {
		t.Fatal(err)
	}
	req.ArtifactID = big
	if _, err := r.PrepareWorkflow(ctx, principal, req); !errors.Is(err, errArtifact) {
		t.Fatalf("oversized artifact accepted: %v", err)
	}
}

func TestWorkflowUploadSnapshot(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	id, original := stageFixture(t, root, "local", "png", pngFixture)
	r := fakeRunner(t, `[ "$1" = screenshots ] && [ "$2" = upload ] || exit 10
[ "$5" = --path ] && [ -f "$6" ] || exit 11
[ "$6" = "$HOME/${6##*/}" ] && [ "${6##*/}" = `+id+` ] || exit 12
[ "$9" = --no-wait ] && [ "$#" = 11 ] && [ -z "$ASC_READ_ONLY" ] && [ -z "$ASC_ARTIFACT_DIR" ] || exit 13
printf '{"filePath":"%s","state":"UPLOADED"}' "$6"`, func(c *Config) { c.ArtifactDir = root })
	ctx := context.Background()
	plan, err := r.PrepareWorkflow(ctx, "local", WorkflowRequest{Kind: "screenshot", TargetID: workflowFixtureID, ArtifactID: id, DeviceType: "IPHONE_65"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.ExecuteWorkflow(ctx, "local", plan, true)
	if err != nil || string(got) != `{"filePath":"[workspace]/`+id+`","state":"UPLOADED"}` {
		t.Fatalf("unexpected workflow output: %s, %v", got, err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal("operator artifact was removed")
	}
}

func TestStageReleasePrivateCheckpoint(t *testing.T) {
	r := fakeRunner(t, `[ "$*" = "release stage --app 123 --version 2.4.0 --build-id `+workflowFixtureID+` --copy-metadata-from `+workflowFixtureID+` --platform IOS --checkpoint-file stage-checkpoint.json --confirm --output json" ] || exit 10
[ ! -e stage-checkpoint.json ] && [ -z "$ASC_READ_ONLY" ] || exit 11
printf '{}' > stage-checkpoint.json
printf '{"checkpointFile":"%s/stage-checkpoint.json","status":"ok"}' "$HOME"`, nil)
	ctx := context.Background()
	req := WorkflowRequest{Kind: "stage_release", TargetID: "123", Version: "2.4.0", BuildID: workflowFixtureID, SourceVersionID: workflowFixtureID, Platform: "IOS"}
	plan, err := r.PrepareWorkflow(ctx, "local", req)
	if err != nil || len(plan.Reconcile) != 2 {
		t.Fatalf("incorrect release plan: %+v, %v", plan, err)
	}
	if _, err := r.ExecuteWorkflow(ctx, "local", plan, false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("unconfirmed stage accepted: %v", err)
	}
	got, err := r.ExecuteWorkflow(ctx, "local", plan, true)
	if err != nil || string(got) != `{"checkpointFile":"[workspace]/stage-checkpoint.json","status":"ok"}` {
		t.Fatalf("unexpected release stage result: %s, %v", got, err)
	}
}

func TestBuildUploadSnapshot(t *testing.T) {
	for _, item := range []struct {
		ext, flag, platform, contentType string
		data                             []byte
	}{
		{"ipa", "--ipa", "IOS", "application/zip", []byte("PK\x03\x04fixture")},
		{"pkg", "--pkg", "MAC_OS", "application/x-xar", []byte("xar!fixture")},
	} {
		t.Run(item.ext, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Chmod(root, 0700); err != nil {
				t.Fatal(err)
			}
			id, original := stageFixture(t, root, "local", item.ext, item.data)
			r := fakeRunner(t, `[ "$*" = "builds upload --app 123 `+item.flag+` $HOME/`+id+` --version 2.4.0 --build-number 42 --platform `+item.platform+` --if-exists fail --checksum --concurrency 2 --output json" ] || exit 10
[ -f "$6" ] && [ -z "$ASC_READ_ONLY" ] && [ "$ASC_UPLOAD_TIMEOUT" = "2m0s" ] || exit 11
printf '{"uploadId":"fixture","uploaded":true}'`, func(c *Config) {
				c.ArtifactDir = root
				c.Timeout = 2 * time.Minute
			})
			ctx := context.Background()
			req := WorkflowRequest{Kind: "build_upload", TargetID: "123", ArtifactID: id, Version: "2.4.0", BuildNumber: "42", Platform: item.platform}
			plan, err := r.PrepareWorkflow(ctx, "local", req)
			if err != nil || plan.Artifact == nil || plan.Artifact.ContentType != item.contentType ||
				plan.Artifact.ID != id || len(plan.Reconcile) != 2 {
				t.Fatalf("incorrect build plan: %+v, %v", plan, err)
			}
			if _, err := r.PrepareWorkflow(ctx, strings.Repeat("b", 64), req); !errors.Is(err, errArtifact) {
				t.Fatalf("cross-principal build artifact accepted: %v", err)
			}
			if _, err := r.ExecuteWorkflow(ctx, "local", plan, false); !errors.Is(err, ErrUnconfirmed) {
				t.Fatalf("unconfirmed build upload accepted: %v", err)
			}
			got, err := r.ExecuteWorkflow(ctx, "local", plan, true)
			if err != nil || string(got) != `{"uploadId":"fixture","uploaded":true}` {
				t.Fatalf("unexpected build upload result: %s, %v", got, err)
			}
			if err := os.WriteFile(original, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := r.ExecuteWorkflow(ctx, "local", plan, true); !errors.Is(err, errArtifact) {
				t.Fatalf("modified build artifact accepted: %v", err)
			}
			bad, _ := stageFixture(t, root, "local", item.ext, []byte("wrong signature"))
			req.ArtifactID = bad
			if _, err := r.PrepareWorkflow(ctx, "local", req); !errors.Is(err, errArtifact) {
				t.Fatalf("invalid build signature accepted: %v", err)
			}
			if artifactLimit(id) != 4<<30 {
				t.Fatal("incorrect build artifact size limit")
			}
		})
	}
}
