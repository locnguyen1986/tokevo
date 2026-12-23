package organization

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
)

const (
	PersonalOrgSlugPrefix = "personal-"

	PersonalOrgName = "Personal"

	personalOrgTemplate = OrgTemplateAPIOnly
)

var intentIDShape = regexp.MustCompile(`^[0-9a-f-]{32,40}$`)

var intentHexShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

func PersonalOrgSlug(intentID string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(intentID))
	if !intentIDShape.MatchString(normalized) {
		return "", errInvalidIntentID
	}
	hex := strings.ReplaceAll(normalized, "-", "")
	if !intentHexShape.MatchString(hex) {
		return "", errInvalidIntentID
	}
	return PersonalOrgSlugPrefix + hex, nil
}

var personalSlugShape = regexp.MustCompile(`^personal-[0-9a-f]{32}$`)

func IsPersonalOrgSlug(slug string) bool {
	return personalSlugShape.MatchString(slug)
}

func IsPersonalOrg(org *Organization) bool {
	if org == nil {
		return false
	}
	return org.IsPersonal || IsPersonalOrgSlug(org.Slug)
}

var errInvalidIntentID = &intentIDError{}

type intentIDError struct{}

func (*intentIDError) Error() string {
	return "provisioning intent id is not a uuid; refusing to derive an organization slug from it"
}

func (s *Service) FindOrganization(ctx context.Context, id uint) (*Organization, error) {
	if s == nil || s.store == nil || id == 0 {
		return nil, nil
	}
	return s.store.GetOrganizationByID(ctx, id)
}

func (s *Service) EnsurePersonalOrganization(ctx context.Context, intentID string, ownerUserID uint, knownOrgID uint) (*Organization, error) {
	if ownerUserID == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"owner user_id is required to provision a personal organization", nil,
			"9a1c4e7b-2d38-4f65-b0a9-6c47d15e8f30")
	}
	slug, err := PersonalOrgSlug(intentID)
	if err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			err.Error(), err, "3f6b8d02-5a41-4c97-8e2d-b70914c6a5e8")
	}

	if knownOrgID != 0 {
		existing, err := s.store.GetOrganizationByID(ctx, knownOrgID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			if err := s.assertNamedOrgBelongsToThisHandshake(ctx, intentID, slug, ownerUserID, existing); err != nil {
				return nil, err
			}
			return s.reconcilePersonalOrg(ctx, existing, ownerUserID)
		}
	}

	if existing, err := s.store.GetOrganizationBySlug(ctx, slug); err != nil {
		return nil, err
	} else if existing != nil {
		if existing.OwnerID == nil {
			winner, werr := s.findPersonalOrgForOwner(ctx, ownerUserID)
			if werr != nil {
				return nil, werr
			}
			if winner != nil && winner.ID != existing.ID && winner.OwnerID != nil && *winner.OwnerID == ownerUserID {
				log.Warn().
					Str("intent_id", intentID).
					Uint("loser_org_id", existing.ID).
					Uint("winner_org_id", winner.ID).
					Uint("owner_user_id", ownerUserID).
					Msg("[organization-service] this intent's personal org lost the PP-4 owner race; " +
						"converging on the owner's existing personal org and archiving the loser")
				if !existing.IsArchived() {
					if _, aerr := s.setArchived(ctx, existing.ID, true); aerr != nil {
						return nil, fmt.Errorf("%w: archive of the losing personal org %d failed: %w",
							ErrPersonalOrgIncomplete, existing.ID, aerr)
					}
				}
				return s.reconcilePersonalOrg(ctx, winner, ownerUserID)
			}
		}
		return s.reconcilePersonalOrg(ctx, existing, ownerUserID)
	}

	if existing, err := s.findPersonalOrgForOwner(ctx, ownerUserID); err != nil {
		return nil, err
	} else if existing != nil {
		log.Info().
			Str("intent_id", intentID).
			Uint("org_id", existing.ID).
			Uint("owner_user_id", ownerUserID).
			Msg("[organization-service] owner already has a personal organization; reusing it (PP-4)")
		return s.reconcilePersonalOrg(ctx, existing, ownerUserID)
	}

	features, err := featuresForTemplate(ctx, personalOrgTemplate)
	if err != nil {
		return nil, err
	}
	org := &Organization{
		PublicID:            NewPublicID(PublicIDPrefix),
		Name:                PersonalOrgName,
		Slug:                slug,
		AllowedEmailDomains: []string{},
		EnabledFeatures:     features,
		IsPersonal:          true,
	}
	if actorFrom(ctx) == ActorUnknown {
		ctx = WithActor(ctx, strconv.FormatUint(uint64(ownerUserID), 10))
	}
	if err := s.withinTx(ctx, func(txCtx context.Context) error {
		if err := s.store.CreateOrganization(txCtx, org); err != nil {
			return err
		}
		return s.emitBillingLifecycle(txCtx, func(e BillingLifecycleEmitter) error {
			return e.OrgCreated(txCtx, org.PublicID, org.Name, org.Slug, time.Now().UTC(), actorFrom(txCtx), true)
		})
	}); err != nil {
		if existing, lookupErr := s.store.GetOrganizationBySlug(ctx, slug); lookupErr == nil && existing != nil {
			log.Info().Str("intent_id", intentID).Uint("org_id", existing.ID).
				Msg("[organization-service] personal org already created by a concurrent driver; reusing it")
			return s.reconcilePersonalOrg(ctx, existing, ownerUserID)
		}
		return nil, err
	}
	if err := s.syncOrganization(ctx, org); err != nil {
		return org, fmt.Errorf("%w: org.upsert enqueue failed for org %d: %w",
			ErrPersonalOrgIncomplete, org.ID, err)
	}
	if _, err := s.upsertMemberForOrg(ctx, org.ID, ownerUserID, RoleAdmin, "owner"); err != nil {
		if _, archiveErr := s.setArchived(ctx, org.ID, true); archiveErr != nil {
			log.Error().Err(archiveErr).Uint("org_id", org.ID).
				Msg("[organization-service] failed to archive personal org after owner-grant failure")
		}
		return org, fmt.Errorf("%w: owner grant failed for org %d: %w",
			ErrPersonalOrgIncomplete, org.ID, err)
	}
	if err := s.recordPersonalOwner(ctx, org, ownerUserID); err != nil {
		return org, err
	}
	return org, nil
}

