package asc

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

type filterMapping struct {
	query string
	flag  string
}

const (
	adapterJSON = "json"
	adapterCSV  = "csv"
)

// specializedCommand maps the documented API query names to fixed, reviewed
// CLI flags. It never accepts a command, executable, output path or raw flag.
func specializedCommand(req Request) ([]string, string, error) {
	if req.Operation.Method != "GET" || req.Operation.SupportsJSON() || len(req.IDs) != 1 {
		return nil, "", errors.New("specialized operation is unavailable")
	}
	id := req.IDs[0]
	format := adapterJSON
	var args []string
	var filters []filterMapping
	switch req.Operation.Path {
	case "/v1/apps/{id}/perfPowerMetrics":
		args = []string{"performance", "metrics", "list", "--app", id}
		filters = metricFilters()
	case "/v1/builds/{id}/perfPowerMetrics":
		args = []string{"performance", "metrics", "view", "--build-id", id}
		filters = metricFilters()
	case "/v1/apps/{id}/performanceOverviews":
		args = []string{"performance", "overview", "--app", id}
		filters = append(filters, filterMapping{"filter[deviceType]", "--device-type"})
	case "/v1/diagnosticSignatures/{id}/logs":
		args = []string{"performance", "diagnostics", "view", "--id", id}
		filters = append(filters, filterMapping{"limit", "--limit"})
	case "/v1/subscriptionOfferCodeOneTimeUseCodes/{id}/values":
		args = []string{"subscriptions", "offers", "offer-codes", "values", "--batch-id", id, "--format", "csv"}
		format = adapterCSV
	case "/v1/inAppPurchaseOfferCodeOneTimeUseCodes/{id}/values":
		args = []string{"iap", "offer-codes", "one-time-codes", "values", "--one-time-code-id", id}
	default:
		return nil, "", errors.New("specialized operation is unavailable")
	}
	matched := 0
	for _, entry := range filters {
		value, ok := req.Query[entry.query]
		if !ok {
			continue
		}
		matched++
		if strings.TrimSpace(value) == "" {
			return nil, "", errors.New("empty specialized query parameter")
		}
		if entry.query == "limit" {
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 200 {
				return nil, "", errors.New("limit must be between 1 and 200")
			}
		}
		// Assignment form makes a value starting with '-' unambiguously a
		// value, not a new option. The upstream CLI validates enum values.
		args = append(args, entry.flag+"="+value)
	}
	if matched != len(req.Query) {
		return nil, "", errors.New("unsupported query parameter for specialized operation")
	}
	if format == adapterJSON {
		args = append(args, "--output", "json")
	}
	return args, format, nil
}

func metricFilters() []filterMapping {
	return []filterMapping{
		{"filter[platform]", "--platform"},
		{"filter[metricType]", "--metric-type"},
		{"filter[deviceType]", "--device-type"},
	}
}

func (r *Runner) executeSpecialized(ctx context.Context, req Request) (json.RawMessage, error) {
	args, format, err := specializedCommand(req)
	if err != nil {
		return nil, err
	}
	if format == adapterJSON {
		return r.run(ctx, args, nil, true)
	}
	data, err := r.runBytes(ctx, args, nil, true)
	if err != nil {
		return nil, err
	}
	return normalizeCodesCSV(data, r.config.MaxOutputBytes)
}

// normalizeCodesCSV converts the upstream one-column CSV to a JSON object
// without persisting redeemable codes in a file or returning parser errors.
func normalizeCodesCSV(data []byte, limit int) (json.RawMessage, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = 1
	header, err := reader.Read()
	if err != nil || len(header) != 1 || header[0] != "code" {
		return nil, errors.New("invalid offer-code CSV header")
	}
	codes := make([]string, 0)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(record) != 1 || strings.TrimSpace(record[0]) == "" {
			return nil, errors.New("invalid offer-code CSV row")
		}
		codes = append(codes, record[0])
	}
	result, err := json.Marshal(struct {
		Codes []string `json:"codes"`
	}{Codes: codes})
	if err != nil {
		return nil, errors.New("could not normalize offer-code output")
	}
	if len(result) > limit {
		return nil, ErrOutputLimit
	}
	return result, nil
}
