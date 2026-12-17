package asc

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The test executable also implements the internal worker entry point. Only
// the test build accepts a fixture digest; the production worker is pinned.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == ReportWorkerArgument {
		data, err := os.ReadFile(os.Getenv("ASC_MCP_REPORT_CLI"))
		if err != nil {
			os.Exit(1)
		}
		hash := sha256.Sum256(data)
		if err := runReportWorker(hex.EncodeToString(hash[:])); err != nil {
			fmt.Fprintln(os.Stderr, "fixture report worker failed")
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func salesReportRequest() Request {
	return Request{
		Operation: Operation{Method: "GET", Path: "/v1/salesReports"},
		Query: map[string]string{
			"filter[vendorNumber]":  "12345678",
			"filter[reportType]":    "SALES",
			"filter[reportSubType]": "SUMMARY",
			"filter[frequency]":     "DAILY",
			"filter[reportDate]":    "2026-01-20",
			"filter[version]":       "1_0",
		},
	}
}

func TestReportCommand(t *testing.T) {
	sales := salesReportRequest()
	finance := Request{
		Operation: Operation{Method: "GET", Path: "/v1/financeReports"},
		Query: map[string]string{
			"filter[vendorNumber]": "12345678",
			"filter[reportType]":   "FINANCIAL",
			"filter[regionCode]":   "ZZ",
			"filter[reportDate]":   "2026-01",
		},
	}
	for _, test := range []struct {
		req  Request
		want []string
	}{
		{sales, []string{"analytics", "sales", "--vendor=12345678", "--type=SALES", "--subtype=SUMMARY", "--frequency=DAILY", "--date=2026-01-20", "--version=1_0", "--output", reportFilename, "--output-format", "json"}},
		{finance, []string{"finance", "reports", "--vendor=12345678", "--report-type=FINANCIAL", "--region=ZZ", "--date=2026-01", "--output", reportFilename, "--output-format", "json"}},
	} {
		got, err := reportCommand(test.req)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("unexpected arguments: %v, %v", got, err)
		}
	}
	sales.Query["output"] = "/tmp/untrusted"
	if _, err := reportCommand(sales); err == nil {
		t.Fatal("client-controlled output accepted")
	}
	delete(sales.Query, "output")
	delete(sales.Query, "filter[vendorNumber]")
	if _, err := reportCommand(sales); err == nil {
		t.Fatal("missing required filter accepted")
	}
}

func TestReportWorker(t *testing.T) {
	r := fakeRunner(t, `[ "$ASC_READ_ONLY" = 1 ] && [ -z "$ASC_MCP_REPORT_CLI" ] || exit 10
[ "$1" = analytics ] && [ "$2" = sales ] && [ "$3" = --vendor=12345678 ] || exit 11
[ "${9}" = --output ] && [ "${10}" = report.tsv.gz ] && [ "${11}" = --output-format ] && [ "${12}" = json ] || exit 12
umask 077
printf 'SKU\tUnits\nfixture\t2\n' | /usr/bin/gzip -c > report.tsv.gz || exit 13
printf '{"available":true}'`, nil)
	got, err := r.Execute(context.Background(), salesReportRequest(), false)
	var result struct {
		Format string `json:"format"`
		Text   string `json:"text"`
	}
	if err != nil || json.Unmarshal(got, &result) != nil || result.Format != "tsv" || result.Text != "SKU\tUnits\nfixture\t2\n" {
		t.Fatalf("unexpected report: %s, %v", got, err)
	}
}

func TestReportWorkerFileLimit(t *testing.T) {
	r := fakeRunner(t, `umask 077
/bin/dd if=/dev/zero of=report.tsv.gz bs=1048576 count=9 2>/dev/null || exit 42
exit 99`, nil)
	_, err := r.Execute(context.Background(), salesReportRequest(), false)
	var exit *ExitError
	if !errors.As(err, &exit) || (exit.Code != 42 && exit.Code != -1 && exit.Code != 153) {
		t.Fatalf("worker file limit not enforced: %v", err)
	}
}

func TestNormalizeReport(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, reportFilename)
	writeGzip := func(data string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		writer := gzip.NewWriter(f)
		if _, err := writer.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	writeGzip(strings.Repeat("a", 1024))
	if _, err := normalizeReport(home, 128); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("gzip expansion not bounded: %v", err)
	}
	writeGzip(strings.Repeat("\n", 50))
	if _, err := normalizeReport(home, 100); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("JSON expansion not bounded: %v", err)
	}
	writeGzip("\xff")
	if _, err := normalizeReport(home, 128); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
	if err := os.Truncate(path, maxCompressedReport+1); err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeReport(home, 128); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("compressed size not bounded: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", path); err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeReport(home, 128); err == nil {
		t.Fatal("symlink accepted")
	}
}
