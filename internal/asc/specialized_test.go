package asc

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestSpecializedCommands(t *testing.T) {
	for _, item := range []struct {
		path   string
		query  map[string]string
		args   []string
		format string
	}{
		{"/v1/apps/{id}/perfPowerMetrics", map[string]string{"filter[platform]": "IOS", "filter[metricType]": "MEMORY,DISK", "filter[deviceType]": "iPhone15,2"}, []string{"performance", "metrics", "list", "--app", "123", "--platform=IOS", "--metric-type=MEMORY,DISK", "--device-type=iPhone15,2", "--output", "json"}, adapterJSON},
		{"/v1/builds/{id}/perfPowerMetrics", nil, []string{"performance", "metrics", "view", "--build-id", "123", "--output", "json"}, adapterJSON},
		{"/v1/apps/{id}/performanceOverviews", map[string]string{"filter[deviceType]": "iPhone15,2"}, []string{"performance", "overview", "--app", "123", "--device-type=iPhone15,2", "--output", "json"}, adapterJSON},
		{"/v1/diagnosticSignatures/{id}/logs", map[string]string{"limit": "50"}, []string{"performance", "diagnostics", "view", "--id", "123", "--limit=50", "--output", "json"}, adapterJSON},
		{"/v1/subscriptionOfferCodeOneTimeUseCodes/{id}/values", nil, []string{"subscriptions", "offers", "offer-codes", "values", "--batch-id", "123", "--format", "csv"}, adapterCSV},
		{"/v1/inAppPurchaseOfferCodeOneTimeUseCodes/{id}/values", nil, []string{"iap", "offer-codes", "one-time-codes", "values", "--one-time-code-id", "123", "--output", "json"}, adapterJSON},
	} {
		t.Run(item.path, func(t *testing.T) {
			req := Request{Operation: Operation{Method: "GET", Path: item.path}, IDs: []string{"123"}, Query: item.query}
			if _, err := req.Validate(); err != nil {
				t.Fatal(err)
			}
			got, format, err := specializedCommand(req)
			if err != nil || format != item.format || !reflect.DeepEqual(got, item.args) {
				t.Fatalf("got %v (%s), err %v", got, format, err)
			}
			if req.Operation.Adapter() != "specialized_cli" {
				t.Fatal("incorrect adapter classification")
			}
		})
	}
}

func TestSpecializedReadIsolation(t *testing.T) {
	r := fakeRunner(t, `[ "$1" = subscriptions ] && [ "$2" = offers ] && [ "$3" = offer-codes ] && [ "$4" = values ] || exit 10
[ "$5" = --batch-id ] && [ "$6" = 123 ] && [ "$7" = --format ] && [ "$8" = csv ] && [ "$#" = 8 ] || exit 11
[ "$ASC_READ_ONLY" = 1 ] || exit 12
printf 'code\nfixture-a\nfixture-b\n'`, nil)
	req := Request{Operation: Operation{Method: "GET", Path: "/v1/subscriptionOfferCodeOneTimeUseCodes/{id}/values"}, IDs: []string{"123"}}
	got, err := r.Execute(context.Background(), req, false)
	if err != nil || string(got) != `{"codes":["fixture-a","fixture-b"]}` {
		t.Fatalf("unexpected normalized result: %s, %v", got, err)
	}
}

func TestSpecializedValidation(t *testing.T) {
	r := fakeRunner(t, "exit 99", nil)
	op := Operation{Method: "GET", Path: "/v1/diagnosticSignatures/{id}/logs"}
	for _, query := range []map[string]string{
		{"limit": "201"},
		{"limit": "-1"},
		{"limit": "not-a-number"},
		{"output": "/tmp/untrusted"},
	} {
		_, err := r.Execute(context.Background(), Request{Operation: op, IDs: []string{"123"}, Query: query}, false)
		var exit *ExitError
		if err == nil || errors.As(err, &exit) {
			t.Fatalf("invalid query reached CLI: %v", err)
		}
	}
	req := Request{Operation: Operation{Method: "GET", Path: "/v1/salesReports"}}
	_, err := r.Execute(context.Background(), req, false)
	var exit *ExitError
	if err == nil || errors.As(err, &exit) {
		t.Fatalf("unimplemented report reached CLI: %v", err)
	}
	if req.Operation.Adapter() != "pending" {
		t.Fatal("unimplemented report incorrectly classified")
	}
}

func TestNormalizeCodesCSV(t *testing.T) {
	for _, data := range []string{"", "wrong\ncode\n", "code\na,b\n", "code\n\"unterminated\n"} {
		if _, err := normalizeCodesCSV([]byte(data), 100); err == nil {
			t.Fatal("malformed CSV accepted")
		}
	}
	if _, err := normalizeCodesCSV([]byte("code\na\nb\n"), 10); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("normalized output limit not enforced: %v", err)
	}
}
