package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

const orgLifecycleAudience = "tokevo-auth"

const orgLifecyclePathSuffix = "/internal/organizations/lifecycle/"

const (
	kindOrgArchived   = "org.archived"
	kindOrgUnarchived = "org.unarchived"
	kindOrgDeleted    = "org.deleted"
	kindOrgMerged     = "org.merged"
)

func orgLifecycleKinds() []string {
	return []string{kindOrgArchived, kindOrgUnarchived, kindOrgDeleted, kindOrgMerged}
}

func isKnownOrgLifecycleKind(kind string) bool {
	for _, known := range orgLifecycleKinds() {
		if known == kind {
			return true
		}
	}
	return false
}

var (
	errUnknownLifecycleKind  = errors.New("unknown org lifecycle kind")
	errMissingOrgID          = errors.New("org_id is required")
	errMissingBillingSubject = errors.New("billing_subject_id is required")
	errMalformedSubject      = errors.New("billing_subject_id must match ^org_[0-9a-f]{16}$")
	errMissingVersion        = errors.New("subject_version must be a positive integer")
	errMalformedOccurredAt   = errors.New("occurred_at must be an RFC3339 timestamp")
	errMissingMergeSurvivor  = errors.New("into_org_id and into_billing_subject_id are required for org.merged")
	errSelfMerge             = errors.New("an organization cannot be merged into itself")
)

var canonicalSubject = regexp.MustCompile(`^org_[0-9a-f]{16}$`)

type orgLifecycleStore interface {
	SetOrganizationMirrorArchived(ctx *gin.Context, orgID int64, billingSubjectID string, archived bool, at time.Time) (authpostgres.OrgLifecycleOutcome, error)
	TerminalizeOrganizationMirror(ctx *gin.Context, orgID int64, billingSubjectID string, at time.Time) (authpostgres.OrgLifecycleOutcome, error)
	RecordOrgLifecycleFact(ctx *gin.Context, fact authpostgres.OrgLifecycleFact, outcome authpostgres.OrgLifecycleOutcome) error
}

type storeOrgLifecycleAdapter struct{ store *authpostgres.Store }

func (a storeOrgLifecycleAdapter) SetOrganizationMirrorArchived(c *gin.Context, orgID int64, billingSubjectID string, archived bool, at time.Time) (authpostgres.OrgLifecycleOutcome, error) {
	return a.store.SetOrganizationMirrorArchived(c.Request.Context(), orgID, billingSubjectID, archived, at)
}

func (a storeOrgLifecycleAdapter) TerminalizeOrganizationMirror(c *gin.Context, orgID int64, billingSubjectID string, at time.Time) (authpostgres.OrgLifecycleOutcome, error) {
	return a.store.TerminalizeOrganizationMirror(c.Request.Context(), orgID, billingSubjectID, at)
}

func (a storeOrgLifecycleAdapter) RecordOrgLifecycleFact(c *gin.Context, fact authpostgres.OrgLifecycleFact, outcome authpostgres.OrgLifecycleOutcome) error {
	return a.store.RecordOrgLifecycleFact(c.Request.Context(), fact, outcome)
}

func handleOrgLifecycleRoutes(c *gin.Context, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService) bool {
	kind, ok := orgLifecycleKindFromPath(c.Request.URL.Path)
	if !ok {
		return false
	}
	if c.Request.Method != http.MethodPost {
		c.Header("Allow", http.MethodPost)
		c.JSON(http.StatusMethodNotAllowed, gin.H{"error": "org lifecycle facts are POST-only"})
		return true
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, orgLifecycleAudience); !ok {
		return true
	}
	if store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return true
	}
	serveOrgLifecycleFact(c, storeOrgLifecycleAdapter{store: store}, kind)
	return true
}

func orgLifecycleKindFromPath(path string) (string, bool) {
	rest, ok := trimInternalPrefix(path, orgLifecyclePathSuffix)
	if !ok {
		return "", false
	}
	rest = strings.Trim(strings.TrimSpace(rest), "/")
	if rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return rest, true
}

type orgLifecycleRequest struct {
	OrgID            int64  `json:"org_id"`
	BillingSubjectID string `json:"billing_subject_id"`
	SubjectVersion   int64  `json:"subject_version"`
	OccurredAt       string `json:"occurred_at"`
	Actor            string `json:"actor"`

	FromOrgID            int64  `json:"from_org_id"`
	FromBillingSubjectID string `json:"from_billing_subject_id"`
	IntoOrgID            int64  `json:"into_org_id"`
	IntoBillingSubjectID string `json:"into_billing_subject_id"`
}

