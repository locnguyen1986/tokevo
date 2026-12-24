package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// PurgeIncompleteError reports a purge that removed some records but could
// not delete the objects of others; those index rows are kept, so repeating
// the purge retries exactly them.
type PurgeIncompleteError struct {
	Purged int
	Failed int
}

func (e *PurgeIncompleteError) Error() string {
	return fmt.Sprintf("purge incomplete: %d records deleted, %d kept because their objects could not be deleted", e.Purged, e.Failed)
}

// PurgeScope names the records one purge removes: an organization's, created
// in [From, To), only UserID's when it is set.
type PurgeScope struct {
	OrganizationID uint
	UserID         string
	From, To       time.Time
}

// purgePage is how many records one purge step handles, and purgeReaders how
// many objects it reads at once.
const (
	purgePage    = 200
	purgeReaders = 8
)

// Purge deletes an organization's records in [from, to), only userID's when
// it is set (an agent's backing principal, say), with everything that holds
// their content: records still waiting for upload, the prompt blocks and media
// no other record uses, the objects, and the sessions left without a record.
//
// Content goes before the row that leads to it: a record whose object or
// blocks could not be deleted, or whose blocks could not be checked, keeps its
// row. Any such row makes Purge return *PurgeIncompleteError together with the
// count that was deleted, and repeating the purge retries exactly those.
func (s *Service) Purge(ctx context.Context, orgID uint, userID string, from, to time.Time) (int, error) {
	scope := PurgeScope{OrganizationID: orgID, UserID: userID, From: from, To: to}
	staged, err := s.repo.DeleteStaged(ctx, scope)
	if err != nil {
		return 0, err
	}
	total, failed := int(staged), 0
	inUse := map[string]map[string]bool{} // provider → blocks a kept record uses
	var cursor RecordCursor
	for {
		rows, err := s.repo.RecordsInRange(ctx, orgID, userID, from, to, cursor, purgePage)
		if err != nil {
			return total, err
		}
		if len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1]
		cursor = RecordCursor{At: last.CreatedAt, ID: last.ExecutionID}
		clear, f, err := s.purgeBlocks(ctx, scope, rows, inUse)
		if err != nil {
			return total, err
		}
		failed += f
		gone, f := s.deleteRecordObjects(ctx, clear)
		failed += f
		if err := s.repo.DeleteRecords(ctx, gone); err != nil {
			return total, err
		}
		total += len(gone)
	}
	_, f, err := s.deleteEmptySessions(ctx, orgID, 0)
	if err != nil {
		return total, err
	}
	failed += f
	if failed > 0 {
		s.metrics.RetentionFailures.Add(int64(failed))
		s.log.Warn().Uint("org", orgID).Str("user", userID).Int("purged", total).Int("failed", failed).Msg("capture purge incomplete; index rows kept")
		return total, &PurgeIncompleteError{Purged: total, Failed: failed}
	}
	return total, nil
}

// purgeBlocks deletes the blocks and blobs the given records reference and no
// record outside the scope does. It returns the records that may go now, and
// how many must stay because some of their blocks could not be deleted or
// checked.
func (s *Service) purgeBlocks(ctx context.Context, scope PurgeScope, rows []IndexRow, inUse map[string]map[string]bool) (clear []IndexRow, failed int, err error) {
	byProvider := map[string][]IndexRow{}
	for _, row := range rows {
		byProvider[row.StorageProvider] = append(byProvider[row.StorageProvider], row)
	}
	for provider, group := range byProvider {
		if inUse[provider] == nil {
			inUse[provider] = map[string]bool{}
		}
		store, storeErr := s.StoreFor(ctx, scope.OrganizationID, provider)
		if storeErr != nil {
			failed += len(group)
			s.log.Debug().Err(storeErr).Uint("org", scope.OrganizationID).Str("provider", provider).Msg("capture purge: destination unavailable; index rows kept")
			continue
		}
		reader := newRefReader(store, scope.OrganizationID)
		refs, readErrs := reader.records(ctx, group)
		wanted := map[string]bool{}
		for _, set := range refs {
			for sha := range set {
				if !inUse[provider][sha] {
					wanted[sha] = true
				}
			}
		}
		unresolved, err := s.purgeCandidates(ctx, scope, provider, reader, wanted, inUse[provider])
		if err != nil {
			return nil, 0, err
		}
		for i, row := range group {
			keep := readErrs[i] != nil
			for sha := range refs[i] {
				keep = keep || unresolved[sha]
			}
			if keep {
				failed++
				s.log.Debug().Err(readErrs[i]).Uint("org", row.OrganizationID).Str("key", row.ObjectKey).Msg("capture purge: prompt blocks not resolved; index row kept")
				continue
			}
			clear = append(clear, row)
		}
	}
	return clear, failed, ctx.Err()
}

