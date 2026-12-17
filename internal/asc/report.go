package asc

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	// ReportWorkerArgument selects the internal, resource-limited subprocess.
	ReportWorkerArgument = "--internal-report-worker"
	reportFilename       = "report.tsv.gz"
	maxCompressedReport  = 8 << 20
	maxWorkerInput       = 64 << 10
)

type reportFilter struct {
	query    string
	flag     string
	required bool
}

func isReport(op Operation) bool {
	return op.Method == "GET" && (op.Path == "/v1/salesReports" || op.Path == "/v1/financeReports")
}

// reportCommand admits only the documented API report filters. The output
// path is fixed and relative to the isolated, private CLI working directory.
func reportCommand(req Request) ([]string, error) {
	if _, err := req.Validate(); err != nil || !isReport(req.Operation) {
		return nil, errors.New("invalid report request")
	}
	var args []string
	var filters []reportFilter
	switch req.Operation.Path {
	case "/v1/salesReports":
		args = []string{"analytics", "sales"}
		filters = []reportFilter{
			{"filter[vendorNumber]", "--vendor", true},
			{"filter[reportType]", "--type", true},
			{"filter[reportSubType]", "--subtype", true},
			{"filter[frequency]", "--frequency", true},
			{"filter[reportDate]", "--date", false},
			{"filter[version]", "--version", false},
		}
	case "/v1/financeReports":
		args = []string{"finance", "reports"}
		filters = []reportFilter{
			{"filter[vendorNumber]", "--vendor", true},
			{"filter[reportType]", "--report-type", true},
			{"filter[regionCode]", "--region", true},
			{"filter[reportDate]", "--date", true},
		}
	}
	matched := 0
	for _, filter := range filters {
		value, ok := req.Query[filter.query]
		if !ok {
			if filter.required {
				return nil, errors.New("required report filter is missing: " + filter.query)
			}
			continue
		}
		matched++
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("empty report filter")
		}
		args = append(args, filter.flag+"="+value)
	}
	if matched != len(req.Query) {
		return nil, errors.New("unsupported report filter")
	}
	// The upstream CLI validates filter values and their combinations. Never
	// request upstream decompression: it would bypass the response size bound.
	return append(args, "--output", reportFilename, "--output-format", "json"), nil
}

func (r *Runner) executeReport(ctx context.Context, req Request) (json.RawMessage, error) {
	if _, err := reportCommand(req); err != nil {
		return nil, err
	}
	body, err := json.Marshal(req)
	if err != nil || len(body) > maxWorkerInput {
		return nil, errors.New("invalid report worker input")
	}
	return r.runInWorkspace(ctx, nil, body, true, true)
}

// RunReportWorker is invoked only by the server's internal subprocess entry
// point. It verifies the pinned executable and replaces itself with the CLI
// after applying a hard file-size limit. The parent process is not affected.
func RunReportWorker() error {
	digest, ok := releaseDigests[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return errors.New("unsupported report worker platform")
	}
	return runReportWorker(digest)
}

func runReportWorker(digest string) error {
	input, err := io.ReadAll(io.LimitReader(os.Stdin, maxWorkerInput+1))
	if err != nil || len(input) > maxWorkerInput {
		return errors.New("invalid report worker input")
	}
	var req Request
	if json.Unmarshal(input, &req) != nil {
		return errors.New("invalid report worker request")
	}
	args, err := reportCommand(req)
	if err != nil {
		return err
	}
	executable := os.Getenv("ASC_MCP_REPORT_CLI")
	if !filepath.IsAbs(executable) || os.Getenv("ASC_READ_ONLY") != "1" {
		return errors.New("invalid report worker configuration")
	}
	if err := verifyExecutable(executable, digest); err != nil {
		return err
	}
	var current unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_FSIZE, &current) != nil {
		return errors.New("could not determine report size limit")
	}
	limit := min(uint64(maxCompressedReport), current.Cur, current.Max)
	if unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: limit, Max: limit}) != nil {
		return errors.New("could not enforce report size limit")
	}
	if err := os.Unsetenv("ASC_MCP_REPORT_CLI"); err != nil {
		return errors.New("could not isolate report worker")
	}
	if err := unix.Exec(executable, append([]string{executable}, args...), os.Environ()); err != nil {
		return errors.New("could not execute report CLI")
	}
	return nil
}

// normalizeReport reads the private compressed artifact and returns bounded
// UTF-8 TSV inside JSON. No path or content is written to logs.
func normalizeReport(home string, limit int) (json.RawMessage, error) {
	path := filepath.Join(home, reportFilename)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("missing or invalid report artifact")
	}
	if info.Size() > maxCompressedReport {
		return nil, ErrOutputLimit
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not read report artifact")
	}
	defer file.Close()
	reader, err := gzip.NewReader(io.LimitReader(file, maxCompressedReport+1))
	if err != nil {
		return nil, errors.New("invalid compressed report")
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if len(data) > limit {
		return nil, ErrOutputLimit
	}
	if err != nil || len(data) == 0 || !utf8.Valid(data) {
		return nil, errors.New("invalid report data")
	}
	result, err := json.Marshal(struct {
		Format string `json:"format"`
		Text   string `json:"text"`
	}{Format: "tsv", Text: string(data)})
	if err != nil || len(result) > limit {
		return nil, ErrOutputLimit
	}
	return result, nil
}
