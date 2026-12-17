# Typed workflows (development preview)

These workflows delegate to the reviewed ASC CLI 7.19.2. They require the configured team API key to have the corresponding App Store Connect permissions. They are implemented for Linux and macOS with offline fixtures; real Apple integration has not been verified.

| Kind | Exact target | CLI action |
| --- | --- | --- |
| screenshot | App Store version localization ID and device type | `screenshots upload --no-wait` |
| video_preview | App Store version localization ID and device type | `video-previews upload --no-wait` |
| iap_review_screenshot | In-app purchase ID | `iap review-screenshots create` |
| subscription_review_screenshot | Subscription ID | `subscriptions review-screenshots create` |
| build_upload | Numeric app ID, staged IPA/PKG digest, version, build number and platform | `builds upload --if-exists fail --checksum` |
| stage_release | Numeric app ID, target version string, existing build ID, source version UUID and platform | `release stage --copy-metadata-from ... --confirm` |
| submit_review | App, version and existing build IDs and platform | `review submit --confirm` |

Media uploads append or create one asset; they do not accept replacement, deletion, fan-out, resume or arbitrary file arguments. App Store review submission attaches the selected existing build if necessary and submits the version; it does not expose automatic cancellation or replacement in review. Release staging ensures or creates the specified version, copies localization text from the exact source version into existing target locales (potentially overwriting existing text), attaches the existing build and runs readiness checks. It stops before review submission. Its checkpoint exists only inside the private invocation workspace and is not available for resume; a failure may leave earlier mutations applied. Inspect the returned app-version and build reads before preparing another write. Only numeric/UUID resource IDs are accepted in these workflows. The upstream CLI/Apple validate the detailed device, media and version requirements.

## Operator staging

Artifact staging is opt-in. Set `ASC_ARTIFACT_DIR` to an absolute, private operator-managed directory, owned by the server UID and inaccessible to other users. Mount it read-only in the container, separate from credentials. Run `artifact_namespace` to determine the caller partition (local for stdio, a subject/client-bound opaque ID for HTTP). Create the partition with mode 0700 and the media file with mode 0600 or 0400.

Use the lowercase SHA-256 of the exact file bytes followed by its extension as the filename (for example, SHA256.png). Pass only that identifier as `artifact_id`. The server never accepts a filesystem path or a network URL. Supported signatures are PNG, JPEG (jpg/jpeg), MP4, ZIP-based IPA and XAR-based PKG. Image limit: 20 MiB; MP4 limit: 256 MiB; build package limit: 4 GiB. This is a signature and digest check, not full decoding, package metadata verification or signature verification. The pinned CLI and Apple validate the package and app requirements during execution; the operator must provide the exact package version, build number and platform. The file expires 24 hours after its modification time. Do not change files after staging; the server verifies the digest at preview and again during execution, copies the exact validated bytes to the private per-invocation directory, and cleans up that copy. The operator is responsible for removing expired staged sources.

The standard container has a 64 MiB temporary filesystem, which is insufficient for large media or build packages. Mount a private, disk-backed scratch volume with a hard quota and set `TMPDIR` to that location; allocate space for up to two concurrent snapshots. The default 45-second operation deadline includes hashing, transfer and commit; `ASC_MCP_EXECUTION_TIMEOUT` may be increased to at most 30 minutes by the operator. The HTTP listener uses a corresponding write timeout, but proxy or client deadlines may be shorter. Long-running durable background execution is not yet implemented; use a trusted stdio client for larger transfers until real remote client timing is verified. A disconnect or timeout does not establish that Apple rejected the upload. This preview has no HTTP file-ingestion or arbitrary file retrieval endpoint.

## Confirmation

Call `prepare_workflow` with a supported kind and its parameters. It only validates the local plan and artifact; it does not contact Apple or guarantee remote readiness. Present the exact targets, digest, and ordered effects to the user. Only after explicit human approval, call `execute_workflow` with its five-minute, single-use token. The OAuth subject and client must match, and both write operations require the write scope. The token is not proof of human approval.

A successful CLI response is not proof of completed Apple processing. An unknown outcome requires the returned catalog reads to verify current state. Never automatically retry, including after a timeout.

## Build upload

Prebuilt IPA/PKG upload uses the pinned upstream `builds upload` without `--wait`, rather than `publish testflight --upload-only`, which also waits for Apple to expose a build ID. It explicitly fails on an existing upload identity, uses bounded transfer concurrency and requests checksum verification when Apple provides checksums. It does not request sensitive upload URLs or header values. The preview is local: never use upstream `builds upload --dry-run` for a preview because in 7.19.2 it reserves a real remote upload. Use the app build-upload and build-list reconciliation reads with the approved version, build number and platform to determine status; do not automatically retry. Large-transfer behavior, real remote client deadlines and durable background status recovery remain unverified.

## Remaining scope

Full App Store publishing, release staging from a metadata directory, durable checkpoint recovery, asset-library formats, destructive media replacement and local Xcode/xtool build/signing require separate artifact, toolchain and confirmation policies. They are not exposed by the typed tools in this increment.
