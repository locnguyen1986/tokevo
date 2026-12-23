package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type bareIDIndex struct {
	loads singleflight.Group

	mu      sync.Mutex
	built   bool
	version uint64
	expires time.Time
	ids     bareIDs
}

type bareIDs struct {
	namespaced   map[string][]string
	unnamespaced map[string]bool
}

func (b bareIDs) candidates(key string) []string {
	if b.unnamespaced[key] {
		return nil
	}
	return scopeToFamilyVendor(key, slices.Clone(b.namespaced[key]))
}

const bareIDIndexLoadTimeout = 5 * time.Second

func (x *bareIDIndex) lookup(ctx context.Context, bare string, now time.Time, load func(context.Context) ([]string, error)) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(bare))
	if key == "" || strings.Contains(key, "/") {
		return nil, nil
	}
	x.mu.Lock()
	ids, observed := x.ids, CatalogVersion()
	fresh := x.built && x.version == observed && now.Before(x.expires)
	x.mu.Unlock()
	if !fresh {
		ch := x.loads.DoChan(strconv.FormatUint(observed, 10), func() (v any, err error) {
			defer func() {
				if r := recover(); r != nil {
					v, err = nil, fmt.Errorf("bare model id index load panicked: %v", r)
				}
			}()
			version := CatalogVersion()
			x.mu.Lock()
			current, done := x.ids, x.built && x.version == version && now.Before(x.expires)
			x.mu.Unlock()
			if done {
				return current, nil
			}
			loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bareIDIndexLoadTimeout)
			defer cancel()
			loaded, err := load(loadCtx)
			if err != nil {
				return nil, err
			}
			built := indexBareIDs(loaded)
			x.mu.Lock()
			if !x.built || version >= x.version {
				x.ids, x.built, x.version, x.expires = built, true, version, now.Add(ResolutionCacheTTL)
			}
			x.mu.Unlock()
			return built, nil
		})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case res := <-ch:
			if res.Err != nil {
				return nil, res.Err
			}
			ids = res.Val.(bareIDs)
		}
	}
	return ids.candidates(key), nil
}

var familyVendors = []struct{ prefix, vendor string }{
	{"claude-", "anthropic"},
	{"jev-", "jev"},
}

func BareIDFamilyVendor(bare string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(bare))
	for _, family := range familyVendors {
		if strings.HasPrefix(key, family.prefix) {
			return family.vendor, true
		}
	}
	return "", false
}

func scopeToFamilyVendor(key string, ids []string) []string {
	vendor, pinned := BareIDFamilyVendor(key)
	if !pinned {
		return ids
	}
	return slices.DeleteFunc(ids, func(id string) bool {
		namespace, _, _ := strings.Cut(id, "/")
		return !strings.EqualFold(namespace, vendor)
	})
}

func indexBareIDs(ids []string) bareIDs {
	b := bareIDs{namespaced: map[string][]string{}, unnamespaced: map[string]bool{}}
	for _, id := range ids {
		if !strings.Contains(id, "/") {
			if id != "" {
				b.unnamespaced[strings.ToLower(id)] = true
			}
			continue
		}
		vendor, model, _ := strings.Cut(id, "/")
		if vendor == "" || model == "" || strings.Contains(model, "/") {
			continue
		}
		key := strings.ToLower(model)
		if !slices.Contains(b.namespaced[key], id) {
			b.namespaced[key] = append(b.namespaced[key], id)
		}
	}
	return b
}

func SingleModelPublicID(rows []*ProviderModel) (string, bool) {
	id := ""
	for _, pm := range rows {
		if pm == nil {
			continue
		}
		if id != "" && pm.ModelPublicID != id {
			return "", false
		}
		id = pm.ModelPublicID
	}
	return id, id != ""
}
