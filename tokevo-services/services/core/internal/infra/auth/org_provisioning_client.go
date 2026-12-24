package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/orgprovisioning"
)

const (
	provisioningIntentsPath = "/api/auth/internal/org-provisioning-intents"

	codeIntentNotFound        = "intent_not_found"
	codeIntentVersionConflict = "intent_version_conflict"
	codeIntentReasonConflict  = "intent_reason_conflict"
	codeTransitionNotAllowed  = "transition_not_permitted"
	codeSubjectDivergence     = "subject_divergence"
	codeSubjectMalformed      = "subject_malformed"
	codeUserHasOrganizations  = "user_has_organizations"
	codeProvisioningDisabled  = "provisioning_disabled"
)

type OrgProvisioningClient struct {
	authServiceURL   string
	authServiceToken string
	httpClient       *http.Client
}

var (
	_ orgprovisioning.IntentClient    = (*OrgProvisioningClient)(nil)
	_ orgprovisioning.IntentRequester = (*OrgProvisioningClient)(nil)
)

func NewOrgProvisioningClient(cfg *config.Config) *OrgProvisioningClient {
	authURL, authToken := "", ""
	if cfg != nil {
		authURL = cfg.AuthServiceURL
		authToken = cfg.AuthServiceToken
	}
	return &OrgProvisioningClient{
		authServiceURL:   strings.TrimRight(strings.TrimSpace(authURL), "/"),
		authServiceToken: strings.TrimSpace(authToken),
		httpClient:       &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *OrgProvisioningClient) Configured() bool {
	return c != nil && c.authServiceURL != "" && c.authServiceToken != ""
}

type intentDTO struct {
	Memberships      []orgprovisioning.OnboardingMembership `json:"memberships"`
	ID               string                                 `json:"id"`
	OwnerUserID      int64                                  `json:"owner_user_id"`
	State            string                                 `json:"state"`
	FailureReason    string                                 `json:"failure_reason"`
	OrganizationID   int64                                  `json:"organization_id"`
	BillingSubjectID string                                 `json:"billing_subject_id"`
	DeadlineAt       string                                 `json:"deadline_at"`
	StateVersion     int64                                  `json:"state_version"`
}

func (d intentDTO) toDomain() orgprovisioning.Intent {
	intent := orgprovisioning.Intent{
		Memberships:      d.Memberships,
		ID:               d.ID,
		State:            billingcontract.ProvisioningState(strings.ToUpper(strings.TrimSpace(d.State))),
		Reason:           billingcontract.ProvisioningFailureReason(strings.ToLower(strings.TrimSpace(d.FailureReason))),
		BillingSubjectID: strings.TrimSpace(d.BillingSubjectID),
		StateVersion:     d.StateVersion,
	}
	if d.OwnerUserID > 0 {
		intent.OwnerUserID = uint(d.OwnerUserID)
	}
	if d.OrganizationID > 0 {
		intent.OrganizationID = uint(d.OrganizationID)
	}
	if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(d.DeadlineAt)); err == nil {
		intent.DeadlineAt = parsed.UTC()
	}
	return intent
}

type intentListResponse struct {
	Items []intentDTO `json:"items"`
}

func (c *OrgProvisioningClient) List(ctx context.Context, state billingcontract.ProvisioningState, limit int) ([]orgprovisioning.Intent, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("org provisioning client not configured (AUTH_SERVICE_URL / TOKEVO_AUTH_SERVICE_TOKEN)")
	}
	if limit <= 0 {
		limit = 25
	}
	query := url.Values{}
	query.Set("state", string(state))
	query.Set("limit", strconv.Itoa(limit))
	endpoint := c.authServiceURL + provisioningIntentsPath + "?" + query.Encode()

	body, err := c.do(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var decoded intentListResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decode provisioning intent list: %w", err)
	}
	out := make([]orgprovisioning.Intent, 0, len(decoded.Items))
	for _, item := range decoded.Items {
		intent := item.toDomain()
		if intent.ID == "" || !billingcontract.ValidProvisioningState(intent.State) {
			continue
		}
		out = append(out, intent)
	}
	return out, nil
}

type ensureIntentRequestDTO struct {
	OwnerUserID int64 `json:"owner_user_id"`
}

func (c *OrgProvisioningClient) EnsureIntentForUser(ctx context.Context, userID uint) (orgprovisioning.Intent, error) {
	if !c.Configured() {
		return orgprovisioning.Intent{}, fmt.Errorf("org provisioning client not configured (AUTH_SERVICE_URL / TOKEVO_AUTH_SERVICE_TOKEN)")
	}
	if userID == 0 {
		return orgprovisioning.Intent{}, fmt.Errorf("org provisioning: owner user id is required")
	}
	raw, err := json.Marshal(ensureIntentRequestDTO{OwnerUserID: int64(userID)}) //nolint:gosec // G115: database IDs are positive identity values far below 2^63
	if err != nil {
		return orgprovisioning.Intent{}, fmt.Errorf("encode ensure-intent request: %w", err)
	}
	status, payload, err := c.doRaw(ctx, http.MethodPost, c.authServiceURL+provisioningIntentsPath, raw)
	if err != nil {
		return orgprovisioning.Intent{}, err
	}
	if status >= 300 {
		var decoded errorResponse
		_ = json.Unmarshal(payload, &decoded)
		switch {
		case status == http.StatusForbidden && decoded.Code == "onboarding_ineligible":
			return orgprovisioning.Intent{}, orgprovisioning.ErrOnboardingIneligible
		case status == http.StatusConflict && decoded.Code == codeUserHasOrganizations:
			return orgprovisioning.Intent{}, orgprovisioning.ErrUserHasOrganizations
		case status == http.StatusServiceUnavailable && decoded.Code == codeProvisioningDisabled:
			return orgprovisioning.Intent{}, orgprovisioning.ErrProvisioningDisabled
		}
		return orgprovisioning.Intent{}, classifyProvisioningError(status, payload)
	}
	var decoded intentDTO
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return orgprovisioning.Intent{}, fmt.Errorf("decode ensure-intent response: %w", err)
	}
	intent := decoded.toDomain()
	if intent.ID == "" || !billingcontract.ValidProvisioningState(intent.State) {
		return orgprovisioning.Intent{}, fmt.Errorf("auth returned an intent with no id or an unknown state %q", decoded.State)
	}
	return intent, nil
}

