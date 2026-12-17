package asc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	exactIDPattern = regexp.MustCompile(`^([0-9]{1,20}|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$`)
	devicePattern  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	versionPattern = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,10}){0,2}$`)
)

type WorkflowRequest struct {
	Kind            string `json:"kind" jsonschema:"screenshot, video_preview, iap_review_screenshot, subscription_review_screenshot, build_upload, stage_release, stage_release_metadata, or submit_review"`
	TargetID        string `json:"target_id" jsonschema:"Exact version localization, IAP, subscription or App Store version ID; numeric app ID for build_upload or release staging"`
	ArtifactID      string `json:"artifact_id,omitempty" jsonschema:"Operator-staged SHA-256.ext artifact ID for media or build upload workflows"`
	DeviceType      string `json:"device_type,omitempty" jsonschema:"Apple device/display enum for screenshot or video_preview"`
	AppID           string `json:"app_id,omitempty" jsonschema:"Numeric app ID for submit_review"`
	BuildID         string `json:"build_id,omitempty" jsonschema:"Existing build ID for release staging or submit_review"`
	Platform        string `json:"platform,omitempty" jsonschema:"IOS, MAC_OS, TV_OS or VISION_OS for build_upload, release staging or submit_review"`
	Version         string `json:"version,omitempty" jsonschema:"Target version string for build_upload or release staging"`
	BuildNumber     string `json:"build_number,omitempty" jsonschema:"Exact CFBundleVersion build number for build_upload"`
	SourceVersionID string `json:"source_version_id,omitempty" jsonschema:"Exact source App Store version UUID from which stage_release copies localization text"`
	MetadataJSON    string `json:"metadata_json,omitempty" jsonschema:"For stage_release_metadata only: JSON object of app_info and version scopes, each mapping canonical locales to explicit nonempty metadata field strings"`
}

type WorkflowRead struct {
	OperationID string   `json:"operation_id"`
	IDs         []string `json:"ids"`
}

type WorkflowPlan struct {
	Request   WorkflowRequest `json:"request"`
	Artifact  *ArtifactInfo   `json:"artifact,omitempty"`
	Effects   []string        `json:"effects"`
	Reconcile []WorkflowRead  `json:"reconcile"`
}

func workflowCommand(req WorkflowRequest, mediaPath string) ([]string, WorkflowPlan, error) {
	plan := WorkflowPlan{Request: req}
	invalid := errors.New("invalid or unsupported workflow parameters")
	if !exactIDPattern.MatchString(req.TargetID) || (req.Kind != "stage_release_metadata" && req.MetadataJSON != "") {
		return nil, plan, invalid
	}

	// Upload only; never use the upstream --dry-run, which creates a remote
	// reservation. Do not skip existing identities or wait for processing.
	if req.Kind == "build_upload" {
		if strings.Contains(req.TargetID, "-") || req.DeviceType != "" || req.AppID != "" || req.BuildID != "" ||
			req.SourceVersionID != "" || !versionPattern.MatchString(req.Version) ||
			!versionPattern.MatchString(req.BuildNumber) || !artifactIDPattern.MatchString(req.ArtifactID) {
			return nil, plan, invalid
		}
		var artifactFlag string
		switch filepath.Ext(req.ArtifactID) {
		case ".ipa":
			artifactFlag = "--ipa"
			if req.Platform != "IOS" && req.Platform != "TV_OS" && req.Platform != "VISION_OS" {
				return nil, plan, invalid
			}
		case ".pkg":
			artifactFlag = "--pkg"
			if req.Platform != "MAC_OS" {
				return nil, plan, invalid
			}
		default:
			return nil, plan, invalid
		}
		plan.Effects = []string{
			"Validate the staged package and target app using the upstream CLI",
			"Reserve the specified app, platform, version and build number, upload the exact staged bytes, and commit the upload",
			"Fail on an existing upload identity rather than reporting an unverified existing package as success",
			"Stop after upload commit; no wait for processing, tester distribution, review submission or release",
		}
		plan.Reconcile = []WorkflowRead{{"GET /v1/apps/{id}/buildUploads", []string{req.TargetID}}, {"GET /v1/apps/{id}/builds", []string{req.TargetID}}}
		return []string{"builds", "upload", "--app", req.TargetID, artifactFlag, mediaPath,
			"--version", req.Version, "--build-number", req.BuildNumber, "--platform", req.Platform,
			"--if-exists", "fail", "--checksum", "--concurrency", "2", "--output", "json"}, plan, nil
	}
	// Release staging is deliberately separate from submission. The metadata
	// variant generates a private canonical tree from explicit locale patches.
	if req.Kind == "stage_release" || req.Kind == "stage_release_metadata" {
		if strings.Contains(req.TargetID, "-") || req.ArtifactID != "" || req.DeviceType != "" || req.AppID != "" || req.BuildNumber != "" ||
			!exactIDPattern.MatchString(req.BuildID) || !versionPattern.MatchString(req.Version) {
			return nil, plan, invalid
		}
		switch req.Platform {
		case "IOS", "MAC_OS", "TV_OS", "VISION_OS":
		default:
			return nil, plan, invalid
		}
		var source []string
		var metadataEffect string
		if req.Kind == "stage_release" {
			if !exactIDPattern.MatchString(req.SourceVersionID) || !strings.Contains(req.SourceVersionID, "-") {
				return nil, plan, invalid
			}
			source = []string{"--copy-metadata-from", req.SourceVersionID}
			metadataEffect = "Copy localization text from the specified source version into existing target locales, potentially overwriting their text"
		} else {
			if req.SourceVersionID != "" {
				return nil, plan, invalid
			}
			if _, err := releaseMetadataFiles(req.Version, req.MetadataJSON); err != nil {
				return nil, plan, err
			}
			source = []string{"--metadata-dir", metadataDirectory}
			metadataEffect = "Create or update the explicitly listed app-info and version localizations, potentially overwriting supplied fields; an app-info locale creation may also create a version localization. No default fallback, field clear or deletion is authorized; fail if the upstream plan requires deletions"
		}
		plan.Effects = []string{
			"Verify the existing build belongs to the selected app and platform",
			"Ensure or create the exact target version",
			metadataEffect,
			"Attach the specified build and run readiness validation; earlier changes may remain if readiness fails",
			"Stop before creating a review submission; no submission or release is authorized",
		}
		plan.Reconcile = []WorkflowRead{
			{"GET /v1/apps/{id}/appStoreVersions", []string{req.TargetID}},
			{"GET /v1/builds/{id}", []string{req.BuildID}},
		}
		if req.Kind == "stage_release_metadata" {
			plan.Reconcile = append(plan.Reconcile, WorkflowRead{"GET /v1/apps/{id}/appInfos", []string{req.TargetID}})
		}
		args := []string{"release", "stage", "--app", req.TargetID, "--version", req.Version, "--build-id", req.BuildID}
		args = append(args, source...)
		return append(args, "--platform", req.Platform, "--checkpoint-file", "stage-checkpoint.json", "--confirm", "--output", "json"), plan, nil
	}
	if req.Version != "" || req.SourceVersionID != "" || req.BuildNumber != "" {
		return nil, plan, invalid
	}
	// No replacement, deletion, fan-out, implicit target or retry flags.
	if req.Kind == "submit_review" {
		if req.ArtifactID != "" || req.DeviceType != "" || !exactIDPattern.MatchString(req.AppID) ||
			strings.Contains(req.AppID, "-") || !exactIDPattern.MatchString(req.BuildID) {
			return nil, plan, invalid
		}
		switch req.Platform {
		case "IOS", "MAC_OS", "TV_OS", "VISION_OS":
		default:
			return nil, plan, invalid
		}
		plan.Effects = []string{"Verify the app, version and build", "Attach the specified existing build if needed", "Create or update the review submission and submit the version for App Review"}
		plan.Reconcile = []WorkflowRead{{"GET /v1/appStoreVersions/{id}", []string{req.TargetID}}, {"GET /v1/apps/{id}/reviewSubmissions", []string{req.AppID}}}
		return []string{"review", "submit", "--app", req.AppID, "--version-id", req.TargetID, "--build-id", req.BuildID, "--platform", req.Platform, "--confirm", "--output", "json"}, plan, nil
	}
	if req.AppID != "" || req.BuildID != "" || req.Platform != "" || !artifactIDPattern.MatchString(req.ArtifactID) {
		return nil, plan, invalid
	}
	ext := filepath.Ext(req.ArtifactID)
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".mp4" {
		return nil, plan, invalid
	}
	isVideo := ext == ".mp4"
	var command []string
	switch req.Kind {
	case "screenshot", "video_preview":
		if !devicePattern.MatchString(req.DeviceType) || isVideo != (req.Kind == "video_preview") {
			return nil, plan, invalid
		}
		resource, group := "appScreenshotSets", "screenshots"
		if isVideo {
			resource, group = "appPreviewSets", "video-previews"
		}
		plan.Effects = []string{"Resolve or create the selected device media set in the specified localization", "Append one staged asset and commit its upload; Apple processing may continue asynchronously"}
		plan.Reconcile = []WorkflowRead{{"GET /v1/appStoreVersionLocalizations/{id}/" + resource, []string{req.TargetID}}}
		command = []string{group, "upload", "--version-localization", req.TargetID, "--path", mediaPath, "--device-type", req.DeviceType, "--no-wait"}
	case "iap_review_screenshot", "subscription_review_screenshot":
		if req.DeviceType != "" || isVideo {
			return nil, plan, invalid
		}
		group, flag, path := "iap", "--iap-id", "/v2/inAppPurchases"
		if req.Kind == "subscription_review_screenshot" {
			group, flag, path = "subscriptions", "--subscription-id", "/v1/subscriptions"
		}
		plan.Effects = []string{"Create a review screenshot for the specified purchase or subscription", "Upload and commit the staged image; do not replace any existing completed screenshot"}
		plan.Reconcile = []WorkflowRead{{"GET " + path + "/{id}/appStoreReviewScreenshot", []string{req.TargetID}}}
		command = []string{group, "review-screenshots", "create", flag, req.TargetID, "--file", mediaPath}
	default:
		return nil, plan, invalid
	}
	return append(command, "--output", "json"), plan, nil
}

// PrepareWorkflow verifies exact targets and artifact bytes without contacting Apple.
func (r *Runner) PrepareWorkflow(ctx context.Context, principal string, req WorkflowRequest) (WorkflowPlan, error) {
	_, plan, err := workflowCommand(req, "")
	if err != nil || req.ArtifactID == "" {
		return plan, err
	}
	ctx, cancel := context.WithTimeout(ctx, r.config.Timeout)
	defer cancel()
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return WorkflowPlan{}, ctx.Err()
	}
	info, err := r.inspectArtifact(ctx, principal, req.ArtifactID, nil)
	if err != nil {
		return WorkflowPlan{}, err
	}
	plan.Artifact = &info
	return plan, nil
}

// ExecuteWorkflow uses only the checked, private snapshot, not a caller path.
func (r *Runner) ExecuteWorkflow(ctx context.Context, principal string, plan WorkflowPlan, confirmed bool) (json.RawMessage, error) {
	if !confirmed {
		return nil, ErrUnconfirmed
	}
	args, _, err := workflowCommand(plan.Request, "")
	if err != nil {
		return nil, err
	}
	if plan.Request.ArtifactID == "" {
		if plan.Artifact != nil {
			return nil, errArtifact
		}
		if plan.Request.Kind == "stage_release" || plan.Request.Kind == "stage_release_metadata" {
			// The stage command may echo the absolute checkpoint path.
			// Use an isolated cwd and redact its path as for media uploads.
			data, err := r.runPrepared(ctx, nil, nil, false, false, func(ctx context.Context, home string) ([]string, error) {
				if plan.Request.Kind == "stage_release_metadata" {
					if err := writeReleaseMetadata(ctx, home, plan.Request.Version, plan.Request.MetadataJSON); err != nil {
						return nil, err
					}
				}
				return args, nil
			})
			if err != nil {
				return nil, err
			}
			data = bytes.TrimSpace(data)
			if len(data) == 0 || !json.Valid(data) {
				return nil, ErrInvalidJSON
			}
			return data, nil
		}
		return r.run(ctx, args, nil, false)
	}
	if plan.Artifact == nil || plan.Artifact.ID != plan.Request.ArtifactID {
		return nil, errArtifact
	}
	prepare := func(ctx context.Context, home string) ([]string, error) {
		expires, err := time.Parse(time.RFC3339Nano, plan.Artifact.ExpiresAt)
		if err != nil || !time.Now().Before(expires) {
			return nil, errArtifact
		}
		path := filepath.Join(home, plan.Artifact.ID)
		dest, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, errArtifact
		}
		info, readErr := r.inspectArtifact(ctx, principal, plan.Artifact.ID, dest)
		closeErr := dest.Close()
		if readErr != nil || closeErr != nil || info != *plan.Artifact {
			return nil, errArtifact
		}
		args, _, err := workflowCommand(plan.Request, path)
		return args, err
	}
	data, err := r.runPrepared(ctx, nil, nil, false, false, prepare)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || !json.Valid(data) {
		return nil, ErrInvalidJSON
	}
	return data, nil
}
