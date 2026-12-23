package team

import (
	"context"
	"slices"
	"strings"

	"tokevo/contract/utils/platformerrors"
)

type CreateTeamInput struct {
	Name        string
	Description string
	ParentID    *uint
	KindID      uint
}

type DeleteImpact struct {
	Team                  Team
	Children              []Team
	DirectMembers         int
	DescendantMembers     int
	AttributedKeysUnknown bool
}

func conflictError(ctx context.Context, message, id string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain,
		platformerrors.ErrorTypeConflict, message, nil, id)
}

func (s *Service) LoadTree(ctx context.Context, organizationID uint) (*Tree, error) {
	teams, err := s.ListTeams(ctx, organizationID, false)
	if err != nil {
		return nil, err
	}
	return NewTree(teams), nil
}

func (s *Service) resolveKind(ctx context.Context, organizationID, kindID uint, parentKindKey string) (*Kind, error) {
	if kindID == 0 {
		k, err := s.store.GetKindByKey(ctx, organizationID, SuggestedChildKindKey(parentKindKey))
		if err != nil {
			return nil, err
		}
		if k == nil {
			return nil, validationError(ctx, "no default team kind is configured", "d3e4f5a6-b7c8-4d9e-8f0a-1b2c3d4e5f60")
		}
		return k, nil
	}
	k, err := s.store.GetKindByID(ctx, kindID)
	if err != nil {
		return nil, err
	}
	if k == nil || k.ArchivedAt != nil || (k.OrganizationID != nil && *k.OrganizationID != organizationID) {
		return nil, validationError(ctx, "team kind not found", "f5a6b7c8-d9e0-4f1a-8b2c-3d4e5f6a7b71")
	}
	return k, nil
}

