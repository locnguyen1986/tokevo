package capture

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

const (
	importPageRows      = 100
	importMetadataRows  = 500
	importBatchRows     = 25
	importBatchBytes    = 4 << 20
	importStagedMax     = 500
	importStallAfter    = 10 * time.Minute
	importMaxRateWait   = 10 * time.Minute
	importMaxRateWaits  = 30
	importMaxRetries    = 5
	importMaxPages      = 20_000
	importMaxDuration   = 24 * time.Hour
	importFieldsCore    = "core"
	importFieldsNoText  = "core,basic,time,model,usage,trace_context"
	importFieldsAll     = importFieldsNoText + ",io"
	importGrowAfter     = 3
	importRoomPoll      = 2 * time.Second
	importStageAttempts = 3
)

var (
	errImportShutdown = errors.New("capture import: server is stopping")
	errImportGone     = errors.New("capture import: no longer running")
)

type Importer struct {
	svc    *Service
	reader LangfuseReader
	log    zerolog.Logger
	now    func() time.Time
	sleep  func(context.Context, time.Duration) error

	mu      sync.Mutex
	running map[string]context.CancelCauseFunc
	stopped bool
	wg      sync.WaitGroup
}

func NewImporter(svc *Service, reader LangfuseReader, log zerolog.Logger) *Importer {
	return &Importer{svc: svc, reader: reader, log: log.With().Str("component", "capture-import").Logger(),
		now: func() time.Time { return time.Now().UTC() }, sleep: sleepFor, running: map[string]context.CancelCauseFunc{}}
}

func sleepFor(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Importer) Start() {}

func (m *Importer) Stop() {
	m.mu.Lock()
	m.stopped = true
	for _, cancel := range m.running {
		cancel(errImportShutdown)
	}
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *Importer) repo() (ImportRepository, error) {
	r, ok := m.svc.repo.(ImportRepository)
	if !ok || r == nil || !m.svc.Available() {
		return nil, invalid("data capture is not available on this deployment")
	}
	return r, nil
}

func importDecision(p policyEntry) Decision {
	settings := p.settings
	settings.RequireTag = false
	return Decide(p.featOn, settings, p.hasDest, "", false)
}

func (m *Importer) ready(ctx context.Context, orgID uint) (Decision, error) {
	p, err := m.svc.loadPolicy(ctx, orgID)
	if err != nil {
		return Decision{}, err
	}
	d := importDecision(p)
	if !d.Capture {
		return Decision{}, invalid("data capture is off for this organization; turn it on before you import")
	}
	if _, err := m.svc.StoreFor(ctx, orgID, d.Destination); err != nil {
		return Decision{}, invalid("the capture storage is not available, so nothing can be imported")
	}
	return d, nil
}

func (m *Importer) Preview(ctx context.Context, orgID uint, req ImportRequest) (ImportPreview, error) {
	if _, err := m.repo(); err != nil {
		return ImportPreview{}, err
	}
	now := m.now()
	req, err := req.normalize(now, m.svc.cfg.AllowPrivateEndpoints)
	if err != nil {
		return ImportPreview{}, err
	}
	d, err := m.ready(ctx, orgID)
	if err != nil {
		return ImportPreview{}, err
	}
	out := ImportPreview{From: req.From, To: req.To, ReadFrom: req.readFrom(now, d.Settings.RetentionDays),
		RetentionDays: d.Settings.RetentionDays, Mode: d.Mode, Redact: d.Settings.Redact, MaxRecords: MaxImportRecords}
	ctx, cancel := context.WithTimeout(ctx, previewBudget)
	defer cancel()
	if out.Count, out.CountComplete, err = m.count(ctx, req.Access, out.ReadFrom, req.To); err != nil {
		return ImportPreview{}, err
	}
	if out.Expired, out.ExpiredComplete, err = m.count(ctx, req.Access, req.From, out.ReadFrom); err != nil {
		if langfuseCode(err) != LangfuseLimited && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ImportPreview{}, err
		}
		out.Expired, out.ExpiredComplete = 0, false
	}
	return out, nil
}

func (m *Importer) count(ctx context.Context, access LangfuseAccess, from, to time.Time) (n int, complete bool, err error) {
	if !to.After(from) {
		return 0, true, nil
	}
	cursor := ""
	for i := 0; i < previewPages; i++ {
		page, err := m.reader.Observations(ctx, access, LangfuseQuery{From: from, To: to, Cursor: cursor, Limit: previewPageRows, Fields: importFieldsCore})
		if err != nil {
			if i > 0 && (langfuseCode(err) == LangfuseLimited || ctx.Err() != nil) {
				return n, false, nil
			}
			return n, false, err
		}
		n += len(page.Rows)
		if page.Cursor == "" {
			return n, true, nil
		}
		if page.Cursor == cursor {
			return n, false, &LangfuseError{Code: LangfuseBadAnswer}
		}
		cursor = page.Cursor
	}
	return n, false, nil
}

