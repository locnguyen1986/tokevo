package team

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"
)

const MaxDepth = 5

type Kind struct {
	ID             uint
	OrganizationID *uint
	Key            string
	Label          string
	Description    string
	SortOrder      int
	ArchivedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (k *Kind) IsSystem() bool { return k != nil && k.OrganizationID == nil }

const (
	KindKeyDepartment    = "department"
	KindKeySubDepartment = "sub_department"
	KindKeyTeam          = "team"

	MaxKindKeyLength   = 40
	MaxKindLabelLength = 80
)

var kindKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func ValidateKindKey(ctx context.Context, key string) (string, error) {
	key = strings.TrimSpace(strings.ToLower(key))
	if key == "" {
		return "", validationError(ctx, "kind key is required", "b1c1b4c9-6d7e-4b47-9d1b-1b3c2a8f4d01")
	}
	if !kindKeyRE.MatchString(key) {
		return "", validationError(ctx, "kind key must be lowercase letters, digits or underscores, starting with a letter, at most 40 characters", "5a3f9c2e-8e1d-4a6b-9c7f-2d4e6b8a0c13")
	}
	return key, nil
}

func ValidateKindLabel(ctx context.Context, label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", validationError(ctx, "kind label is required", "0e7a6d5c-4b3a-4f21-8e9d-7c6b5a4f3e22")
	}
	if len(label) > MaxKindLabelLength {
		return "", validationError(ctx, "kind label is too long", "9d8c7b6a-5f4e-4d3c-b2a1-0f9e8d7c6b35")
	}
	return label, nil
}

func SuggestedChildKindKey(parentKindKey string) string {
	if parentKindKey == KindKeyDepartment {
		return KindKeySubDepartment
	}
	return KindKeyTeam
}

type Node struct {
	Team
	Children []*Node
}

type Tree struct {
	byID     map[uint]*Node
	children map[uint][]*Node
	roots    []*Node
}

func NewTree(teams []Team) *Tree {
	t := &Tree{byID: make(map[uint]*Node, len(teams)), children: make(map[uint][]*Node)}
	for i := range teams {
		n := &Node{Team: teams[i]}
		t.byID[n.ID] = n
	}
	for _, n := range t.byID {
		if n.ParentID != nil {
			if p, ok := t.byID[*n.ParentID]; ok {
				p.Children = append(p.Children, n)
				t.children[p.ID] = p.Children
				continue
			}
		}
		t.roots = append(t.roots, n)
	}
	sortNodes(t.roots)
	for id, kids := range t.children {
		sortNodes(kids)
		t.children[id] = kids
		t.byID[id].Children = kids
	}
	return t
}

func sortNodes(nodes []*Node) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Name != nodes[j].Name {
			return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
		}
		return nodes[i].ID < nodes[j].ID
	})
}

func (t *Tree) Roots() []*Node { return t.roots }

func (t *Tree) Node(id uint) *Node {
	if t == nil {
		return nil
	}
	return t.byID[id]
}

func (t *Tree) Children(id uint) []*Node {
	if t == nil {
		return nil
	}
	return t.children[id]
}

func (t *Tree) Descendants(id uint) []*Node {
	var out []*Node
	var walk func(uint)
	walk = func(x uint) {
		for _, c := range t.children[x] {
			out = append(out, c)
			walk(c.ID)
		}
	}
	walk(id)
	return out
}

func (t *Tree) SubtreeIDs(id uint) []uint {
	out := []uint{id}
	for _, d := range t.Descendants(id) {
		out = append(out, d.ID)
	}
	return out
}

func (t *Tree) Ancestors(id uint) []*Node {
	var chain []*Node
	n := t.byID[id]
	for n != nil && n.ParentID != nil {
		p := t.byID[*n.ParentID]
		if p == nil {
			break
		}
		chain = append([]*Node{p}, chain...)
		n = p
	}
	return chain
}

func (t *Tree) Depth(id uint) int { return len(t.Ancestors(id)) }

func (t *Tree) PathNames(id uint) []string {
	var out []string
	for _, a := range t.Ancestors(id) {
		out = append(out, a.Name)
	}
	if n := t.byID[id]; n != nil {
		out = append(out, n.Name)
	}
	return out
}

func (t *Tree) PathIDs(id uint) []uint {
	var out []uint
	for _, a := range t.Ancestors(id) {
		out = append(out, a.ID)
	}
	if n := t.byID[id]; n != nil {
		out = append(out, n.ID)
	}
	return out
}

func (t *Tree) PathSlug(id uint) string {
	var parts []string
	for _, a := range t.Ancestors(id) {
		parts = append(parts, a.Slug)
	}
	if n := t.byID[id]; n != nil {
		parts = append(parts, n.Slug)
	}
	return strings.Join(parts, "/")
}

func (t *Tree) IsDescendant(ancestor, candidate uint) bool {
	for _, a := range t.Ancestors(candidate) {
		if a.ID == ancestor {
			return true
		}
	}
	return false
}

func (t *Tree) SubtreeHeight(id uint) int {
	h := 1
	for _, c := range t.children[id] {
		if ch := t.SubtreeHeight(c.ID) + 1; ch > h {
			h = ch
		}
	}
	return h
}

func (t *Tree) ResolveBySlugPath(path string) *Node {
	parts := strings.Split(strings.Trim(strings.TrimSpace(path), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return nil
	}
	level := t.roots
	var cur *Node
	for _, p := range parts {
		cur = nil
		for _, n := range level {
			if n.Slug == p {
				cur = n
				break
			}
		}
		if cur == nil {
			return nil
		}
		level = t.children[cur.ID]
	}
	return cur
}

func (t *Tree) ValidateMove(ctx context.Context, teamID uint, newParent *uint) ([]uint, error) {
	n := t.byID[teamID]
	if n == nil {
		return nil, notFoundError(ctx, "team not found", "3c1d2e4f-5a6b-4c7d-8e9f-0a1b2c3d4e51")
	}
	if newParent == nil {
		return []uint{}, nil
	}
	if *newParent == teamID {
		return nil, validationError(ctx, "a team cannot be its own parent", "7f6e5d4c-3b2a-4190-8f7e-6d5c4b3a2f62")
	}
	p := t.byID[*newParent]
	if p == nil {
		return nil, notFoundError(ctx, "parent team not found", "a9b8c7d6-e5f4-4321-9a8b-7c6d5e4f3a73")
	}
	if p.OrganizationID != n.OrganizationID {
		return nil, notFoundError(ctx, "parent team not found", "c5d4e3f2-a1b0-4987-8c7d-6e5f4a3b2c84")
	}
	if p.IsArchived() {
		return nil, validationError(ctx, "the parent team is archived", "e1f2a3b4-c5d6-4e7f-8a9b-0c1d2e3f4a95")
	}
	if t.IsDescendant(teamID, *newParent) {
		return nil, validationError(ctx, "a team cannot be moved under one of its own sub-teams", "2b3c4d5e-6f7a-4b8c-9d0e-1f2a3b4c5d06")
	}
	ancestors := append(t.PathIDs(*newParent)[:0:0], t.PathIDs(*newParent)...)
	if len(ancestors)+t.SubtreeHeight(teamID) > MaxDepth {
		return nil, validationError(ctx, "the structure would be deeper than 5 levels", "8c9d0e1f-2a3b-4c5d-8e6f-7a8b9c0d1e17")
	}
	return ancestors, nil
}
