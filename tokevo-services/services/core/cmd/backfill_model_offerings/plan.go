package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/lib/pq"

	"tokevo/core/internal/domain/catalog/catalogadmin"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
)

type tables struct{ schema string }

func (t tables) pm() string  { return t.schema + ".provider_models" }
func (t tables) mc() string  { return t.schema + ".model_catalogs" }
func (t tables) oc() string  { return t.schema + ".offering_costs" }
func (t tables) msp() string { return t.schema + ".model_sell_prices" }
func (t tables) pv() string  { return t.schema + ".providers" }

type row struct {
	id            uint
	kind          string
	catalogID     *uint
	catalogAlive  bool
	pricing       domainmodel.Pricing
	pricingSource string
	active        bool
	position      *int
	displayName   string
	backfilled    bool
	routable      bool
}

func (r row) priced() bool { return len(r.pricing.Lines) > 0 }

type keyState struct {
	key    string
	rows   []row
	locked map[uint]bool
}

var errCatalogsMoved = errors.New("a row of the key changed model while the key was being locked")

func lockCatalogs(ctx context.Context, tx *sql.Tx, t tables, key string, prelocked bool) (map[uint]bool, error) {
	wait := ""
	if prelocked {
		wait = " NOWAIT"
	}
	return lockCatalogIDs(ctx, tx, fmt.Sprintf(`
		SELECT id FROM %s
		 WHERE public_id = $1
		    OR id IN (SELECT model_catalog_id FROM %s WHERE model_public_id = $1 AND deleted_at IS NULL)
		 ORDER BY id
		   FOR UPDATE%s`, t.mc(), t.pm(), wait), key)
}

func lockAllCatalogs(ctx context.Context, tx *sql.Tx, t tables) error {
	_, err := lockCatalogIDs(ctx, tx, fmt.Sprintf(`SELECT id FROM %s ORDER BY id FOR UPDATE`, t.mc()))
	return err
}

func lockCatalogIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) (map[uint]bool, error) {
	rs, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	locked := map[uint]bool{}
	for rs.Next() {
		var id uint
		if err := rs.Scan(&id); err != nil {
			return nil, err
		}
		locked[id] = true
	}
	return locked, rs.Err()
}

func (k keyState) unprocessed() bool {
	return !slices.ContainsFunc(k.rows, func(r row) bool { return r.backfilled })
}

func (k keyState) processed() bool {
	return !slices.ContainsFunc(k.rows, func(r row) bool { return !r.backfilled })
}

func loadKey(ctx context.Context, tx *sql.Tx, t tables, key string, prelocked bool) (keyState, error) {
	locked, err := lockCatalogs(ctx, tx, t, key, prelocked)
	if err != nil {
		return keyState{}, err
	}
	k, err := loadRows(ctx, tx, t, key)
	if err != nil {
		return keyState{}, err
	}
	k.locked = locked
	for _, r := range k.rows {
		if r.catalogID != nil && !locked[*r.catalogID] {
			return keyState{}, errCatalogsMoved
		}
	}
	return k, nil
}