func (m *Importer) Create(ctx context.Context, orgID uint, by *uint, req ImportRequest) (Import, error) {
	repo, err := m.repo()
	if err != nil {
		return Import{}, err
	}
	now := m.now()
	if req, err = req.normalize(now, m.svc.cfg.AllowPrivateEndpoints); err != nil {
		return Import{}, err
	}
	d, err := m.ready(ctx, orgID)
	if err != nil {
		return Import{}, err
	}
	if _, err := m.reader.Observations(ctx, req.Access, LangfuseQuery{From: req.From, To: req.To, Limit: 1, Fields: importFieldsCore}); err != nil {
		return Import{}, err
	}
	if err := repo.InterruptStaleImports(ctx, orgID, importStaleAfter); err != nil {
		return Import{}, err
	}
	i := Import{ID: "cim_" + uuid.NewString(), OrganizationID: orgID, Source: SourceLangfuse, BaseURL: req.Access.BaseURL,
		From: req.From, To: req.To, ReadFrom: req.readFrom(now, d.Settings.RetentionDays), State: ImportRunning, CreatedBy: by, CreatedAt: now}

	runCtx, cancel := context.WithCancelCause(context.Background())
	m.mu.Lock()
	if m.stopped || len(m.running) >= MaxImportsAtOnce {
		m.mu.Unlock()
		cancel(nil)
		return Import{}, ErrImportsBusy
	}
	m.running[i.ID] = cancel
	m.wg.Add(1)
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		delete(m.running, i.ID)
		m.mu.Unlock()
		cancel(nil)
		m.wg.Done()
	}
	created, err := repo.CreateImport(ctx, i)
	if err == nil && !created {
		err = ErrImportInProgress
	}
	if err != nil {
		release()
		return Import{}, err
	}
	go func() {
		defer release()
		m.run(runCtx, cancel, repo, i, req.Access)
	}()
	return i, nil
}

func (m *Importer) List(ctx context.Context, orgID uint) ([]Import, error) {
	repo, err := m.repo()
	if err != nil {
		return nil, err
	}
	if err := repo.InterruptStaleImports(ctx, orgID, importStaleAfter); err != nil {
		return nil, err
	}
	rows, err := repo.Imports(ctx, orgID, importListLimit)
	for n := range rows {
		rows[n] = rows[n].described()
	}
	return rows, err
}

func (m *Importer) Get(ctx context.Context, orgID uint, id string) (Import, error) {
	repo, err := m.repo()
	if err != nil {
		return Import{}, err
	}
	if err := repo.InterruptStaleImports(ctx, orgID, importStaleAfter); err != nil {
		return Import{}, err
	}
	i, err := repo.Import(ctx, orgID, id)
	return i.described(), err
}

func (m *Importer) Cancel(ctx context.Context, orgID uint, id string) (Import, error) {
	repo, err := m.repo()
	if err != nil {
		return Import{}, err
	}
	if _, err := repo.Import(ctx, orgID, id); err != nil {
		return Import{}, err
	}
	if _, err := repo.FinishImport(ctx, id, ImportCancelled, ""); err != nil {
		return Import{}, err
	}
	m.mu.Lock()
	if cancel := m.running[id]; cancel != nil {
		cancel(errImportGone)
	}
	m.mu.Unlock()
	return m.Get(ctx, orgID, id)
}

type importFailure struct{ code string }

func (e importFailure) Error() string { return "capture import: " + e.code }

