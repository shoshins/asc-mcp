package asc

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxMetadataJSONBytes = 256 << 10
	metadataDirectory    = "metadata"
)

var errReleaseMetadata = errors.New("invalid release metadata manifest")

// Canonical locale codes from the reviewed CLI's metadata-compatible catalog.
// Aliases, case variants and default fallback are deliberately not accepted.
var metadataLocales = []string{
	"ar-SA", "bn-BD", "ca", "cs", "da", "de-DE", "el", "en-AU", "en-CA", "en-GB", "en-US",
	"es-ES", "es-MX", "fi", "fr-CA", "fr-FR", "gu-IN", "he", "hi", "hr", "hu", "id", "it",
	"ja", "kn-IN", "ko", "ml-IN", "mr-IN", "ms", "nl-NL", "no", "or-IN", "pa-IN", "pl",
	"pt-BR", "pt-PT", "ro", "ru", "sk", "sl-SI", "sv", "ta-IN", "te-IN", "th", "tr", "uk",
	"ur-PK", "vi", "zh-Hans", "zh-Hant",
}

// A zero limit means the manifest-level byte bound applies. URL values are
// only stored as metadata; this adapter does not retrieve them.
var metadataFields = map[string]map[string]int{
	"app_info": {
		"name": 30, "subtitle": 30, "privacyPolicyUrl": 0,
		"privacyChoicesUrl": 0, "privacyPolicyText": 0,
	},
	"version": {
		"description": 4000, "keywords": 100, "marketingUrl": 0,
		"promotionalText": 170, "supportUrl": 0, "whatsNew": 4000,
	},
}

type metadataFile struct {
	path string
	data json.RawMessage
}

// releaseMetadataFiles converts a bounded, explicit locale manifest into the
// pinned CLI's canonical metadata tree. No caller-provided path, archive,
// default locale, clear operation or deletion directive is accepted.
func releaseMetadataFiles(version, manifest string) ([]metadataFile, error) {
	if !versionPattern.MatchString(version) || len(manifest) == 0 || len(manifest) > maxMetadataJSONBytes ||
		validateMutationBody(manifest) != nil {
		return nil, errReleaseMetadata
	}
	var document map[string]map[string]json.RawMessage
	if err := json.Unmarshal([]byte(manifest), &document); err != nil || len(document) == 0 {
		return nil, errReleaseMetadata
	}
	var files []metadataFile
	for scope, locales := range document {
		allowed, ok := metadataFields[scope]
		if !ok || len(locales) == 0 || len(locales) > len(metadataLocales) {
			return nil, errReleaseMetadata
		}
		for locale, raw := range locales {
			if !slices.Contains(metadataLocales, locale) {
				return nil, errReleaseMetadata
			}
			var fields map[string]string
			if err := json.Unmarshal(raw, &fields); err != nil || len(fields) == 0 {
				return nil, errReleaseMetadata
			}
			for field, value := range fields {
				limit, ok := allowed[field]
				// Empty and null values are not admitted. Require the exact
				// trimmed value because the upstream CLI trims text fields.
				if !ok || value == "" || value != strings.TrimSpace(value) ||
					strings.ContainsRune(value, 0) || (limit > 0 && utf8.RuneCountInString(value) > limit) {
					return nil, errReleaseMetadata
				}
				if strings.HasSuffix(field, "Url") {
					u, err := url.Parse(value)
					if err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
						u.Hostname() == "" || u.User != nil || strings.ContainsAny(value, " \t\r\n") {
						return nil, errReleaseMetadata
					}
				}
			}
			path := filepath.Join(metadataDirectory, "app-info", locale+".json")
			if scope == "version" {
				path = filepath.Join(metadataDirectory, "version", version, locale+".json")
			}
			files = append(files, metadataFile{path: path, data: raw})
		}
	}
	slices.SortFunc(files, func(a, b metadataFile) int { return strings.Compare(a.path, b.path) })
	return files, nil
}

// writeReleaseMetadata runs only within the private per-invocation workspace,
// after approval. Files are generated from the exact validated manifest.
func writeReleaseMetadata(ctx context.Context, home, version, manifest string) error {
	files, err := releaseMetadataFiles(version, manifest)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(home, file.path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return errors.New("could not create private release metadata directory")
		}
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return errors.New("could not create private release metadata file")
		}
		_, writeErr := out.Write(file.data)
		closeErr := out.Close()
		if writeErr != nil || closeErr != nil {
			return errors.New("could not write private release metadata file")
		}
	}
	return nil
}
