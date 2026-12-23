package capture

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

var ErrPresignUnsupported = errors.New("capture: presigned URLs are not supported by this store")

var ErrStorageIntegrity = errors.New("capture: stored object does not match its recorded size")

type Download struct {
	Body io.ReadCloser
	Size int64
}

func (s *Service) ExportFileDownload(ctx context.Context, orgID uint, id, name string) (ExportFile, Download, error) {
	br, err := s.browse()
	if err != nil {
		return ExportFile{}, Download{}, err
	}
	e, err := br.Export(ctx, orgID, id)
	if err != nil {
		return ExportFile{}, Download{}, err
	}
	return s.exportFile(ctx, orgID, e, name)
}

func (s *Service) SelfExportFileDownload(ctx context.Context, orgID, userID uint, id, name string) (ExportFile, Download, error) {
	e, err := s.selfExport(ctx, orgID, userID, id)
	if err != nil {
		return ExportFile{}, Download{}, err
	}
	return s.exportFile(ctx, orgID, e, name)
}

func (s *Service) exportFile(ctx context.Context, orgID uint, e Export, name string) (ExportFile, Download, error) {
	if e.State != "done" {
		return ExportFile{}, Download{}, ErrNotFound
	}
	for _, f := range e.Files {
		if f.Name != name || f.Key == "" {
			continue
		}
		store, err := s.StoreFor(ctx, orgID, e.StorageProvider)
		if err != nil {
			return ExportFile{}, Download{}, err
		}
		d, err := openServed(ctx, store, f.Key)
		if err != nil {
			return ExportFile{}, Download{}, err
		}
		if f.Bytes > 0 && d.Size >= 0 && d.Size != f.Bytes {
			_ = d.Body.Close()
			return ExportFile{}, Download{}, fmt.Errorf("%w: %s is %d bytes, export recorded %d", ErrStorageIntegrity, f.Name, d.Size, f.Bytes)
		}
		return f, d, nil
	}
	return ExportFile{}, Download{}, ErrNotFound
}

func (s *Service) RecordRawDownload(ctx context.Context, orgID uint, executionID string) (Download, error) {
	br, err := s.browse()
	if err != nil {
		return Download{}, err
	}
	row, err := br.Record(ctx, orgID, executionID)
	if err != nil {
		return Download{}, err
	}
	store, err := s.StoreFor(ctx, orgID, row.StorageProvider)
	if err != nil {
		return Download{}, err
	}
	d, err := openServed(ctx, store, row.ObjectKey)
	if err != nil {
		return Download{}, err
	}
	return gunzipDownload(d)
}

const servedProbeTTL = time.Minute

func openServed(ctx context.Context, store ObjectStore, key string) (Download, error) {
	if _, err := store.Presign(ctx, key, servedProbeTTL); err == nil {
		return Download{}, ErrNotFound
	} else if !errors.Is(err, ErrPresignUnsupported) {
		return Download{}, err
	}
	if o, ok := store.(ObjectOpener); ok {
		body, size, err := o.Open(ctx, key)
		if err != nil {
			return Download{}, err
		}
		return Download{Body: body, Size: size}, nil
	}
	b, err := store.Get(ctx, key)
	if err != nil {
		return Download{}, err
	}
	return Download{Body: io.NopCloser(bytes.NewReader(b)), Size: int64(len(b))}, nil
}

func gunzipDownload(d Download) (Download, error) {
	br := bufio.NewReader(d.Body)
	magic, err := br.Peek(2)
	if err != nil || !IsGzip(magic) {
		_ = d.Body.Close()
		return Download{}, fmt.Errorf("%w: record object is not gzip", ErrStorageIntegrity)
	}
	zr, err := gzip.NewReader(br)
	if err != nil {
		_ = d.Body.Close()
		return Download{}, fmt.Errorf("%w: record gzip header: %w", ErrStorageIntegrity, err)
	}
	return Download{Body: readCloser{Reader: zr, close: func() error {
		zerr := zr.Close()
		if err := d.Body.Close(); err != nil {
			return err
		}
		return zerr
	}}, Size: -1}, nil
}

type readCloser struct {
	io.Reader
	close func() error
}

func (r readCloser) Close() error { return r.close() }