type transitionRequestDTO struct {
	State            string `json:"state"`
	Reason           string `json:"reason,omitempty"`
	ExpectedVersion  int64  `json:"expected_version"`
	OrganizationID   int64  `json:"organization_id,omitempty"`
	BillingSubjectID string `json:"billing_subject_id,omitempty"`
}

func (c *OrgProvisioningClient) Transition(ctx context.Context, id string, req orgprovisioning.TransitionRequest) (orgprovisioning.Intent, error) {
	if !c.Configured() {
		return orgprovisioning.Intent{}, fmt.Errorf("org provisioning client not configured (AUTH_SERVICE_URL / TOKEVO_AUTH_SERVICE_TOKEN)")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return orgprovisioning.Intent{}, orgprovisioning.ErrIntentNotFound
	}
	payload := transitionRequestDTO{
		State:            string(req.State),
		Reason:           string(req.Reason),
		ExpectedVersion:  req.ExpectedVersion,
		BillingSubjectID: req.BillingSubjectID,
	}
	if req.OrganizationID > 0 {
		payload.OrganizationID = int64(req.OrganizationID) //nolint:gosec // G115: database IDs are positive identity values far below 2^63
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return orgprovisioning.Intent{}, fmt.Errorf("encode transition request: %w", err)
	}
	endpoint := c.authServiceURL + provisioningIntentsPath + "/" + url.PathEscape(id) + "/transition"
	body, err := c.do(ctx, http.MethodPost, endpoint, raw)
	if err != nil {
		return orgprovisioning.Intent{}, err
	}
	var decoded intentDTO
	if err := json.Unmarshal(body, &decoded); err != nil {
		return orgprovisioning.Intent{}, fmt.Errorf("decode transition response: %w", err)
	}
	return decoded.toDomain(), nil
}

func (c *OrgProvisioningClient) do(ctx context.Context, method, endpoint string, body []byte) ([]byte, error) {
	status, payload, err := c.doRaw(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if status < 300 {
		return payload, nil
	}
	return nil, classifyProvisioningError(status, payload)
}

func (c *OrgProvisioningClient) doRaw(ctx context.Context, method, endpoint string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("build provisioning request: %w", err)
	}
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("provisioning request failed: %w", err)
	}
	defer resp.Body.Close()
	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 300 && readErr != nil {
		return resp.StatusCode, nil, fmt.Errorf("read provisioning response: %w", readErr)
	}
	return resp.StatusCode, payload, nil
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func classifyProvisioningError(status int, payload []byte) error {
	var decoded errorResponse
	_ = json.Unmarshal(payload, &decoded)
	detail := strings.TrimSpace(decoded.Error)
	if detail == "" {
		detail = strings.TrimSpace(string(payload))
	}

	switch {
	case status >= 500:
		return fmt.Errorf("provisioning request returned %d: %s", status, detail)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("provisioning request unauthorized (%d): check TOKEVO_AUTH_SERVICE_TOKEN", status)
	}

	switch {
	case status == http.StatusNotFound && decoded.Code == codeIntentNotFound:
		return fmt.Errorf("%w: %s", orgprovisioning.ErrIntentNotFound, detail)
	case status == http.StatusConflict &&
		(decoded.Code == codeIntentVersionConflict || decoded.Code == codeIntentReasonConflict):
		return fmt.Errorf("%w: %s", orgprovisioning.ErrVersionConflict, detail)
	case status == http.StatusUnprocessableEntity && decoded.Code == codeTransitionNotAllowed:
		return fmt.Errorf("%w: %s", orgprovisioning.ErrTransitionNotPermitted, detail)
	case status == http.StatusUnprocessableEntity && decoded.Code == codeSubjectDivergence:
		return fmt.Errorf("%w: %s", orgprovisioning.ErrSubjectDivergence, detail)
	case status == http.StatusUnprocessableEntity && decoded.Code == codeSubjectMalformed:
		return fmt.Errorf("%w: %s", orgprovisioning.ErrTransitionNotPermitted, detail)
	}

	switch status {
	case http.StatusNotFound:
		return fmt.Errorf("provisioning request returned 404 with no error code (is auth deployed with the provisioning endpoints?): %s", detail)
	case http.StatusConflict:
		return fmt.Errorf("%w: auth returned 409 with no error code: %s", orgprovisioning.ErrVersionConflict, detail)
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		return fmt.Errorf("%w: auth returned %d: %s", orgprovisioning.ErrTransitionNotPermitted, status, detail)
	default:
		return fmt.Errorf("provisioning request returned %d: %s", status, detail)
	}
}
