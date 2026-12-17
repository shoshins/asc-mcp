package asc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const releaseMetadataFixture = `{"app_info":{"en-US":{"name":"Example","subtitle":"Sample subtitle"}},"version":{"en-US":{"description":"Example description","supportUrl":"https://example.com/support"},"fr-FR":{"whatsNew":"Nouvelle version"}}}`

func TestReleaseMetadataManifest(t *testing.T) {
	files, err := releaseMetadataFiles("2.4.0", releaseMetadataFixture)
	if err != nil || len(files) != 3 ||
		files[0].path != "metadata/app-info/en-US.json" ||
		files[1].path != "metadata/version/2.4.0/en-US.json" ||
		files[2].path != "metadata/version/2.4.0/fr-FR.json" ||
		string(files[0].data) != `{"name":"Example","subtitle":"Sample subtitle"}` {
		t.Fatalf("incorrect manifest conversion: %+v, %v", files, err)
	}
	for _, body := range []string{
		`{}`,
		`{"version":{}}`,
		`{"version":null}`,
		`{"version":{"en-US":{}}}`,
		`{"version":{"en-US":null}}`,
		`{"version":{"en-US":{"description":null}}}`,
		`{"version":{"en-US":{"description":false}}}`,
		`{"version":{"en-US":{"description":""}}}`,
		`{"version":{"en-US":{"description":" padded "}}}`,
		`{"version":{"en-US":{"description":"a","\u0064escription":"b"}}}`,
		`{"version":{"en-US":{"Description":"a"}}}`,
		`{"version":{"en-US":{"name":"wrong scope"}}}`,
		`{"version":{"en-US":{"supportUrl":"file:///private/key"}}}`,
		`{"version":{"en-US":{"supportUrl":"https://user@example.com"}}}`,
		`{"version":{"en-US":{"supportUrl":"https://"}}}`,
		`{"version":{"en-US":{"description":"a"},"en-us":{"description":"b"}}}`,
		`{"version":{"../../private":{"description":"a"}}}`,
		`{"version":{"default":{"description":"a"}}}`,
		`{"settings":{"en-US":{"name":"a"}}}`,
		`{"app_info":{"en-US":{"name":"a"}},"app_info":{"en-US":{"name":"b"}}}`,
		`{"app_info":{"en-US":{"name":"` + strings.Repeat("a", 31) + `"}}}`,
		`{"version":{"en-US":{"keywords":"` + strings.Repeat("a", 101) + `"}}}`,
		`{"version":{"en-US":{"description":"` + strings.Repeat("a", maxMetadataJSONBytes) + `"}}}`,
	} {
		if _, err := releaseMetadataFiles("2.4.0", body); !errors.Is(err, errReleaseMetadata) {
			t.Fatal("invalid manifest accepted")
		}
	}
	if _, err := releaseMetadataFiles("../2.4", releaseMetadataFixture); !errors.Is(err, errReleaseMetadata) {
		t.Fatal("invalid version accepted")
	}
}

func TestWriteReleaseMetadata(t *testing.T) {
	home := t.TempDir()
	if err := writeReleaseMetadata(context.Background(), home, "2.4.0", releaseMetadataFixture); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"metadata/app-info/en-US.json",
		"metadata/version/2.4.0/en-US.json",
		"metadata/version/2.4.0/fr-FR.json",
	} {
		info, err := os.Stat(filepath.Join(home, path))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			t.Fatalf("metadata file is not private: %s, %v", path, err)
		}
	}
	if err := writeReleaseMetadata(context.Background(), home, "2.4.0", releaseMetadataFixture); err == nil {
		t.Fatal("existing private metadata file was overwritten")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writeReleaseMetadata(ctx, t.TempDir(), "2.4.0", releaseMetadataFixture); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled preparation not rejected: %v", err)
	}
}

func TestStageReleaseMetadataWorkflow(t *testing.T) {
	r := fakeRunner(t, `[ "$*" = "release stage --app 123 --version 2.4.0 --build-id `+workflowFixtureID+` --metadata-dir metadata --platform IOS --checkpoint-file stage-checkpoint.json --confirm --output json" ] || exit 10
[ ! -e stage-checkpoint.json ] && [ -z "$ASC_READ_ONLY" ] || exit 11
IFS= read -r app < metadata/app-info/en-US.json || :
[ "$app" = '{"name":"Example","subtitle":"Sample subtitle"}' ] || exit 12
IFS= read -r version < metadata/version/2.4.0/en-US.json || :
[ "$version" = '{"description":"Example description","supportUrl":"https://example.com/support"}' ] || exit 13
IFS= read -r locale < metadata/version/2.4.0/fr-FR.json || :
[ "$locale" = '{"whatsNew":"Nouvelle version"}' ] || exit 14
[ ! -e metadata/app-info/default.json ] && [ ! -e metadata/version/2.4.0/default.json ] || exit 15
printf '{"metadataDir":"%s/metadata","status":"ok"}' "$HOME"`, nil)
	ctx := context.Background()
	req := WorkflowRequest{Kind: "stage_release_metadata", TargetID: "123", Version: "2.4.0", BuildID: workflowFixtureID, Platform: "IOS", MetadataJSON: releaseMetadataFixture}
	plan, err := r.PrepareWorkflow(ctx, "local", req)
	if err != nil || plan.Request.MetadataJSON != releaseMetadataFixture || plan.Artifact != nil || len(plan.Reconcile) != 3 {
		t.Fatalf("incorrect metadata release plan: %+v, %v", plan, err)
	}
	if _, err := r.ExecuteWorkflow(ctx, "local", plan, false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("unconfirmed metadata stage accepted: %v", err)
	}
	got, err := r.ExecuteWorkflow(ctx, "local", plan, true)
	if err != nil || string(got) != `{"metadataDir":"[workspace]/metadata","status":"ok"}` {
		t.Fatalf("unexpected stage result: %s, %v", got, err)
	}
	req.SourceVersionID = workflowFixtureID
	if _, err := r.PrepareWorkflow(ctx, "local", req); err == nil {
		t.Fatal("both metadata sources accepted")
	}
	req.Kind = "stage_release"
	if _, err := r.PrepareWorkflow(ctx, "local", req); err == nil {
		t.Fatal("unexpected inline metadata accepted by copy workflow")
	}
}