func (s *Service) recordPersonalOwner(ctx context.Context, org *Organization, ownerUserID uint) error {
	if org.OwnerID != nil && *org.OwnerID == ownerUserID {
		return nil
	}
	if err := s.store.SetOrganizationOwner(ctx, org.ID, ownerUserID); err != nil {
		return fmt.Errorf("%w: owner column write failed for org %d (PP-4 guard refuses a second personal org for user %d?): %w",
			ErrPersonalOrgIncomplete, org.ID, ownerUserID, err)
	}
	owner := ownerUserID
	org.OwnerID = &owner
	return nil
}

var ErrPersonalOrgIncomplete = errors.New("personal organization exists but its sync work is incomplete")

func (s *Service) reconcilePersonalOrg(ctx context.Context, org *Organization, ownerUserID uint) (*Organization, error) {
	if org == nil {
		return nil, nil
	}
	if err := s.syncOrganization(ctx, org); err != nil {
		return org, fmt.Errorf("%w: org.upsert re-enqueue failed for org %d: %w",
			ErrPersonalOrgIncomplete, org.ID, err)
	}
	if _, err := s.upsertMemberForOrg(ctx, org.ID, ownerUserID, RoleAdmin, "owner"); err != nil {
		return org, fmt.Errorf("%w: owner grant re-assert failed for org %d: %w",
			ErrPersonalOrgIncomplete, org.ID, err)
	}
	if err := s.recordPersonalOwner(ctx, org, ownerUserID); err != nil {
		return org, err
	}
	if org.IsArchived() {
		updated, err := s.setArchived(ctx, org.ID, false)
		if err != nil {
			live := *org
			live.ArchivedAt = nil
			return &live, fmt.Errorf("%w: unarchive of healed org %d failed: %w",
				ErrPersonalOrgIncomplete, org.ID, err)
		}
		org = updated
	}
	return org, nil
}

func (s *Service) assertNamedOrgBelongsToThisHandshake(ctx context.Context, intentID, slug string, ownerUserID uint, existing *Organization) error {
	refuse := func(why string) error {
		log.Error().
			Str("intent_id", intentID).
			Uint("org_id", existing.ID).
			Str("org_slug", existing.Slug).
			Uint("owner_user_id", ownerUserID).
			Str("reason", why).
			Msg("PAGE: provisioning intent names an organization it does not own; refusing to grant ownership")
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("provisioning intent %s names organization %d, which %s; refusing to grant ownership",
				intentID, existing.ID, why),
			nil, "b4f7c920-8e13-4d5a-96b2-1c0af73e6d84")
	}

	if !IsPersonalOrg(existing) {
		return refuse("is not a personal organization")
	}
	if existing.Slug == slug {
		return nil
	}
	owned, err := s.findPersonalOrgForOwner(ctx, ownerUserID)
	if err != nil {
		return err
	}
	if owned == nil || owned.ID != existing.ID {
		return refuse("is a personal organization belonging to another user")
	}
	return nil
}

func (s *Service) findPersonalOrgForOwner(ctx context.Context, ownerUserID uint) (*Organization, error) {
	views, err := s.store.ListOrganizationsForUser(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	for i := range views {
		o := &views[i].Organization
		if !IsPersonalOrg(o) {
			continue
		}
		if o.OwnerID != nil && *o.OwnerID == ownerUserID {
			found := *o
			return &found, nil
		}
	}
	return nil, nil
}
