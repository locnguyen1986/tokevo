package outcomes

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"time"
	"tokevo/contract"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/responses"
)

// BeginRun godoc
// @Summary Declare a workload run
// @Tags Outcomes
// @Produce json
// @Accept json
// @Param body body outcome.RunInput true "Request"
// @Success 201 {object} outcome.Run
// @Failure 400 {object} responses.ErrorResponse
// @Failure 403 {object} responses.ErrorResponse
// @Router /v1/workload-runs [post]
func (h *Handler) BeginRun(c *gin.Context) {
	a, ok := actorOf(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var in outcome.RunInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid run body"})
		return
	}
	run, err := h.svc.BeginRun(c.Request.Context(), a, in)
	if err != nil {
		responses.HandleError(c, err, "workload run request failed")
		return
	}
	c.JSON(201, run)
}

// ReadRun godoc
// @Summary Read own workload run
// @Tags Outcomes
// @Produce json
// @Param runId path string true "Identifier"
// @Success 200 {object} outcome.RunReport
// @Failure 400 {object} responses.ErrorResponse
// @Failure 403 {object} responses.ErrorResponse
// @Router /v1/workload-runs/{runId} [get]
func (h *Handler) ReadRun(c *gin.Context) {
	a, ok := actorOf(c)
	if !ok {
		return
	}
	run, err := h.svc.ReadRun(c.Request.Context(), a, c.Param("runId"))
	if err != nil {
		responses.HandleError(c, err, "workload run request failed")
		return
	}
	c.JSON(200, run)
}

// EndRun godoc
// @Summary End a workload run
// @Tags Outcomes
// @Produce json
// @Param runId path string true "Identifier"
// @Success 200 {object} outcome.RunReport
// @Failure 400 {object} responses.ErrorResponse
// @Failure 403 {object} responses.ErrorResponse
// @Router /v1/workload-runs/{runId}/end [post]
func (h *Handler) EndRun(c *gin.Context) {
	a, ok := actorOf(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var in struct {
		State string `json:"state"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid end-run body"})
		return
	}
	run, err := h.svc.EndRun(c.Request.Context(), a, c.Param("runId"), in.State)
	if err != nil {
		responses.HandleError(c, err, "workload run request failed")
		return
	}
	c.JSON(200, run)
}

func (r *Route) ValidateRun() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Tokevo-Run-Id")
		if id == "" {
			c.Next()
			return
		}
		a, ok := actorOf(c)
		if !ok {
			c.Abort()
			return
		}
		run, err := r.handler.svc.RunForAdmission(c.Request.Context(), a, id)
		if err != nil {
			responses.HandleError(c, err, "workload run request failed")
			c.Abort()
			return
		}
		if run.State != "running" || time.Since(run.StartedAt) > 31*24*time.Hour {
			c.AbortWithStatusJSON(409, gin.H{"error": "run is closed or expired"})
			return
		}
		reached, err := r.handler.svc.RunBudgetReached(c.Request.Context(), run)
		if err != nil {
			responses.HandleError(c, err, "workload run request failed")
			c.Abort()
			return
		}
		if reached {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"type": "error", "error": gin.H{
				"type": "invalid_request_error", "code": "run_budget_reached",
				"message": fmt.Sprintf("This run has reached its budget of $%s. Start a new run, or a run with a higher budget.", run.BudgetUSD.String())}})
			return
		}
		models, err := r.handler.svc.ApprovedModels(c.Request.Context(), a, run.Workload)
		if err != nil {
			responses.HandleError(c, err, "workload policy lookup failed")
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(routingcost.WithApprovedModels(c.Request.Context(), models))
		c.Set("validated_workload_run_id", id)
		c.Next()
	}
}

// Verify godoc
// @Summary Verify outcome acceptance
// @Tags Outcomes
// @Produce json
// @Accept json
// @Param body body outcome.Verification true "Request"
// @Param outcomeId path string true "Identifier"
// @Success 200 {object} outcome.Outcome
// @Failure 400 {object} responses.ErrorResponse
// @Failure 403 {object} responses.ErrorResponse
// @Router /v1/outcomes/{outcomeId}/verify [post]
func (h *Handler) Verify(c *gin.Context) {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || (ar.Principal.APIKeyID != "" && ar.Principal.KeyClass != contract.KeyClassManagement) {
		c.AbortWithStatusJSON(403, gin.H{"error": "verification requires a session or management credential"})
		return
	}

	a, ok := actorOf(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("outcomeId"), 10, 64)
	if err != nil {
		c.JSON(400, gin.H{"error": "invalid outcome ID"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var v outcome.Verification
	if err := c.ShouldBindJSON(&v); err != nil {
		c.JSON(400, gin.H{"error": "invalid verification"})
		return
	}
	o, err := h.svc.Verify(c.Request.Context(), a, id, v)
	if err != nil {
		responses.HandleError(c, err, "outcome verification failed")
		return
	}
	c.JSON(200, o)
}

// ListRuns godoc
// @Summary Runs of the active organization
// @Description The runs that started in the period, newest first, with their metered cost, budget and result. For organization administrators.
// @Tags Outcomes
// @Security BearerAuth
// @Produce json
// @Param start_date query string false "First day (YYYY-MM-DD) or instant (RFC 3339). Default: 30 days ago"
// @Param end_date query string false "Last day, included, or an instant, excluded. Default: now"
// @Param limit query int false "1 to 100, default 50"
// @Param offset query int false "Runs to skip"
// @Success 200 {object} outcome.RunList
// @Failure 400 {object} responses.ErrorResponse
// @Failure 403 {object} responses.ErrorResponse
// @Router /v1/admin/active-org/workload-runs [get]
func (h *Handler) ListRuns(c *gin.Context) {
	a, ok := actorOf(c)
	if !ok {
		return
	}
	now := time.Now().UTC()
	q := outcome.RunListQuery{OrganizationID: a.OrganizationID}
	var startOK, endOK bool
	q.Start, startOK = day(c.Query("start_date"), now.AddDate(0, 0, -30), 0)
	q.End, endOK = day(c.Query("end_date"), now, 24*time.Hour)
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if !startOK || !endOK || limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "start_date and end_date must be YYYY-MM-DD or RFC 3339, limit 1 to 100 and offset 0 or more"})
		return
	}
	q.Limit, q.Offset = limit, offset
	list, err := h.svc.ListRuns(c.Request.Context(), q)
	if err != nil {
		responses.HandleError(c, err, "workload run request failed")
		return
	}
	c.JSON(http.StatusOK, list)
}

func day(raw string, fallback time.Time, dateAdds time.Duration) (time.Time, bool) {
	if raw == "" {
		return fallback, true
	}
	if t, err := time.Parse(time.DateOnly, raw); err == nil {
		return t.Add(dateAdds), true
	}
	t, err := time.Parse(time.RFC3339, raw)
	return t, err == nil
}