func loadRows(ctx context.Context, tx *sql.Tx, t tables, key string) (keyState, error) {
	rs, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT pm.id, pm.provider_id, pm.kind, pm.model_catalog_id, mc.id IS NOT NULL, pm.pricing, pm.pricing_source,
		       pm.active, pm.paused_at, pm.route_position, pm.model_display_name,
		       pm.offerings_backfilled_at IS NOT NULL, COALESCE(p.active, false)
		  FROM %s pm
		  LEFT JOIN %s mc ON mc.id = pm.model_catalog_id AND mc.deleted_at IS NULL
		  LEFT JOIN %s p ON p.id = pm.provider_id AND p.deleted_at IS NULL
		 WHERE pm.model_public_id = $1 AND pm.deleted_at IS NULL
		 ORDER BY pm.id
		   FOR UPDATE OF pm`, t.pm(), t.mc(), t.pv()), key)
	if err != nil {
		return keyState{}, err
	}
	defer rs.Close()
	k := keyState{key: key}
	var offerings []*domainmodel.ProviderModel
	providerActive := map[uint]bool{}
	for rs.Next() {
		var r row
		var providerID uint
		var catalogID sql.NullInt64
		var position sql.NullInt64
		var pausedAt sql.NullTime
		var pricing []byte
		var active bool
		if err := rs.Scan(&r.id, &providerID, &r.kind, &catalogID, &r.catalogAlive, &pricing, &r.pricingSource,
			&r.active, &pausedAt, &position, &r.displayName, &r.backfilled, &active); err != nil {
			return keyState{}, err
		}
		providerActive[providerID] = active
		pm := &domainmodel.ProviderModel{ID: r.id, ProviderID: providerID, Active: r.active}
		if pausedAt.Valid {
			pm.PausedAt = &pausedAt.Time
		}
		offerings = append(offerings, pm)
		if catalogID.Valid {
			id := uint(catalogID.Int64) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
			r.catalogID = &id
		}
		if position.Valid {
			p := int(position.Int64)
			r.position = &p
		}
		if len(pricing) > 0 {
			_ = json.Unmarshal(pricing, &r.pricing)
		}
		k.rows = append(k.rows, r)
	}
	if err := rs.Err(); err != nil {
		return keyState{}, err
	}
	for _, pm := range catalogadmin.EligibleOfferings(offerings, providerActive) {
		k.rows[slices.IndexFunc(k.rows, func(r row) bool { return r.id == pm.ID })].routable = true
	}
	return k, nil
}

func rank(rows []row) []row {
	remaining := slices.Clone(rows)
	sort.Slice(remaining, func(i, j int) bool { return remaining[i].id < remaining[j].id })
	out := make([]row, 0, len(rows))
	for len(remaining) > 0 {
		candidates := make([]*domainmodel.ProviderModel, len(remaining))
		for i, r := range remaining {
			candidates[i] = &domainmodel.ProviderModel{ID: r.id, Kind: domainmodel.ProviderKind(r.kind), Pricing: r.pricing}
		}
		pick := routingcost.LegacySelect(candidates)
		i := slices.Index(candidates, pick)
		out = append(out, remaining[i])
		remaining = slices.Delete(remaining, i, i+1)
	}
	return out
}

func borrowedMax(rows []row) domainmodel.Pricing {
	byUnit := map[domainmodel.PriceUnit]domainmodel.PriceLine{}
	for _, r := range rows {
		if !r.active {
			continue
		}
		for _, l := range r.pricing.Lines {
			if prior, seen := byUnit[l.Unit]; !seen || l.Amount > prior.Amount {
				byUnit[l.Unit] = l
			}
		}
	}
	out := domainmodel.Pricing{Lines: make([]domainmodel.PriceLine, 0, len(byUnit))}
	for _, l := range byUnit {
		out.Lines = append(out.Lines, l)
	}
	sort.Slice(out.Lines, func(i, j int) bool { return out.Lines[i].Unit < out.Lines[j].Unit })
	return out
}

func samePrice(a, b domainmodel.Pricing) bool {
	return domainmodel.PricingHash(a.Lines) == domainmodel.PricingHash(b.Lines)
}

func priceJSON(p domainmodel.Pricing) string {
	if p.Lines == nil {
		p.Lines = []domainmodel.PriceLine{}
	}
	raw, _ := json.Marshal(p)
	return string(raw)
}

type catalogRef struct {
	id       uint
	publicID string
}

func (c catalogRef) valid() bool { return c.id != 0 || c.publicID != "" }

func (c catalogRef) expr(t tables, n int) string {
	if c.id != 0 {
		return fmt.Sprintf("$%d::integer", n)
	}
	return fmt.Sprintf("(SELECT id FROM %s WHERE public_id = $%d)", t.mc(), n)
}

func (c catalogRef) arg() any {
	if c.id != 0 {
		return int64(c.id) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	return c.publicID
}

func (c catalogRef) String() string {
	if c.id != 0 {
		return fmt.Sprintf("model %d", c.id)
	}
	return fmt.Sprintf("model %q (new)", c.publicID)
}

const maxCatalogPublicID = 64

func fitsCatalogPublicID(key string) bool {
	return utf8.RuneCountInString(key) <= maxCatalogPublicID
}

func resolveCatalog(ctx context.Context, tx *sql.Tx, t tables, k keyState, unlinked []row, out io.Writer) (catalogRef, []op, error) {
	if len(unlinked) == 0 {
		return catalogRef{}, nil, nil
	}
	if !fitsCatalogPublicID(k.key) {
		fmt.Fprintf(out, "note: %s: the routing name is longer than a model id (%d characters); %d row(s) with no model stay unlinked and get no sell price\n",
			k.key, maxCatalogPublicID, len(unlinked))
		return catalogRef{}, nil, nil
	}
	var id uint
	var active sql.NullBool
	var deleted bool
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT id, active, deleted_at IS NOT NULL FROM %s WHERE public_id = $1`, t.mc()), k.key).Scan(&id, &active, &deleted)
	var ref catalogRef
	var ops []op
	switch {
	case err == sql.ErrNoRows:
		ref = catalogRef{publicID: k.key}
		name := unlinked[0].displayName
		if name == "" {
			name = k.key
		}
		params, _ := json.Marshal(domainmodel.SupportedParameters{})
		arch, _ := json.Marshal(domainmodel.Architecture{})
		ops = append(ops, op{
			desc: fmt.Sprintf("create live model %q", k.key),
			sql: fmt.Sprintf(`INSERT INTO %s (public_id, model_display_name, supported_parameters, architecture, active, lifecycle)
			                  VALUES ($1, $2, $3, $4, true, 'live')`, t.mc()),
			args: []any{k.key, name, string(params), string(arch)},
		})
	case err != nil:
		return catalogRef{}, nil, err
	case !k.locked[id]:
		return catalogRef{}, nil, errCatalogsMoved
	case deleted || (active.Valid && !active.Bool):
		fmt.Fprintf(out, "note: %s: model %d is deleted or inactive; %d row(s) with no model stay unlinked and get no sell price\n",
			k.key, id, len(unlinked))
		return catalogRef{}, nil, nil
	default:
		ref = catalogRef{id: id}
	}
	for _, r := range unlinked {
		ops = append(ops, op{
			desc: fmt.Sprintf("link offering %d to %s", r.id, ref),
			sql:  fmt.Sprintf(`UPDATE %s SET model_catalog_id = %s WHERE id = $2`, t.pm(), ref.expr(t, 1)),
			args: []any{ref.arg(), int64(r.id)}, //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
		})
	}
	return ref, ops, nil
}

