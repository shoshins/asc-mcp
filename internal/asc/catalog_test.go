package asc

import (
	"context"
	"errors"
	"testing"
)

func TestCatalogAndExactSchema(t *testing.T) {
	r := fakeRunner(t, `[ "$1" = schema ] || exit 10
case "$2" in
--list) printf '[{"method":"GET","path":"/v1/apps"}]' ;;
"GET /v1/apps") printf '[{"method":"GET","path":"/v1/apps","parameters":[]}]' ;;
*) exit 11 ;;
esac`, nil)
	ops, err := r.ListOperations(context.Background())
	if err != nil || len(ops) != 1 || ops[0].ID() != "GET /v1/apps" {
		t.Fatalf("invalid catalog: %v, %v", ops, err)
	}
	if _, err := r.DescribeOperation(context.Background(), ops[0]); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalRequest(t *testing.T) {
	req := Request{Operation: Operation{Method: "GET", Path: "/v1/apps/{id}/builds"}, IDs: []string{"123"}, Query: map[string]string{"filter[app]": "a&b", "limit": "42"}}
	got, err := req.Validate()
	if err != nil || got != "/v1/apps/123/builds?filter%5Bapp%5D=a%26b&limit=42" {
		t.Fatalf("invalid path: %s, %v", got, err)
	}
	for _, id := range []string{"..", ".", "../x", "abc/def", "abc?x", "%2F", "--confirm\n"} {
		req.IDs = []string{id}
		if _, err := req.Validate(); err == nil {
			t.Fatalf("accepted invalid ID %q", id)
		}
	}
}

func TestMutationConfirmationAndBody(t *testing.T) {
	r := fakeRunner(t, `[ "$1" = api ] && [ "$2" = PATCH ] && [ "$3" = /v1/apps/123 ] || exit 10
[ "$4" = --confirm ] && [ "$5" = --body-file ] && [ "$6" = - ] && [ "$#" = 6 ] || exit 11
[ -z "$ASC_READ_ONLY" ] || exit 12
IFS= read -r body || :
[ "$body" = '{"data":{"type":"apps","id":"123"}}' ] || exit 13
printf '%s' "$body"`, nil)
	req := Request{Operation: Operation{Method: "PATCH", Path: "/v1/apps/{id}"}, IDs: []string{"123"}, Body: `{"data":{"type":"apps","id":"123"}}`}
	if _, err := r.Execute(context.Background(), req, false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := r.Execute(context.Background(), req, true)
	if err != nil || string(got) != `{"data":{"id":"123","type":"apps"}}` {
		t.Fatalf("unexpected response: %s, %v", got, err)
	}
}

func TestInvalidRequestEnvelopes(t *testing.T) {
	for _, req := range []Request{
		{Operation: Operation{Method: "PUT", Path: "/v1/apps"}},
		{Operation: Operation{Method: "GET", Path: "https://example.com/v1/apps"}},
		{Operation: Operation{Method: "GET", Path: "/v1/apps?limit=2"}},
		{Operation: Operation{Method: "GET", Path: "/v1/apps"}, Body: "{}"},
		{Operation: Operation{Method: "POST", Path: "/v1/apps"}, Body: "[]"},
		{Operation: Operation{Method: "POST", Path: "/v1/apps"}, Body: "null"},
		{Operation: Operation{Method: "GET", Path: "/v1/apps"}, Query: map[string]string{"--confirm": "true"}},
	} {
		if _, err := req.Validate(); err == nil {
			t.Fatalf("accepted invalid request: %#v", req)
		}
	}
}