func (s *Service) CreateTeamWithStructure(ctx context.Context, organizationID, ownerUserID uint, in CreateTeamInput) (*Team, error) {
	if organizationID == 0 {
		return nil, validationError(ctx, "organization is required", "a7b8c9d0-e1f2-4a3b-8c4d-5e6f7a8b9c82")
	}
	var (
		ancestors     = []uint{}
		parentKindKey string
	)
	if in.ParentID != nil {
		tree, err := s.LoadTree(ctx, organizationID)
		if err != nil {
			return nil, err
		}
		p := tree.Node(*in.ParentID)
		if p == nil {
			return nil, notFoundError(ctx, "parent team not found", "c9d0e1f2-a3b4-4c5d-8e6f-7a8b9c0d1e93")
		}
		if len(tree.PathIDs(p.ID))+1 > MaxDepth {
			return nil, validationError(ctx, "the structure would be deeper than 5 levels", "e1f2a3b4-c5d6-4e7f-8a8b-9c0d1e2f3a04")
		}
		ancestors = tree.PathIDs(p.ID)
		if pk, err := s.store.GetKindByID(ctx, p.KindID); err == nil && pk != nil {
			parentKindKey = pk.Key
		}
	}
	kind, err := s.resolveKind(ctx, organizationID, in.KindID, parentKindKey)
	if err != nil {
		return nil, err
	}
	created, err := s.createTeam(ctx, organizationID, ownerUserID, in.Name, in.Description, func(t *Team) {
		t.ParentID = in.ParentID
		t.KindID = kind.ID
		t.AncestorIDs = ancestors
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) MoveTeam(ctx context.Context, organizationID, teamID uint, newParent *uint) (*Team, error) {
	var moved *Team
	err := s.store.WithTreeLock(ctx, organizationID, func(store Store) error {
		locked := *s
		locked.store = store
		var err error
		moved, err = locked.moveTeam(ctx, organizationID, teamID, newParent)
		return err
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

func (s *Service) moveTeam(ctx context.Context, organizationID, teamID uint, newParent *uint) (*Team, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if newParent != nil && *newParent == 0 {
		newParent = nil
	}
	if (t.ParentID == nil && newParent == nil) || (t.ParentID != nil && newParent != nil && *t.ParentID == *newParent) {
		return t, nil
	}
	tree, err := s.LoadTree(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	if tree.Node(t.ID) == nil {
		return nil, validationError(ctx, "an archived team cannot be moved; unarchive it first", "b5c6d7e8-f9a0-4b1c-8d2e-3f4a5b6c7d26")
	}
	newAncestors, err := tree.ValidateMove(ctx, t.ID, newParent)
	if err != nil {
		return nil, err
	}
	byTeam := map[uint][]uint{t.ID: newAncestors}
	oldDepth := len(t.AncestorIDs)
	for _, d := range tree.Descendants(t.ID) {
		rel := d.AncestorIDs
		if len(rel) > oldDepth {
			rel = rel[oldDepth:]
		} else {
			rel = nil
		}
		chain := append(append([]uint{}, newAncestors...), rel...)
		byTeam[d.ID] = chain
	}
	if err := s.store.SetTeamParent(ctx, t.ID, newParent, byTeam); err != nil {
		return nil, err
	}
	t.ParentID = newParent
	t.AncestorIDs = newAncestors
	return t, nil
}

func (s *Service) ArchiveTeam(ctx context.Context, organizationID, teamID uint) (*Team, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if t.IsArchived() {
		return t, nil
	}
	if err := s.refuseIfChildren(ctx, organizationID, t.ID, "archive", false); err != nil {
		return nil, err
	}
	if err := s.store.SetTeamArchived(ctx, t.ID, true); err != nil {
		return nil, err
	}
	return s.GetTeam(ctx, organizationID, teamID)
}

func (s *Service) UnarchiveTeam(ctx context.Context, organizationID, teamID uint) (*Team, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if !t.IsArchived() {
		return t, nil
	}
	if t.ParentID != nil {
		tree, err := s.LoadTree(ctx, organizationID)
		if err != nil {
			return nil, err
		}
		parent, chain := t.ParentID, []uint{}
		if tree.Node(*parent) != nil {
			chain = tree.PathIDs(*parent)
		}
		if len(chain) == 0 || len(chain)+1 > MaxDepth {
			parent, chain = nil, []uint{}
		}
		if parent == nil || !slices.Equal(chain, t.AncestorIDs) {
			if err := s.store.SetTeamParent(ctx, t.ID, parent, map[uint][]uint{t.ID: chain}); err != nil {
				return nil, err
			}
		}
	}
	if err := s.store.SetTeamArchived(ctx, t.ID, false); err != nil {
		return nil, err
	}
	return s.GetTeam(ctx, organizationID, teamID)
}

func (s *Service) DeleteImpact(ctx context.Context, organizationID, teamID uint) (*DeleteImpact, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	tree, err := s.LoadTree(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	out := &DeleteImpact{Team: *t, AttributedKeysUnknown: true}
	if out.Children, err = s.subTeams(ctx, organizationID, t.ID, true); err != nil {
		return nil, err
	}
	counts, err := s.store.CountMembersByTeam(ctx, []uint{t.ID})
	if err != nil {
		return nil, err
	}
	out.DirectMembers = counts[t.ID]
	out.DescendantMembers, err = s.store.CountDistinctMembers(ctx, tree.SubtreeIDs(t.ID))
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) subTeams(ctx context.Context, organizationID, teamID uint, includeArchived bool) ([]Team, error) {
	teams, err := s.ListTeams(ctx, organizationID, includeArchived)
	if err != nil {
		return nil, err
	}
	out := []Team{}
	for i := range teams {
		if teams[i].ParentID != nil && *teams[i].ParentID == teamID {
			out = append(out, teams[i])
		}
	}
	slices.SortFunc(out, func(a, b Team) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *Service) refuseIfChildren(ctx context.Context, organizationID, teamID uint, verb string, includeArchived bool) error {
	kids, err := s.subTeams(ctx, organizationID, teamID, includeArchived)
	if err != nil {
		return err
	}
	if len(kids) == 0 {
		return nil
	}
	names := make([]string, 0, len(kids))
	for i := range kids {
		name := kids[i].Name
		if kids[i].IsArchived() {
			name += " (archived)"
		}
		names = append(names, name)
	}
	return conflictError(ctx,
		"cannot "+verb+" a team that still has sub-teams ("+strings.Join(names, ", ")+"); move or delete them first",
		"d7e8f9a0-b1c2-4d3e-8f4a-5b6c7d8e9f37")
}

func (s *Service) SubtreeIDs(ctx context.Context, organizationID, teamID uint) ([]uint, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	tree, err := s.LoadTree(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	if tree.Node(t.ID) == nil {
		return []uint{t.ID}, nil
	}
	return tree.SubtreeIDs(t.ID), nil
}

func (s *Service) ListMembersIncludingDescendants(ctx context.Context, organizationID, teamID uint) ([]MemberView, error) {
	ids, err := s.SubtreeIDs(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	return s.store.ListTeamMembersMany(ctx, ids)
}

func (s *Service) MemberCountsForTree(ctx context.Context, organizationID uint, tree *Tree) (direct map[uint]int, descendants map[uint]int, err error) {
	ids := make([]uint, 0, len(tree.byID))
	nested := false
	for id, n := range tree.byID {
		ids = append(ids, id)
		if n.ParentID != nil {
			nested = true
		}
	}
	direct = make(map[uint]int, len(ids))
	descendants = make(map[uint]int, len(ids))
	if len(ids) == 0 {
		return direct, descendants, nil
	}
	rows, err := s.store.ListTeamMembersMany(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	byTeam := make(map[uint][]uint, len(ids))
	for _, m := range rows {
		byTeam[m.TeamID] = append(byTeam[m.TeamID], m.UserID)
	}
	for id := range tree.byID {
		direct[id] = len(byTeam[id])
	}
	if !nested {
		for id, n := range direct {
			descendants[id] = n
		}
		return direct, descendants, nil
	}
	for id := range tree.byID {
		seen := map[uint]struct{}{}
		for _, sub := range tree.SubtreeIDs(id) {
			for _, u := range byTeam[sub] {
				seen[u] = struct{}{}
			}
		}
		descendants[id] = len(seen)
	}
	return direct, descendants, nil
}

func (s *Service) ListKinds(ctx context.Context, organizationID uint, includeArchived bool) ([]Kind, error) {
	if organizationID == 0 {
		return nil, validationError(ctx, "organization is required", "f9a0b1c2-d3e4-4f5a-8b6c-7d8e9f0a1b48")
	}
	return s.store.ListKinds(ctx, organizationID, includeArchived)
}

func (s *Service) CreateKind(ctx context.Context, organizationID uint, key, label, description string, sortOrder int) (*Kind, error) {
	if organizationID == 0 {
		return nil, validationError(ctx, "organization is required", "1b2c3d4e-5f6a-4b7c-8d8e-9f0a1b2c3d59")
	}
	key, err := ValidateKindKey(ctx, key)
	if err != nil {
		return nil, err
	}
	label, err = ValidateKindLabel(ctx, label)
	if err != nil {
		return nil, err
	}
	description, err = ValidateDescription(ctx, description)
	if err != nil {
		return nil, err
	}
	if existing, err := s.store.GetKindByKey(ctx, organizationID, key); err != nil {
		return nil, err
	} else if existing != nil && existing.OrganizationID != nil {
		return nil, conflictError(ctx, "a kind with this key already exists", "3d4e5f6a-7b8c-4d9e-8f0a-1b2c3d4e5f6a")
	}
	if sortOrder == 0 {
		sortOrder = 100
	}
	org := organizationID
	k := &Kind{OrganizationID: &org, Key: key, Label: label, Description: description, SortOrder: sortOrder}
	if err := s.store.CreateKind(ctx, k); err != nil {
		return nil, err
	}
	return k, nil
}

func (s *Service) getOrgKind(ctx context.Context, organizationID, kindID uint) (*Kind, error) {
	k, err := s.store.GetKindByID(ctx, kindID)
	if err != nil {
		return nil, err
	}
	if k == nil || k.OrganizationID == nil || *k.OrganizationID != organizationID {
		return nil, notFoundError(ctx, "team kind not found", "5f6a7b8c-9d0e-4f1a-8b2c-3d4e5f6a7b7b")
	}
	return k, nil
}

func (s *Service) UpdateKind(ctx context.Context, organizationID, kindID uint, label, description *string, sortOrder *int) (*Kind, error) {
	k, err := s.getOrgKind(ctx, organizationID, kindID)
	if err != nil {
		return nil, err
	}
	if label != nil {
		l, err := ValidateKindLabel(ctx, *label)
		if err != nil {
			return nil, err
		}
		k.Label = l
	}
	if description != nil {
		d, err := ValidateDescription(ctx, *description)
		if err != nil {
			return nil, err
		}
		k.Description = d
	}
	if sortOrder != nil {
		k.SortOrder = *sortOrder
	}
	if err := s.store.UpdateKind(ctx, k); err != nil {
		return nil, err
	}
	return k, nil
}

func (s *Service) ArchiveKind(ctx context.Context, organizationID, kindID uint) error {
	k, err := s.getOrgKind(ctx, organizationID, kindID)
	if err != nil {
		return err
	}
	n, err := s.store.CountTeamsWithKind(ctx, k.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return conflictError(ctx, "this kind is still used by live teams; relabel them first", "7b8c9d0e-1f2a-4b3c-8d4e-5f6a7b8c9d8c")
	}
	return s.store.SetKindArchived(ctx, k.ID, true)
}
