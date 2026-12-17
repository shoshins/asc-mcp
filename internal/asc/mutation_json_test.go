package asc

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUnambiguousMutationJSON(t *testing.T) {
	valid := []string{
		`{}`,
		`{"data":{"id":"123","attributes":{"value":9007199254740993}}}`,
		`{"data":[{"id":"1"},{"id":"2"}],"meta":{"id":"3"}}`,
		`{"data":{"description":"A string with { braces } and \"quotes\""}}`,
		`{"data":{"attributes":{"amount":1e1000},"relationships":{}}}`,
	}
	for _, body := range valid {
		if err := validateMutationBody(body); err != nil {
			t.Errorf("rejected valid body %s: %v", body, err)
		}
	}
	invalid := []string{
		`{"data":{},"data":{}}`,
		`{"data":{"id":"123","id":"456"}}`,
		`{"data":{"attributes":{"name":"one","\u006eame":"two"}}}`,
		`{"data":[{"id":"1","id":"2"}]}`,
		`{"data":[1,2,{"x":1,"x":2}]}`,
		`{"data":{},"\u0064ata":{}}`,
		`{"data":{}} {}`,
		`{"data":}`,
		`{"data":null,}`,
		`null`,
		`[]`,
		`"string"`,
		"{\"data\":\"" + string([]byte{0xff}) + "\"}",
		`{"data":` + strings.Repeat("[", maxMutationJSONDepth) + "null" + strings.Repeat("]", maxMutationJSONDepth) + "}",
	}
	for _, body := range invalid {
		req := Request{Operation: Operation{Method: "PATCH", Path: "/v1/apps/{id}"}, IDs: []string{"123"}, Body: body}
		if _, err := req.Validate(); err == nil {
			t.Errorf("accepted ambiguous or invalid body %q", body)
		}
	}
}

func TestAmbiguousBodyNotDispatched(t *testing.T) {
	r := fakeRunner(t, "exit 99", nil)
	req := Request{
		Operation: Operation{Method: "PATCH", Path: "/v1/apps/{id}"},
		IDs:       []string{"123"},
		Body:      `{"data":{"id":"123","id":"456"}}`,
	}
	if _, err := r.Execute(context.Background(), req, true); !errors.Is(err, ErrNotDispatched) {
		t.Fatalf("invalid body reached the dispatch boundary: %v", err)
	}
}