func (m *Importer) run(ctx context.Context, cancel context.CancelCauseFunc, repo ImportRepository, i Import, access LangfuseAccess) {
	ctx, stop := context.WithTimeoutCause(ctx, importMaxDuration, importFailure{importTooLong})
	defer stop()
	beat := make(chan struct{})
	go func() {
		defer close(beat)
		m.heartbeat(ctx, cancel, repo, i.ID)
	}()
	r := &importRun{m: m, repo: repo, i: i, access: access}
	err := r.safely(ctx)
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	r.access = LangfuseAccess{}
	stop()
	<-beat

	done, finish := context.WithTimeout(context.Background(), 10*time.Second)
	defer finish()
	if saveErr := repo.SaveImportProgress(done, i.ID, r.counts, nil); saveErr != nil {
		m.log.Warn().Err(saveErr).Str("import", i.ID).Msg("capture import counts not saved")
	}
	state, code := ImportDone, ""
	var failure importFailure
	switch {
	case err == nil:
	case errors.Is(err, errImportGone):
		m.log.Info().Str("import", i.ID).Uint("org", i.OrganizationID).Int("imported", r.counts.Imported).Msg("capture import stopped")
		return
	case errors.Is(err, errImportShutdown):
		state, code = ImportInterrupted, importInterrupted
	case errors.As(err, &failure):
		state, code = ImportFailed, failure.code
	default:
		state, code = ImportFailed, langfuseCode(err)
	}
	if _, finishErr := repo.FinishImport(done, i.ID, state, code); finishErr != nil {
		m.log.Warn().Err(finishErr).Str("import", i.ID).Msg("capture import state not saved")
	}
	m.log.Info().Str("import", i.ID).Uint("org", i.OrganizationID).Str("state", state).Str("code", code).
		Int("imported", r.counts.Imported).Int("already_stored", r.counts.AlreadyStored).Msg("capture import finished")
}

func (m *Importer) heartbeat(ctx context.Context, cancel context.CancelCauseFunc, repo ImportRepository, id string) {
	t := time.NewTicker(importHeartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if alive, err := repo.TouchImport(ctx, id); err == nil && !alive {
			cancel(errImportGone)
			return
		}
	}
}

type importRun struct {
	m      *Importer
	repo   ImportRepository
	i      Import
	access LangfuseAccess
	counts ImportCounts
	limit  int
	good   int
}

func (r *importRun) safely(ctx context.Context) (err error) {
	defer func() {
		if p := recover(); p != nil {
			r.m.log.Error().Interface("panic", p).Str("import", r.i.ID).Msg("capture import panicked")
			err = importFailure{importInternal}
		}
	}()
	return r.pages(ctx)
}

func (r *importRun) pages(ctx context.Context) error {
	if !r.i.To.After(r.i.ReadFrom) {
		return nil
	}
	cursor := ""
	for n := 0; n < importMaxPages; n++ {
		decision, prefix, bucket, err := r.decide(ctx)
		if err != nil {
			return err
		}
		if err := r.waitForRoom(ctx); err != nil {
			return err
		}
		page, whole, err := r.fetch(ctx, cursor, decision.Mode == ModeFull)
		if err != nil {
			return err
		}
		if !whole {
			decision.Mode, decision.ContentOmitted = ModeMetadataOnly, true
			r.counts.ContentTooLarge += len(page.Rows)
		}
		if err := r.store(ctx, page, decision, prefix, bucket); err != nil {
			return err
		}
		if r.counts.Imported >= MaxImportRecords && (page.Cursor != "" || r.counts.LimitReached) {
			r.counts.LimitReached = true
			return nil
		}
		if page.Cursor == "" {
			return nil
		}
		if page.Cursor == cursor {
			return &LangfuseError{Code: LangfuseBadAnswer}
		}
		cursor = page.Cursor
		if err := r.repo.SaveImportProgress(ctx, r.i.ID, r.counts, nil); err != nil {
			r.m.log.Warn().Err(err).Str("import", r.i.ID).Msg("capture import progress not saved")
		}
	}
	r.counts.LimitReached = true
	return nil
}

func (r *importRun) decide(ctx context.Context) (d Decision, prefix, bucket string, err error) {
	var p policyEntry
	if err = r.retry(ctx, func() (e error) { p, e = r.m.svc.loadPolicy(ctx, r.i.OrganizationID); return e }); err != nil {
		return d, "", "", importFailure{importInternal}
	}
	if d = importDecision(p); !d.Capture {
		return d, "", "", importFailure{importCaptureOff}
	}
	if d.Destination == DestinationOrg {
		return d, p.dest.prefix, p.dest.bucket, nil
	}
	store := r.m.svc.stores.Platform()
	if store == nil {
		return d, "", "", importFailure{importStorage}
	}
	return d, store.Prefix(), store.Bucket(), nil
}

func (r *importRun) retry(ctx context.Context, do func() error) error {
	var err error
	for n := 1; n <= importStageAttempts; n++ {
		if err = do(); err == nil || ctx.Err() != nil {
			return err
		}
		if n < importStageAttempts {
			if sleepErr := r.m.sleep(ctx, time.Duration(n)*time.Second); sleepErr != nil {
				return sleepErr
			}
		}
	}
	return err
}