func groupRows(rows []row, created catalogRef) map[uint]catalogRef {
	refs := map[uint]catalogRef{}
	for _, r := range rows {
		switch {
		case r.catalogID != nil && r.catalogAlive:
			refs[r.id] = catalogRef{id: *r.catalogID}
		case r.catalogID == nil && created.valid():
			refs[r.id] = created
		}
	}
	return refs
}

func positionOp(t tables, r row, pos int) op {
	return op{
		desc: fmt.Sprintf("offering %d: route_position %d", r.id, pos),
		sql:  fmt.Sprintf(`UPDATE %s SET route_position = $1 WHERE id = $2`, t.pm()),
		args: []any{pos, int64(r.id)}, //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
}

func markOps(t tables, rows []row) []op {
	var ops []op
	for _, r := range rows {
		if r.backfilled && r.pricingSource == string(domainmodel.PricingSourceManual) {
			continue
		}
		ops = append(ops, op{
			desc: fmt.Sprintf("offering %d: pricing_source manual, backfilled", r.id),
			sql: fmt.Sprintf(`UPDATE %s SET pricing_source = 'manual', offerings_backfilled_at = COALESCE(offerings_backfilled_at, now())
			                   WHERE id = $1`, t.pm()),
			args: []any{int64(r.id)}, //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
		})
	}
	return ops
}

func lifecycleFor(active sql.NullBool, current string) string {
	if !active.Valid || active.Bool {
		return string(domainmodel.LifecycleLive)
	}
	if current == string(domainmodel.LifecycleLive) {
		return string(domainmodel.LifecycleRetired)
	}
	return current
}

func lifecycleOps(ctx context.Context, tx *sql.Tx, t tables, ids []uint) ([]op, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	arr := make([]int64, len(ids))
	for i, id := range ids {
		arr[i] = int64(id) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	rs, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT id, active, lifecycle FROM %s WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY id FOR UPDATE`, t.mc()), pq.Array(arr))
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var ops []op
	for rs.Next() {
		var id uint
		var active sql.NullBool
		var current string
		if err := rs.Scan(&id, &active, &current); err != nil {
			return nil, err
		}
		want := lifecycleFor(active, current)
		if want == current {
			continue
		}
		ops = append(ops, op{
			desc: fmt.Sprintf("model %d: lifecycle %s -> %s", id, current, want),
			sql:  fmt.Sprintf(`UPDATE %s SET lifecycle = $1 WHERE id = $2`, t.mc()),
			args: []any{want, int64(id)},
		})
	}
	return ops, rs.Err()
}

func planLifecycles(ctx context.Context, tx *sql.Tx, t tables) ([]op, error) {
	rs, err := tx.QueryContext(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE deleted_at IS NULL ORDER BY id`, t.mc()))
	if err != nil {
		return nil, err
	}
	var ids []uint
	for rs.Next() {
		var id uint
		if err := rs.Scan(&id); err != nil {
			_ = rs.Close() //nolint:sqlclosecheck // closed on the error path; the success path closes after the loop
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rs.Err(); err != nil {
		_ = rs.Close()
		return nil, err
	}
	if err := rs.Close(); err != nil {
		return nil, err
	}
	return lifecycleOps(ctx, tx, t, ids)
}

func unlinkedRows(rows []row) []row {
	var out []row
	for _, r := range rows {
		if r.catalogID == nil {
			out = append(out, r)
		}
	}
	return out
}

func existingCatalogIDs(refs map[uint]catalogRef) []uint {
	var ids []uint
	for _, ref := range refs {
		if ref.id != 0 && !slices.Contains(ids, ref.id) {
			ids = append(ids, ref.id)
		}
	}
	slices.Sort(ids)
	return ids
}

type keyReport struct {
	models map[catalogRef]modelPricing
}

type modelPricing struct {
	priced         bool
	routablePriced bool
}

func (r *keyReport) note(ref catalogRef, rows []row) {
	if r.models == nil {
		r.models = map[catalogRef]modelPricing{}
	}
	m := r.models[ref]
	m.priced = m.priced || slices.ContainsFunc(rows, row.priced)
	m.routablePriced = m.routablePriced || slices.ContainsFunc(rows, routablePriced)
	r.models[ref] = m
}

func routablePriced(r row) bool { return r.routable && r.priced() }

func planKey(ctx context.Context, tx *sql.Tx, t tables, k keyState, reason string, rep *keyReport, out io.Writer) ([]op, error) {
	maxPos := 0
	var placed, fresh []row
	for _, r := range k.rows {
		if r.position == nil {
			fresh = append(fresh, r)
			continue
		}
		placed = append(placed, r)
		if *r.position > maxPos {
			maxPos = *r.position
		}
	}
	created, ops, err := resolveCatalog(ctx, tx, t, k, unlinkedRows(k.rows), out)
	if err != nil {
		return nil, err
	}
	freshRanked := rank(fresh)
	for i, r := range freshRanked {
		ops = append(ops, positionOp(t, r, maxPos+1+i))
	}
	sort.SliceStable(placed, func(i, j int) bool { return *placed[i].position < *placed[j].position })
	ranked := append(placed, freshRanked...)

	costs, err := planCosts(ctx, tx, t, k.key, ranked, reason, out)
	if err != nil {
		return nil, err
	}
	ops = append(ops, costs...)

	refs := groupRows(k.rows, created)
	sells, err := planSells(ctx, tx, t, k, ranked, refs, reason, rep, out)
	if err != nil {
		return nil, err
	}
	ops = append(ops, sells...)
	for _, r := range k.rows {
		if _, ok := refs[r.id]; !ok && r.catalogID != nil {
			fmt.Fprintf(out, "note: %s: offering %d is linked to a deleted model; no sell price\n", k.key, r.id)
		}
	}

	lc, err := lifecycleOps(ctx, tx, t, existingCatalogIDs(refs))
	if err != nil {
		return nil, err
	}
	ops = append(ops, lc...)
	return append(ops, markOps(t, k.rows)...), nil
}

func planCosts(ctx context.Context, tx *sql.Tx, t tables, key string, rows []row, reason string, out io.Writer) ([]op, error) {
	open, err := openCosts(ctx, tx, t, rows)
	if err != nil {
		return nil, err
	}
	var ops []op
	for _, r := range rows {
		if !r.priced() {
			continue
		}
		source := costSource(r, open[r.id])
		cur, ok := open[r.id][source]
		if ok && samePrice(cur.price, r.pricing) {
			continue
		}
		if ok && source == domainmodel.CostSourceManual {
			fmt.Fprintf(out, "refused: %s: offering %d has an open manual cost %s that differs from its price %s; "+
				"the backfill cannot tell whether it wrote that cost, so it keeps it; set the cost through the manage API\n",
				key, r.id, priceJSON(cur.price), priceJSON(r.pricing))
			continue
		}
		ops = append(ops, costOp(r, source, reason))
	}
	return ops, nil
}

func costSource(r row, open map[domainmodel.CostSource]openCost) domainmodel.CostSource {
	if _, ok := open[domainmodel.CostSourceManual]; ok {
		return domainmodel.CostSourceManual
	}
	_, mirrored := open[domainmodel.CostSourceLegacy]
	if !r.backfilled && !mirrored &&
		domainmodel.NormalizePricingSource(domainmodel.PricingSource(r.pricingSource)) == domainmodel.PricingSourceManual {
		return domainmodel.CostSourceManual
	}
	return domainmodel.CostSourceLegacy
}

func planSells(ctx context.Context, tx *sql.Tx, t tables, k keyState, ranked []row, refs map[uint]catalogRef, reason string, rep *keyReport, out io.Writer) ([]op, error) {
	open, err := openSells(ctx, tx, t, existingCatalogIDs(refs))
	if err != nil {
		return nil, err
	}
	borrowed := borrowedMax(k.rows)
	var order []catalogRef
	groups := map[catalogRef][]row{}
	for _, r := range ranked {
		ref, ok := refs[r.id]
		if !ok {
			continue
		}
		if _, seen := groups[ref]; !seen {
			order = append(order, ref)
		}
		groups[ref] = append(groups[ref], r)
	}
	var ops []op
	for _, ref := range order {
		rows := groups[ref]
		rep.note(ref, rows)
		def, hasDef := open[sellKey{ref.id, 0}]
		if ref.id == 0 || len(def.Lines) == 0 {
			hasDef = false
		}
		if !hasDef {
			if i := slices.IndexFunc(rows, routablePriced); i >= 0 {
				def, hasDef = rows[i].pricing, true
				ops = append(ops, sellOps(ref, nil, def, reason)...)
			}
		}
		for _, r := range rows {
			override, hasOverride := open[sellKey{ref.id, r.id}]
			hasOverride = hasOverride && ref.id != 0
			want, why := r.pricing, reason
			if !r.priced() {
				if len(borrowed.Lines) == 0 {
					if hasOverride {
						ops = append(ops, closeSellOp(ref, r.id, reason+": no active priced offering to borrow from"))
					}
					continue
				}
				want, why = borrowed, reason+": maximum of the model's active priced offerings"
			}
			resolved, found := override, hasOverride
			if !found {
				resolved, found = def, hasDef
			}
			if found && samePrice(resolved, want) {
				continue
			}
			id := r.id
			ops = append(ops, sellOps(ref, &id, want, why)...)
		}
	}
	return ops, nil
}

type sellKey struct {
	catalog  uint
	offering uint
}

func openSells(ctx context.Context, tx *sql.Tx, t tables, catalogIDs []uint) (map[sellKey]domainmodel.Pricing, error) {
	out := map[sellKey]domainmodel.Pricing{}
	if len(catalogIDs) == 0 {
		return out, nil
	}
	arr := make([]int64, len(catalogIDs))
	for i, id := range catalogIDs {
		arr[i] = int64(id) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	rs, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT model_catalog_id, COALESCE(provider_model_id, 0), price FROM %s
		 WHERE model_catalog_id = ANY($1) AND organization_id IS NULL AND superseded_at IS NULL`, t.msp()), pq.Array(arr))
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var k sellKey
		var raw []byte
		if err := rs.Scan(&k.catalog, &k.offering, &raw); err != nil {
			return nil, err
		}
		var p domainmodel.Pricing
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		out[k] = p
	}
	return out, rs.Err()
}

type openCost struct {
	price domainmodel.Pricing
}

func openCosts(ctx context.Context, tx *sql.Tx, t tables, rows []row) (map[uint]map[domainmodel.CostSource]openCost, error) {
	out := map[uint]map[domainmodel.CostSource]openCost{}
	if len(rows) == 0 {
		return out, nil
	}
	arr := make([]int64, len(rows))
	for i, r := range rows {
		arr[i] = int64(r.id) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	rs, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT provider_model_id, source, price
		   FROM %s WHERE provider_model_id = ANY($1) AND superseded_at IS NULL`, t.oc()), pq.Array(arr))
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var id uint
		var source string
		var raw []byte
		var c openCost
		if err := rs.Scan(&id, &source, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &c.price); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[domainmodel.CostSource]openCost{}
		}
		out[id][domainmodel.CostSource(source)] = c
	}
	return out, rs.Err()
}