// refWindowSlack widens a block's first_seen..last_seen window: both are
// transaction start times, so two uploads that overlap can record them out of
// order.
const refWindowSlack = 5 * time.Minute

// purgeCandidates deletes every wanted block no surviving record references,
// adds the referenced ones to inUse, and returns those it could not settle.
//
// Nothing indexes which record uses which block, so the surviving records'
// envelopes are read. A record touches its blocks when it is uploaded, so only
// records uploaded within a block's first_seen..last_seen can use it, and the
// newest of those are read first: a block that is still in use was touched
// last by a record that is still there, or by one just before it.
func (s *Service) purgeCandidates(ctx context.Context, scope PurgeScope, provider string, reader *refReader, wanted, inUse map[string]bool) (map[string]bool, error) {
	unresolved := map[string]bool{}
	shas := make([]string, 0, len(wanted))
	for sha := range wanted {
		shas = append(shas, sha)
	}
	stored, err := s.repo.StoredBlocks(ctx, scope.OrganizationID, provider, shas)
	if err != nil {
		return nil, err
	}
	open := map[string]StoredBlock{}
	for _, b := range stored {
		open[b.SHA256] = b
	}
	var cursor RecordCursor
	for len(open) > 0 {
		var from, to time.Time
		for _, b := range open {
			if from.IsZero() || b.FirstSeen.Before(from) {
				from = b.FirstSeen
			}
			if b.LastSeen.After(to) {
				to = b.LastSeen
			}
		}
		rows, err := s.repo.RecordsOutside(ctx, scope, provider, from.Add(-refWindowSlack), to.Add(refWindowSlack), cursor, purgePage)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1]
		cursor = RecordCursor{At: last.UploadedAt, ID: last.ExecutionID}
		refs, readErrs := reader.records(ctx, rows)
		for i, row := range rows {
			for sha := range refs[i] {
				if _, ok := open[sha]; ok {
					inUse[sha] = true
					delete(open, sha)
				}
			}
			if readErrs[i] == nil {
				continue
			}
			// This record may use any block of its window: keep them all.
			for sha, b := range open {
				if !row.UploadedAt.Before(b.FirstSeen.Add(-refWindowSlack)) && !row.UploadedAt.After(b.LastSeen.Add(refWindowSlack)) {
					unresolved[sha] = true
					delete(open, sha)
				}
			}
		}
	}
	stores := s.newStoreCache()
	for sha, b := range open {
		if _, err := s.removeBlock(ctx, stores, b); err != nil {
			unresolved[sha] = true
			s.log.Debug().Err(err).Uint("org", b.OrganizationID).Str("sha256", sha).Msg("capture purge: block delete failed")
		}
	}
	return unresolved, nil
}

// removeBlock deletes one block's object (or the blob under the same hash) and
// its row, unless an upload touched it since it was read.
func (s *Service) removeBlock(ctx context.Context, stores *storeCache, b StoredBlock) (bool, error) {
	return s.repo.RemoveBlock(ctx, b, func() error {
		if err := stores.delete(ctx, b.OrganizationID, b.StorageProvider,
			func(prefix string) string { return BlockKey(prefix, b.OrganizationID, b.SHA256) }); err != nil {
			return err
		}
		return stores.delete(ctx, b.OrganizationID, b.StorageProvider,
			func(prefix string) string { return BlobKey(prefix, b.OrganizationID, b.SHA256) })
	})
}

