package asc

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

const maxBodyBytes = 256 << 10

var (
	segmentPattern = regexp.MustCompile("^[A-Za-z0-9_~.-]{1,256}$")
	queryPattern   = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]*(\\[[A-Za-z0-9_]+\\])?$")
)

// Operation identifies an endpoint in the pinned CLI's schema.
type Operation struct {
	Method         string `json:"method"`
	Path           string `json:"path"`
	ResponseSchema string `json:"responseSchema,omitempty"`
}

func (o Operation) ID() string { return o.Method + " " + o.Path }

// SupportsJSON identifies operations supported by asc api in the pinned
// release. These eight GET endpoints require specialized CLI commands.
func (o Operation) SupportsJSON() bool {
	if o.Method != "GET" {
		return true
	}
	switch o.Path {
	case "/v1/salesReports", "/v1/financeReports",
		"/v1/subscriptionOfferCodeOneTimeUseCodes/{id}/values",
		"/v1/inAppPurchaseOfferCodeOneTimeUseCodes/{id}/values",
		"/v1/apps/{id}/perfPowerMetrics", "/v1/builds/{id}/perfPowerMetrics",
		"/v1/diagnosticSignatures/{id}/logs", "/v1/apps/{id}/performanceOverviews":
		return false
	default:
		return true
	}
}

// Adapter reports how the MCP server executes an operation.
func (o Operation) Adapter() string {
	if o.SupportsJSON() {
		return "json_api"
	}
	return "specialized_cli"
}

func isMethod(method string) bool {
	switch method {
	case "GET", "POST", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

// Request contains structured API input, never CLI arguments.
type Request struct {
	Operation Operation
	IDs       []string
	Query     map[string]string
	Body      string
}

// ListOperations reads the compact, local schema index.
func (r *Runner) ListOperations(ctx context.Context) ([]Operation, error) {
	data, err := r.run(ctx, []string{"schema", "--list"}, nil, true)
	if err != nil {
		return nil, err
	}
	var ops []Operation
	if err := json.Unmarshal(data, &ops); err != nil || len(ops) == 0 {
		return nil, errors.New("invalid or empty CLI operation catalog")
	}
	return ops, nil
}

// DescribeOperation returns the exact endpoint's query and request schema.
func (r *Runner) DescribeOperation(ctx context.Context, o Operation) (json.RawMessage, error) {
	if !isMethod(o.Method) || !validTemplate(o.Path) {
		return nil, errors.New("invalid operation")
	}
	return r.run(ctx, []string{"schema", o.ID()}, nil, true)
}

func validSegment(s string) bool {
	return segmentPattern.MatchString(s) && s != "." && s != ".."
}

func validTemplate(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) < 3 || parts[0] != "" ||
		(parts[1] != "v1" && parts[1] != "v2" && parts[1] != "v3") {
		return false
	}
	for _, p := range parts[2:] {
		if p != "{id}" && !validSegment(p) {
			return false
		}
	}
	return true
}

// Validate builds a canonical URL path and checks the request envelope.
// The pinned CLI additionally validates exact query names, enum values,
// request attributes and relationships against its embedded schema.
func (req Request) Validate() (string, error) {
	o := req.Operation
	if !isMethod(o.Method) || !validTemplate(o.Path) {
		return "", errors.New("invalid operation")
	}
	if len(req.IDs) != strings.Count(o.Path, "{id}") {
		return "", errors.New("incorrect number of path identifiers")
	}
	path := o.Path
	for _, id := range req.IDs {
		if !validSegment(id) {
			return "", errors.New("invalid path identifier")
		}
		path = strings.Replace(path, "{id}", id, 1)
	}
	if len(req.Query) > 50 {
		return "", errors.New("too many query parameters")
	}
	values := url.Values{}
	for k, v := range req.Query {
		if !queryPattern.MatchString(k) || len(k) > 128 || len(v) > 4096 || strings.ContainsAny(v, "\x00\r\n") {
			return "", errors.New("invalid query parameter")
		}
		values.Set(k, v)
	}
	if q := values.Encode(); q != "" {
		if len(q) > 8192 {
			return "", errors.New("query exceeds size limit")
		}
		path += "?" + q
	}
	if len(req.Body) > maxBodyBytes {
		return "", errors.New("request body exceeds size limit")
	}
	if req.Body != "" {
		if o.Method == "GET" {
			return "", errors.New("GET does not accept a body")
		}
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(req.Body), &object) != nil || object == nil {
			return "", errors.New("request body must be a JSON object")
		}
	}
	return path, nil
}

// Execute calls the schema-validated JSON API. Mutations require the caller to
// enforce authorization and consume an exact, single-use confirmation.
func (r *Runner) Execute(ctx context.Context, req Request, confirmed bool) (json.RawMessage, error) {
	path, err := req.Validate()
	if err != nil {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	readOnly := req.Operation.Method == "GET"
	if readOnly && isReport(req.Operation) {
		return r.executeReport(ctx, req)
	}
	if readOnly && !req.Operation.SupportsJSON() {
		return r.executeSpecialized(ctx, req)
	}
	args := []string{"api", req.Operation.Method, path}
	var body []byte
	if !readOnly {
		if !confirmed {
			return nil, ErrUnconfirmed
		}
		args = append(args, "--confirm")
		if req.Body != "" {
			args = append(args, "--body-file", "-")
			body = []byte(req.Body)
		}
	}
	data, err := r.run(ctx, args, body, readOnly)
	if err != nil {
		return nil, err
	}
	return redactUploadCapabilities(data, r.config.MaxOutputBytes)
}