func serveOrgLifecycleFact(c *gin.Context, store orgLifecycleStore, kind string) {
	var req orgLifecycleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	fact, err := orgLifecycleFactFrom(kind, req)
	if err != nil {
		recordOrgLifecycleRejection(c, store, fact, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	outcome, err := applyOrgLifecycleFact(c, store, fact)
	if err != nil {
		log.Error().Err(err).Str("kind", kind).Int64("organization_id", fact.OrgID).
			Msg("org lifecycle fact could not be applied")
		if errors.Is(err, errUnknownLifecycleKind) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to apply org lifecycle fact"})
		return
	}
	if err := store.RecordOrgLifecycleFact(c, fact, outcome); err != nil {
		log.Error().Err(err).Str("kind", kind).Int64("organization_id", fact.OrgID).
			Msg("org lifecycle fact applied but could not be recorded; answering 503 so core retries")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "failed to record org lifecycle fact"})
		return
	}
	logOrgLifecycleOutcome(kind, fact, outcome)

	c.JSON(http.StatusOK, gin.H{
		"kind":            kind,
		"organization_id": fact.OrgID,
		"subject_version": fact.SubjectVersion,
		"applied":         outcome.Applied,
		"mirror_found":    outcome.MirrorFound,
		"keys_revoked":    outcome.KeysRevoked,
		"refusal":         outcome.Refusal,
	})
}

func recordOrgLifecycleRejection(c *gin.Context, store orgLifecycleStore, fact authpostgres.OrgLifecycleFact, cause error) {
	if fact.OrgID <= 0 {
		return
	}
	outcome := authpostgres.OrgLifecycleOutcome{Refusal: "rejected: " + cause.Error()}
	if err := store.RecordOrgLifecycleFact(c, fact, outcome); err != nil {
		log.Warn().Err(err).Str("kind", fact.Kind).Int64("organization_id", fact.OrgID).
			Msg("could not record a rejected org lifecycle fact; core's outbox holds the durable record")
	}
}

func orgLifecycleFactFrom(kind string, req orgLifecycleRequest) (authpostgres.OrgLifecycleFact, error) {
	if !isKnownOrgLifecycleKind(kind) {
		return authpostgres.OrgLifecycleFact{Kind: kind}, errUnknownLifecycleKind
	}
	occurredAt, err := parseOrgLifecycleTime(req.OccurredAt)
	if err != nil {
		return authpostgres.OrgLifecycleFact{Kind: kind}, err
	}
	fact := authpostgres.OrgLifecycleFact{
		Kind:             kind,
		OrgID:            req.OrgID,
		BillingSubjectID: strings.TrimSpace(req.BillingSubjectID),
		SubjectVersion:   req.SubjectVersion,
		OccurredAt:       occurredAt,
		Actor:            strings.TrimSpace(req.Actor),
	}
	if kind == kindOrgMerged {
		fact.OrgID = req.FromOrgID
		fact.BillingSubjectID = strings.TrimSpace(req.FromBillingSubjectID)
		fact.IntoOrgID = req.IntoOrgID
		fact.IntoBillingSubjectID = strings.TrimSpace(req.IntoBillingSubjectID)
		if fact.IntoOrgID <= 0 || fact.IntoBillingSubjectID == "" {
			return fact, errMissingMergeSurvivor
		}
		if fact.IntoOrgID == fact.OrgID {
			return fact, errSelfMerge
		}
		if !canonicalSubject.MatchString(fact.IntoBillingSubjectID) {
			return fact, errMalformedSubject
		}
		if fact.IntoBillingSubjectID == fact.BillingSubjectID {
			return fact, errSelfMerge
		}
	}
	if fact.OrgID <= 0 {
		return fact, errMissingOrgID
	}
	if fact.BillingSubjectID == "" {
		return fact, errMissingBillingSubject
	}
	if !canonicalSubject.MatchString(fact.BillingSubjectID) {
		return fact, errMalformedSubject
	}
	if fact.SubjectVersion <= 0 {
		return fact, errMissingVersion
	}
	return fact, nil
}

func applyOrgLifecycleFact(c *gin.Context, store orgLifecycleStore, fact authpostgres.OrgLifecycleFact) (authpostgres.OrgLifecycleOutcome, error) {
	switch fact.Kind {
	case kindOrgArchived:
		return store.SetOrganizationMirrorArchived(c, fact.OrgID, fact.BillingSubjectID, true, fact.OccurredAt)
	case kindOrgUnarchived:
		return store.SetOrganizationMirrorArchived(c, fact.OrgID, fact.BillingSubjectID, false, fact.OccurredAt)
	case kindOrgDeleted, kindOrgMerged:
		return store.TerminalizeOrganizationMirror(c, fact.OrgID, fact.BillingSubjectID, fact.OccurredAt)
	default:
		return authpostgres.OrgLifecycleOutcome{}, errUnknownLifecycleKind
	}
}

func logOrgLifecycleOutcome(kind string, fact authpostgres.OrgLifecycleFact, outcome authpostgres.OrgLifecycleOutcome) {
	event := log.Info()
	switch {
	case outcome.Refusal == authpostgres.RefusalSubjectMismatch:
		event = log.Error()
	case outcome.Refusal != "":
		event = log.Warn()
	case !outcome.MirrorFound:
		event = log.Warn()
	}
	event.
		Str("kind", kind).
		Int64("organization_id", fact.OrgID).
		Str("billing_subject_id", fact.BillingSubjectID).
		Int64("subject_version", fact.SubjectVersion).
		Bool("applied", outcome.Applied).
		Bool("mirror_found", outcome.MirrorFound).
		Int64("keys_revoked", outcome.KeysRevoked).
		Str("refusal", outcome.Refusal).
		Msg("org lifecycle fact received")
}

func parseOrgLifecycleTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Now().UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, errMalformedOccurredAt
	}
	return parsed.UTC(), nil
}
