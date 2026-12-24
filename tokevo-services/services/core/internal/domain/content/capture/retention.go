package capture

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
)

type Retention struct {
	svc      *Service
	interval time.Duration
	log      zerolog.Logger
	stop     chan struct{}
	done     chan struct{}
}

func NewRetention(svc *Service, interval time.Duration, log zerolog.Logger) *Retention {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	return &Retention{svc: svc, interval: interval, log: log.With().Str("component", "capture-retention").Logger(),
		stop: make(chan struct{}), done: make(chan struct{})}
}

func (r *Retention) Start() {
	if !r.svc.Available() {
		close(r.done)
		return
	}
	go func() {
		defer close(r.done)
		t := time.NewTicker(r.interval)
		defer t.Stop()
		for {
			r.Sweep(context.Background(), time.Now())
			select {
			case <-t.C:
			case <-r.stop:
				return
			}
		}
	}()
}

func (r *Retention) Stop() {
	select {
	case <-r.done:
		return
	default:
	}
	close(r.stop)
	<-r.done
}

const sweepPages = 20

func (r *Retention) Sweep(ctx context.Context, now time.Time) (records, blocks int) {
	repo := r.svc.repo
	failedRecords, failedBlocks := 0, 0
	var cursor RecordCursor
	for i := 0; i < sweepPages; i++ {
		rows, err := repo.Expired(ctx, now, cursor, 200)
		if err != nil {
			r.log.Warn().Err(err).Msg("capture retention: listing expired records failed")
			break
		}
		if len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1]
		cursor = RecordCursor{At: last.ExpiresAt, ID: last.ExecutionID}
		gone, failed := r.svc.deleteRecordObjects(ctx, rows)
		failedRecords += failed
		if err := repo.DeleteRecords(ctx, gone); err != nil {
			r.log.Warn().Err(err).Msg("capture retention delete failed")
			break
		}
		records += len(gone)
	}
	var after StoredBlock
	for i := 0; i < sweepPages; i++ {
		stale, err := repo.StaleBlocks(ctx, now, after, 500)
		if err != nil {
			r.log.Warn().Err(err).Msg("capture retention: listing stale blocks failed")
			break
		}
		if len(stale) == 0 {
			break
		}
		after = stale[len(stale)-1]
		stores := r.svc.newStoreCache()
		for _, b := range stale {
			removed, err := r.svc.removeBlock(ctx, stores, b)
			if err != nil {
				failedBlocks++
				r.log.Debug().Err(err).Uint("org", b.OrganizationID).Str("sha256", b.SHA256).Msg("capture block delete failed; kept for the next sweep")
				continue
			}
			if removed {
				blocks++
			}
		}
	}
	sessions, failedSessions, err := r.svc.deleteEmptySessions(ctx, 0, sweepPages)
	if err != nil {
		r.log.Warn().Err(err).Msg("capture retention: deleting empty sessions failed")
	}
	if failed := failedRecords + failedBlocks + failedSessions; failed > 0 {
		r.svc.metrics.RetentionFailures.Add(int64(failed))
		r.log.Warn().Int("records_failed", failedRecords).Int("blocks_failed", failedBlocks).Int("sessions_failed", failedSessions).
			Msg("capture retention: object deletes failed; rows kept for the next sweep")
	}
	if records+blocks+sessions > 0 {
		r.log.Info().Int("records", records).Int("blocks", blocks).Int("sessions", sessions).Msg("capture retention sweep")
	}
	return records, blocks
}

type storeCache struct {
	svc    *Service
	stores map[string]*storeState
}

type storeState struct {
	store ObjectStore
	err   error
	fails int
}

const maxConsecutiveDeleteFailures = 3

func (s *Service) newStoreCache() *storeCache {
	return &storeCache{svc: s, stores: map[string]*storeState{}}
}

func storeKey(orgID uint, provider string) string {
	if provider != DestinationOrg {
		return provider
	}
	return fmt.Sprintf("%s:%d", provider, orgID)
}

func (c *storeCache) get(ctx context.Context, orgID uint, provider string) (*storeState, error) {
	key := storeKey(orgID, provider)
	st, ok := c.stores[key]
	if !ok {
		store, err := c.svc.StoreFor(ctx, orgID, provider)
		st = &storeState{store: store, err: err}
		c.stores[key] = st
	}
	return st, st.err
}

func (c *storeCache) delete(ctx context.Context, orgID uint, provider string, key func(prefix string) string) error {
	st, err := c.get(ctx, orgID, provider)
	if err != nil {
		return err
	}
	if err := deleteObject(ctx, st.store, key(st.store.Prefix())); err != nil {
		if st.fails++; st.fails >= maxConsecutiveDeleteFailures {
			st.err = fmt.Errorf("giving up on this destination for the batch: %w", err)
		}
		return err
	}
	st.fails = 0
	return nil
}

func deleteObject(ctx context.Context, store ObjectStore, key string) error {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := store.Delete(dctx, key); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

func (s *Service) deleteRecordObjects(ctx context.Context, rows []IndexRow) (gone []string, failed int) {
	gone = make([]string, 0, len(rows))
	stores := s.newStoreCache()
	for _, row := range rows {
		key := row.ObjectKey
		if err := stores.delete(ctx, row.OrganizationID, row.StorageProvider, func(string) string { return key }); err != nil {
			failed++
			s.log.Debug().Err(err).Uint("org", row.OrganizationID).Str("key", row.ObjectKey).Msg("capture object delete failed; index row kept")
			continue
		}
		gone = append(gone, row.ExecutionID)
	}
	return gone, failed
}

func decodeB64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
