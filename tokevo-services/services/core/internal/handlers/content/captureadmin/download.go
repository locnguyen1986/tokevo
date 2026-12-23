package captureadmin

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/content/capture"
)

const (
	adminExportsLink = "v1/admin/active-org/captures/exports/"
	selfExportsLink  = "v1/me/captures/exports/"
	adminRecordsLink = "v1/admin/active-org/captures/records/"
)

func fileLink(base, exportID, name string) string {
	segs := strings.Split(name, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return base + url.PathEscape(exportID) + "/files/" + strings.Join(segs, "/")
}

func serveLinks(e *capture.Export, base string) {
	for i := range e.Files {
		if e.Files[i].Served && e.Files[i].URL == "" {
			e.Files[i].URL = fileLink(base, e.ID, e.Files[i].Name)
		}
	}
}

func serveRawLink(d *capture.Detail, executionID string) {
	if d.RawServed && d.RawURL == "" {
		d.RawURL = adminRecordsLink + url.PathEscape(executionID) + "/raw"
	}
}

func fileNameParam(c *gin.Context) string {
	return strings.TrimPrefix(c.Param("fileName"), "/")
}

const headBytes = 32 << 10

func readHead(r io.Reader, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func writeAttachment(c *gin.Context, name, contentType string, d capture.Download) (status int, aborted bool, err error) {
	defer d.Body.Close()
	head := make([]byte, headBytes)
	n, err := readHead(d.Body, head)
	done := errors.Is(err, io.EOF)
	if done && d.Size >= 0 && int64(n) != d.Size {
		err, done = fmt.Errorf("stored object ended at %d of %d bytes: %w", n, d.Size, io.ErrUnexpectedEOF), false
	}
	if err != nil && !done {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "the stored object could not be read"})
		return http.StatusInternalServerError, false, err
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)})
	if disposition == "" {
		disposition = "attachment"
	}
	hd := c.Writer.Header()
	hd.Set("Content-Type", contentType)
	hd.Set("Content-Disposition", disposition)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "no-store")
	if d.Size >= 0 {
		hd.Set("Content-Length", strconv.FormatInt(d.Size, 10))
	}
	c.Status(http.StatusOK)
	if _, err := c.Writer.Write(head[:n]); err != nil {
		_ = c.Error(err)
		return http.StatusOK, true, err
	}
	if done {
		return http.StatusOK, false, nil
	}
	copied, err := io.Copy(c.Writer, d.Body)
	if err == nil && d.Size >= 0 && int64(n)+copied != d.Size {
		err = fmt.Errorf("stored object ended at %d of %d bytes: %w", int64(n)+copied, d.Size, io.ErrUnexpectedEOF)
	}
	if err != nil {
		_ = c.Error(err)
		return http.StatusOK, true, err
	}
	return http.StatusOK, false, nil
}

func (h *Handler) serveDownload(c *gin.Context, action string, org uint, payload gin.H, name, contentType string, d capture.Download) {
	status, aborted, err := writeAttachment(c, name, contentType, d)
	switch {
	case aborted:
		payload["outcome"] = "aborted"
	case err != nil:
		payload["outcome"] = "failed"
	default:
		payload["outcome"] = "complete"
	}
	h.log(c, action, org, payload, status, err)
	if aborted {
		panic(http.ErrAbortHandler)
	}
}

func exportContentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".gz"):
		return "application/gzip"
	case strings.HasSuffix(name, ".json"):
		return "application/json"
	case strings.HasSuffix(name, ".md"):
		return "text/markdown; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

func (h *Handler) ExportFile(c *gin.Context) {
	org, ok := h.requireOrg(c)
	if !ok {
		return
	}
	id, name := c.Param("exportId"), fileNameParam(c)
	payload := gin.H{"export_id": id, "file": name}
	f, d, err := h.svc.ExportFileDownload(c.Request.Context(), org, id, name)
	if err != nil {
		h.log(c, "capture.export.download", org, payload, statusOf(err), err)
		fail(c, err)
		return
	}
	h.serveDownload(c, "capture.export.download", org, payload, f.Name, exportContentType(f.Name), d)
}

func (h *Handler) SelfExportFile(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	id, name := c.Param("exportId"), fileNameParam(c)
	payload := gin.H{"scope": capture.ExportScopeSelf, "export_id": id, "file": name}
	f, d, err := h.svc.SelfExportFileDownload(c.Request.Context(), org, user, id, name)
	if err != nil {
		h.log(c, "capture.export.download", org, payload, statusOf(err), err)
		fail(c, err)
		return
	}
	h.serveDownload(c, "capture.export.download", org, payload, f.Name, exportContentType(f.Name), d)
}

func (h *Handler) RecordRaw(c *gin.Context) {
	org, ok := h.requireOrg(c)
	if !ok {
		return
	}
	id := c.Param("executionId")
	payload := gin.H{"execution_id": id}
	d, err := h.svc.RecordRawDownload(c.Request.Context(), org, id)
	if err != nil {
		h.log(c, "capture.record.raw", org, payload, statusOf(err), err)
		fail(c, err)
		return
	}
	h.serveDownload(c, "capture.record.raw", org, payload, id+".json", "application/json", d)
}