// deleteEmptySessions deletes sessions that have no record left, manifest
// first: one organization's, or every organization's when orgID is 0. pages
// bounds the pass; 0 means no bound. A session whose manifest could not be
// deleted keeps its row for the next pass.
func (s *Service) deleteEmptySessions(ctx context.Context, orgID uint, pages int) (deleted, failed int, err error) {
	var after EmptySession
	for i := 0; pages == 0 || i < pages; i++ {
		rows, err := s.repo.EmptySessions(ctx, orgID, after, 200)
		if err != nil {
			return deleted, failed, err
		}
		if len(rows) == 0 {
			break
		}
		after = rows[len(rows)-1]
		stores := s.newStoreCache()
		for _, se := range rows {
			if err := deleteManifest(ctx, stores, se); err != nil {
				failed++
				s.log.Debug().Err(err).Uint("org", se.OrganizationID).Str("session", se.SessionKey).Msg("capture manifest delete failed; session row kept")
				continue
			}
			if err := s.repo.DeleteEmptySession(ctx, se.OrganizationID, se.SessionKey); err != nil {
				return deleted, failed, err
			}
			deleted++
		}
	}
	return deleted, failed, nil
}

func deleteManifest(ctx context.Context, stores *storeCache, se EmptySession) error {
	return stores.delete(ctx, se.OrganizationID, se.StorageProvider, func(prefix string) string {
		if se.ManifestKey != "" {
			return se.ManifestKey
		}
		return ManifestKey(prefix, se.OrganizationID, se.SessionKey)
	})
}

// refReader finds which blocks and blobs stored records reference.
type refReader struct {
	store ObjectStore
	orgID uint

	mu sync.Mutex
	// blobs memoises the blobs each block's content references: the records of
	// a session share almost all of their blocks.
	blobs map[string][]string
}

func newRefReader(store ObjectStore, orgID uint) *refReader {
	return &refReader{store: store, orgID: orgID, blobs: map[string][]string{}}
}

// records reads the references of each row, in order.
func (r *refReader) records(ctx context.Context, rows []IndexRow) ([]map[string]bool, []error) {
	refs, errs := make([]map[string]bool, len(rows)), make([]error, len(rows))
	sem := make(chan struct{}, purgeReaders)
	var wg sync.WaitGroup
	for i := range rows {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			refs[i], errs[i] = r.record(ctx, rows[i].ObjectKey)
		}()
	}
	wg.Wait()
	return refs, errs
}

// record is every block and blob one envelope references, those inside its
// blocks included. An object that is absent or is not an envelope references
// nothing; one that could not be read is an error.
func (r *refReader) record(ctx context.Context, key string) (map[string]bool, error) {
	out := map[string]bool{}
	env, err := r.object(ctx, key)
	if err != nil || env == nil {
		return out, err
	}
	collectBlobRefs(env, out)
	split, ok := storedSplit(env)
	if !ok {
		return out, nil
	}
	for _, ref := range split.refs() {
		out[ref] = true
		inner, err := r.blockBlobs(ctx, ref)
		if err != nil {
			return out, err
		}
		for _, sha := range inner {
			out[sha] = true
		}
	}
	return out, nil
}

func (r *refReader) blockBlobs(ctx context.Context, sha string) ([]string, error) {
	r.mu.Lock()
	known, ok := r.blobs[sha]
	r.mu.Unlock()
	if ok || len(sha) != 64 {
		return known, nil
	}
	v, err := r.object(ctx, BlockKey(r.store.Prefix(), r.orgID, sha))
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	collectBlobRefs(v, set)
	found := make([]string, 0, len(set))
	for ref := range set {
		found = append(found, ref)
	}
	r.mu.Lock()
	r.blobs[sha] = found
	r.mu.Unlock()
	return found, nil
}

func (r *refReader) object(ctx context.Context, key string) (any, error) {
	gctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stored, err := r.store.Get(gctx, key)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := Gunzip(stored)
	if err != nil {
		return nil, nil //nolint:nilerr // not an object this service wrote: it references nothing
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil, nil
	}
	return v, nil
}

// collectBlobRefs adds every hoisted blob v refers to (blobRef).
func collectBlobRefs(v any, out map[string]bool) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			collectBlobRefs(e, out)
		}
	case map[string]any:
		if sha, ok := t["$tokevo_blob"].(string); ok && len(sha) == 64 {
			out[sha] = true
		}
		for _, e := range t {
			collectBlobRefs(e, out)
		}
	}
}
