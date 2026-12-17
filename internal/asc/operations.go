package asc

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	keyIDPattern    = regexp.MustCompile("^[A-Za-z0-9]{10}$")
	issuerIDPattern = regexp.MustCompile("^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$")
	idPattern       = regexp.MustCompile("^[A-Za-z0-9-]{1,128}$")
)

// ListApps returns one bounded page of the account's applications.
func (r *Runner) ListApps(ctx context.Context, limit int) (json.RawMessage, error) {
	if limit < 1 || limit > 200 {
		return nil, errors.New("limit must be between 1 and 200")
	}
	return r.run(ctx, []string{"api", "GET", "/v1/apps", "--query", "limit=" + strconv.Itoa(limit)}, nil, true)
}

// GetApp retrieves one application by identifier.
func (r *Runner) GetApp(ctx context.Context, appID string) (json.RawMessage, error) {
	if !idPattern.MatchString(appID) {
		return nil, errors.New("invalid application identifier")
	}
	return r.run(ctx, []string{"api", "GET", "/v1/apps/" + appID}, nil, true)
}

// CreateBetaGroup creates an empty TestFlight group. The caller must enforce
// authorization and confirmation before passing confirmed=true.
func (r *Runner) CreateBetaGroup(ctx context.Context, appID, name string, confirmed bool) (json.RawMessage, error) {
	if !confirmed {
		return nil, ErrUnconfirmed
	}
	if !idPattern.MatchString(appID) {
		return nil, errors.New("invalid application identifier")
	}
	if strings.TrimSpace(name) != name || len(name) < 1 || len(name) > 100 {
		return nil, errors.New("invalid group name")
	}
	body, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"type":       "betaGroups",
			"attributes": map[string]string{"name": name},
			"relationships": map[string]any{
				"app": map[string]any{
					"data": map[string]string{"type": "apps", "id": appID},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	return r.run(ctx, []string{"api", "POST", "/v1/betaGroups", "--confirm", "--body-file", "-"}, body, false)
}
