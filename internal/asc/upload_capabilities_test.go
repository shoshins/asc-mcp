package asc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRawUploadCapabilityRedaction(t *testing.T) {
	r := fakeRunner(t, `printf '%s' '{"data":{"id":"file-fixture","attributes":{"fileSize":9007199254740993,"uploadOperations":[{"url":"https://example.invalid/upload-fixture","requestHeaders":[{"name":"Authorization","value":"fixture-secret"}]}]}},"included":[{"attributes":{"\u0075ploadOperations":[{"url":"https://example.invalid/nested-fixture"}],"state":"AWAITING_UPLOAD"}}]}'`, nil)
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			req := Request{Operation: Operation{Method: method, Path: "/v1/buildUploadFiles/{id}"}, IDs: []string{"123"}}
			if method == "POST" {
				req.Operation.Path = "/v1/buildUploadFiles"
				req.IDs = nil
			}
			got, err := r.Execute(context.Background(), req, method != "GET")
			if err != nil || !json.Valid(got) {
				t.Fatalf("unexpected result: %s, %v", got, err)
			}
			for _, forbidden := range []string{"uploadOperations", "upload-fixture", "nested-fixture", "fixture-secret", "requestHeaders"} {
				if strings.Contains(string(got), forbidden) {
					t.Fatalf("capability field leaked: %s", forbidden)
				}
			}
			for _, retained := range []string{"file-fixture", "9007199254740993", "AWAITING_UPLOAD"} {
				if !strings.Contains(string(got), retained) {
					t.Fatalf("ordinary resource data lost: %s", retained)
				}
			}
		})
	}
}

func TestRawNonUploadResourceFieldsArePreserved(t *testing.T) {
	input := json.RawMessage(`{ "data": [ {"id":"123","attributes":{"name":"uploadOperations"}} ] }`)
	got, err := redactUploadCapabilities(input, 1024)
	if err != nil || string(got) != `{"data":[{"attributes":{"name":"uploadOperations"},"id":"123"}]}` {
		t.Fatalf("ordinary JSON was changed: %s, %v", got, err)
	}
}

func TestDuplicateParentCannotRetainUploadCapability(t *testing.T) {
	input := json.RawMessage(`{"data":{"uploadOperations":[{"url":"https://example.invalid/duplicate-secret"}]},"data":{"id":"123"}}`)
	got, err := redactUploadCapabilities(input, 1024)
	if err != nil || string(got) != `{"data":{"id":"123"}}` {
		t.Fatalf("duplicate capability field survived: %s, %v", got, err)
	}
}
