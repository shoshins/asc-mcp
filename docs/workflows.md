# Typed workflows (development preview)

These workflows delegate to the reviewed ASC CLI 7.19.2. They require the configured team API key to have the corresponding App Store Connect permissions. They are implemented for Linux and macOS with offline fixtures; real Apple integration has not been verified.

| Kind | Exact target | CLI action |
| --- | --- | --- |
| screenshot | App Store version localization ID and device type | `screenshots upload --no-wait` |
| video_preview | App Store version localization ID and device type | `video-previews upload --no-wait` |
| iap_review_screenshot | In-app purchase ID | `iap review-screenshots create` |
| subscription_review_screenshot | Subscription ID | `subscriptions review-screenshots create` |
| stage_release | Numeric app ID, target version string, existing build ID, source version UUID and platform | `release stage --copy-metadata-from ... --confirm` |
| submit_review | App, version and existing build IDs and platform | `review submit --confirm` |

Media uploads append or create one asset; they do not accept replacement, deletion, fan-out, resume or arbitrary file arguments. App Store review submission attaches the selected existing build if necessary and submits the version; it does not expose automatic cancellation or replacement in review. Release staging ensures or creates the specified version, copies localization text from the exact source version into existing target locales (potentially overwriting existing text), attaches the existing build and runs readiness checks. It stops before review submission. Its checkpoint exists only inside the private invocation workspace and is not available for resume; a failure may leave earlier mutations applied. Inspect the returned app-version and build reads before preparing another write. Only numeric/UUID resource IDs are accepted in these workflows. The upstream CLI/Apple validate the detailed device, media and version requirements.

## Operator staging

Media staging is opt-in. Set `ASC_ARTIFACT_DIR` to an absolute, private operator-managed directory, owned by the server UID and inaccessible to other users. Mount it read-only in the container, separate from credentials. Run `artifact_namespace` to determine the caller partition (local for stdio, a subject/client-bound opaque ID for HTTP). Create the partition with mode 0700 and the media file with mode 0600 or 0400.

Use the lowercase SHA-256 of the exact file bytes followed by its extension as the filename (for example, SHA256.png). Pass only that identifier as `artifact_id`. The server never accepts a filesystem path or a network URL. Supported media signatures are PNG, JPEG (jpg/jpeg) and MP4. Image limit: 20 MiB; MP4 limit: 256 MiB. The signature check is not full media decoding; Apple or the CLI may reject a file with the correct signature. The file expires 24 hours after its modification time. Do not change files after staging; the server verifies the digest at preview and again during execution, copies the exact validated bytes to the private per-invocation directory, and cleans up that copy. The operator is responsible for removing expired staged sources.

The standard container has a 64 MiB temporary filesystem; allocate sufficient bounded scratch space for larger media uploads and concurrent calls before enabling them. The normal 45-second operation deadline remains in effect. Larger/slower transfers may fail and require reconciliation. This preview has no HTTP file-ingestion or arbitrary file retrieval endpoint.

## Confirmation

Call `prepare_workflow` with a supported kind and its parameters. It only validates the local plan and artifact; it does not contact Apple or guarantee remote readiness. Present the exact targets, digest, and ordered effects to the user. Only after explicit human approval, call `execute_workflow` with its five-minute, single-use token. The OAuth subject and client must match, and both write operations require the write scope. The token is not proof of human approval.

A successful CLI response is not proof of completed Apple processing. An unknown outcome requires the returned catalog reads to verify current state. Never automatically retry, including after a timeout.

## Remaining scope

Prebuilt IPA/PKG upload should use the pinned upstream `builds upload` without `--wait`, rather than `publish testflight --upload-only`, which also waits for Apple to expose a build ID. Never use `builds upload --dry-run` for a preview: in 7.19.2 that flag reserves a real remote upload. Large build artifacts, configurable transfer deadlines, private disk budgets and reliable upload reconciliation remain pending. Full App Store publishing, release staging from a metadata directory, durable checkpoint recovery, asset-library formats, destructive media replacement and local Xcode/xtool build/signing require separate artifact, toolchain and confirmation policies. They are not exposed by the typed tools in this increment.