func (r *importRun) waitForRoom(ctx context.Context) error {
	var waited time.Duration
	lowest := int64(-1)
	for {
		staged, err := r.repo.StagedCount(ctx, r.i.OrganizationID)
		if err == nil && staged < importStagedMax && !r.m.svc.outboxFull.Load() {
			return nil
		}
		if err == nil && (lowest < 0 || staged < lowest) {
			lowest, waited = staged, 0
		}
		if waited >= importStallAfter {
			return importFailure{importStalled}
		}
		if err := r.m.sleep(ctx, importRoomPoll); err != nil {
			return err
		}
		waited += importRoomPoll
	}
}

func (r *importRun) fetch(ctx context.Context, cursor string, text bool) (page LangfusePage, whole bool, err error) {
	top, fields := importPageRows, importFieldsAll
	if !text {
		top, fields = importMetadataRows, importFieldsNoText
	}
	if r.limit == 0 || r.limit > top {
		r.limit = top
	}
	whole = true
	waits, failures := 0, 0
	for {
		page, err = r.m.reader.Observations(ctx, r.access, LangfuseQuery{From: r.i.ReadFrom, To: r.i.To, Cursor: cursor, Limit: r.limit, Fields: fields})
		if err == nil {
			if r.good++; r.good >= importGrowAfter && r.limit < top {
				r.limit, r.good = min(r.limit*2, top), 0
			}
			return page, whole, nil
		}
		if ctx.Err() != nil {
			return page, whole, ctx.Err()
		}
		r.good = 0
		var le *LangfuseError
		if !errors.As(err, &le) {
			return page, whole, err
		}
		switch le.Code {
		case LangfuseLimited:
			if waits++; waits > importMaxRateWaits || le.RetryAfter > importMaxRateWait {
				return page, whole, err
			}
			wait := max(le.RetryAfter, time.Second)
			until := r.m.now().Add(wait)
			_ = r.repo.SaveImportProgress(ctx, r.i.ID, r.counts, &until)
			if err := r.m.sleep(ctx, wait); err != nil {
				return page, whole, err
			}
		case LangfuseTooLarge:
			switch {
			case r.limit > 1:
				r.limit /= 2
			case whole && text:
				whole, fields = false, importFieldsNoText
			default:
				return page, whole, err
			}
		case LangfuseUnavailable:
			if failures++; failures > importMaxRetries {
				return page, whole, err
			}
			r.limit = max(r.limit/2, 1)
			if err := r.m.sleep(ctx, time.Duration(1<<failures)*time.Second); err != nil {
				return page, whole, err
			}
		default:
			return page, whole, err
		}
	}
}

func (r *importRun) store(ctx context.Context, page LangfusePage, d Decision, prefix, bucket string) error {
	r.counts.SkippedUnreadable += page.Unreadable
	ids := make([]string, 0, len(page.Rows))
	fresh := map[string]LangfuseObservation{}
	for _, o := range page.Rows {
		if o.ID == "" || o.StartTime.IsZero() || (o.Type != "" && o.Type != langfuseGeneration) {
			r.counts.SkippedUnreadable++
			continue
		}
		if !o.recordedAt().AddDate(0, 0, d.Settings.RetentionDays).After(r.m.now()) {
			r.counts.SkippedRetention++
			continue
		}
		id := langfuseExecutionID(r.i.OrganizationID, o)
		if _, twice := fresh[id]; twice {
			r.counts.AlreadyStored++
			continue
		}
		fresh[id] = o
		ids = append(ids, id)
	}
	var stored map[string]bool
	if err := r.retry(ctx, func() (e error) { stored, e = r.repo.StoredExecutions(ctx, r.i.OrganizationID, ids); return e }); err != nil {
		return err
	}
	var batch []Built
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := r.retry(ctx, func() error { return r.m.svc.repo.InsertOutbox(ctx, batch) }); err != nil {
			return err
		}
		r.m.svc.metrics.Staged.Add(int64(len(batch)))
		r.counts.Imported += len(batch)
		batch, size = nil, 0
		return nil
	}
	for _, id := range ids {
		if stored[id] {
			r.counts.AlreadyStored++
			continue
		}
		if r.counts.Imported+len(batch) >= MaxImportRecords {
			r.counts.LimitReached = true
			break
		}
		built, err := Build(langfuseEvent(r.i.OrganizationID, id, fresh[id], d), prefix, bucket)
		if err != nil {
			r.counts.SkippedUnreadable++
			continue
		}
		batch = append(batch, built)
		if size += len(built.Payload) + len(built.Sidecar); len(batch) >= importBatchRows || size >= importBatchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}
