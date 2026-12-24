package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/invite"
)

type createInviteRequest struct {
	Email string `json:"email"`
	Notes string `json:"notes"`
}

type approveInviteRequest struct {
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Notes     string     `json:"notes,omitempty"`
}

type rejectInviteRequest struct {
	Notes string `json:"notes,omitempty"`
}

type markUsedRequest struct {
	Token string `json:"token"`
}

func handleInviteRoutes(c *gin.Context, authz *authorizer, svc *application.InviteService, serviceTokens *application.ServiceTokenService) bool {
	if svc == nil {
		return false
	}
	path := c.Request.URL.Path
	method := c.Request.Method

	switch path {
	case "/api/auth/internal/invites/approved", "/auth/internal/invites/approved":
		if method != http.MethodGet {
			return false
		}
		handleInternalInviteApproved(c, svc, serviceTokens)
		return true
	case "/api/auth/internal/invites/ensure-approved", "/auth/internal/invites/ensure-approved":
		if method != http.MethodPost {
			return false
		}
		handleInternalEnsureApprovedInvite(c, svc, serviceTokens)
		return true
	case "/api/auth/invites/request", "/auth/invites/request":
		if method != http.MethodPost {
			return false
		}
		handleCreateInviteRequest(c, svc)
		return true
	case "/api/auth/invites/use", "/auth/invites/use":
		if method != http.MethodPost {
			return false
		}
		handleMarkInviteUsed(c, svc)
		return true
	case "/api/auth/admin/invites", "/auth/admin/invites":
		switch method {
		case http.MethodGet:
			handleListInvites(c, authz, svc)
			return true
		}
		return false
	case "/api/auth/admin/invites/pending-count", "/auth/admin/invites/pending-count":
		if method != http.MethodGet {
			return false
		}
		handleCountPendingInvites(c, authz, svc)
		return true
	case "/api/auth/admin/invites/ensure-approved", "/auth/admin/invites/ensure-approved":
		if method != http.MethodPost {
			return false
		}
		handleEnsureApprovedInvite(c, authz, svc)
		return true
	}

	if token, ok := publicInviteTokenFromPath(path); ok && method == http.MethodGet {
		handleValidateInviteToken(c, svc, token)
		return true
	}
	if id, sub, ok := adminInviteIDFromPath(path); ok {
		return handleAdminInviteByID(c, authz, svc, id, sub)
	}
	return false
}

const internalInviteAudience = "tokevo-auth"

func handleInternalInviteApproved(c *gin.Context, svc *application.InviteService, serviceTokens *application.ServiceTokenService) {
	if _, ok := requireServiceToken(c, serviceTokens, internalInviteAudience); !ok {
		return
	}
	email := strings.TrimSpace(c.Query("email"))
	if email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email is required"})
		return
	}
	approved, err := svc.HasApprovedInvite(c.Request.Context(), email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check invite status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"approved": approved})
}

func handleInternalEnsureApprovedInvite(c *gin.Context, svc *application.InviteService, serviceTokens *application.ServiceTokenService) {
	if _, ok := requireServiceToken(c, serviceTokens, internalInviteAudience); !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	row, err := svc.EnsureApproved(c.Request.Context(), req.Email, 0)
	if err != nil {
		status, payload := inviteErrorResponse(err, "failed to ensure approved invite")
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": row.ID, "email": row.Email, "status": string(row.Status)})
}

func handleCreateInviteRequest(c *gin.Context, svc *application.InviteService) {
	var req createInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	created, err := svc.CreateRequest(c.Request.Context(), invite.CreateRequestInput{
		Email: req.Email,
		Notes: req.Notes,
	})
	if err != nil {
		status, payload := inviteErrorResponse(err, "failed to create invite request")
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "invite request submitted",
		"id":      created.ID,
	})
}

func handleValidateInviteToken(c *gin.Context, svc *application.InviteService, token string) {
	row, err := svc.ValidateToken(c.Request.Context(), token)
	if err != nil {
		status, payload := inviteErrorResponse(err, "invalid invite token")
		payload["valid"] = false
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"valid": true, "email": row.Email})
}

func handleMarkInviteUsed(c *gin.Context, svc *application.InviteService) {
	var req markUsedRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "token is required"})
		return
	}
	row, err := svc.MarkUsed(c.Request.Context(), req.Token)
	if err != nil {
		status, payload := inviteErrorResponse(err, "failed to mark invite used")
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": row.ID, "email": row.Email, "status": row.Status})
}

type adminInviteView struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	InviteURL   string     `json:"invite_url,omitempty"`
	RequestedAt time.Time  `json:"requested_at"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	Notes       string     `json:"notes,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func toAdminInviteView(row invite.Invite) adminInviteView {
	v := adminInviteView{
		ID:          row.ID,
		Email:       row.Email,
		Status:      string(row.Status),
		RequestedAt: row.RequestedAt,
		ReviewedAt:  row.ReviewedAt,
		ExpiresAt:   row.ExpiresAt,
		UsedAt:      row.UsedAt,
		Notes:       row.Notes,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
	if row.InviteToken != "" && row.Status == invite.StatusApproved {
		if base := strings.TrimRight(os.Getenv("API_PUBLIC_URL"), "/"); base != "" {
			v.InviteURL = base + "/auth/invite/" + row.InviteToken
		}
	}
	return v
}

func parseIntQuery(c *gin.Context, key string, def int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

func handleListInvites(c *gin.Context, authz *authorizer, svc *application.InviteService) {
	if _, ok := requirePlatformAdmin(c, authz); !ok {
		return
	}
	status := invite.Status(strings.TrimSpace(c.Query("status")))
	rows, err := svc.List(c.Request.Context(), status)
	if err != nil {
		st, payload := inviteErrorResponse(err, "failed to list invites")
		c.JSON(st, payload)
		return
	}

	if search := strings.ToLower(strings.TrimSpace(c.Query("search"))); search != "" {
		filtered := make([]invite.Invite, 0, len(rows))
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.Email), search) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}

	total := len(rows)

	limit := parseIntQuery(c, "limit", 0)
	offset := parseIntQuery(c, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := total
	if limit > 0 && offset+limit < total {
		end = offset + limit
	}

	views := make([]adminInviteView, 0, end-offset)
	for _, r := range rows[offset:end] {
		views = append(views, toAdminInviteView(r))
	}

	c.JSON(http.StatusOK, gin.H{
		"invites":  views,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
		"has_more": end < total,
	})
}

func handleEnsureApprovedInvite(c *gin.Context, authz *authorizer, svc *application.InviteService) {
	caller, ok := requirePlatformAdmin(c, authz)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	row, err := svc.EnsureApproved(c.Request.Context(), req.Email, caller.ID)
	if err != nil {
		status, payload := inviteErrorResponse(err, "failed to ensure approved invite")
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": row.ID, "email": row.Email, "status": string(row.Status)})
}

func handleCountPendingInvites(c *gin.Context, authz *authorizer, svc *application.InviteService) {
	if _, ok := requirePlatformAdmin(c, authz); !ok {
		return
	}
	count, err := svc.CountPending(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to count pending invites"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": count})
}

func handleAdminInviteByID(c *gin.Context, authz *authorizer, svc *application.InviteService, id, sub string) bool {
	switch {
	case sub == "" && c.Request.Method == http.MethodGet:
		if _, ok := requirePlatformAdmin(c, authz); !ok {
			return true
		}
		row, err := svc.GetByID(c.Request.Context(), id)
		if err != nil {
			status, payload := inviteErrorResponse(err, "failed to load invite")
			c.JSON(status, payload)
			return true
		}
		c.JSON(http.StatusOK, gin.H{"data": row})
		return true
	case sub == "" && c.Request.Method == http.MethodDelete:
		if _, ok := requirePlatformAdmin(c, authz); !ok {
			return true
		}
		if err := svc.Delete(c.Request.Context(), id); err != nil {
			status, payload := inviteErrorResponse(err, "failed to delete invite")
			c.JSON(status, payload)
			return true
		}
		c.Status(http.StatusNoContent)
		return true
	case sub == "approve" && c.Request.Method == http.MethodPost:
		caller, ok := requirePlatformAdmin(c, authz)
		if !ok {
			return true
		}
		var req approveInviteRequest
		_ = c.ShouldBindJSON(&req)
		row, err := svc.Approve(c.Request.Context(), id, caller.ID, invite.ApproveInput{
			ExpiresAt: req.ExpiresAt,
			Notes:     req.Notes,
		})
		if err != nil {
			status, payload := inviteErrorResponse(err, "failed to approve invite")
			c.JSON(status, payload)
			return true
		}
		c.JSON(http.StatusOK, gin.H{"data": row})
		return true
	case sub == "reject" && c.Request.Method == http.MethodPost:
		caller, ok := requirePlatformAdmin(c, authz)
		if !ok {
			return true
		}
		var req rejectInviteRequest
		_ = c.ShouldBindJSON(&req)
		row, err := svc.Reject(c.Request.Context(), id, caller.ID, invite.RejectInput{Notes: req.Notes})
		if err != nil {
			status, payload := inviteErrorResponse(err, "failed to reject invite")
			c.JSON(status, payload)
			return true
		}
		c.JSON(http.StatusOK, gin.H{"data": row})
		return true
	}
	return false
}

func inviteErrorResponse(err error, fallback string) (int, gin.H) {
	switch {
	case errors.Is(err, invite.ErrInvalidEmail), errors.Is(err, invite.ErrInvalidStatus):
		return http.StatusBadRequest, gin.H{"error": err.Error()}
	case errors.Is(err, invite.ErrAlreadyExists):
		return http.StatusConflict, gin.H{"error": err.Error()}
	case errors.Is(err, invite.ErrNotFound), errors.Is(err, invite.ErrInvalidToken):
		return http.StatusNotFound, gin.H{"error": err.Error()}
	case errors.Is(err, invite.ErrAlreadyReviewed), errors.Is(err, invite.ErrAlreadyUsed):
		return http.StatusConflict, gin.H{"error": err.Error()}
	case errors.Is(err, invite.ErrExpired):
		return http.StatusGone, gin.H{"error": err.Error()}
	default:
		return http.StatusInternalServerError, gin.H{"error": fallback}
	}
}

func publicInviteTokenFromPath(path string) (string, bool) {
	for _, prefix := range []string{"/api/auth/invites/", "/auth/invites/"} {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		remainder := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/"))
		if remainder == "" || strings.Contains(remainder, "/") {
			return "", false
		}
		switch remainder {
		case "request", "use":
			return "", false
		}
		return remainder, true
	}
	return "", false
}

func adminInviteIDFromPath(path string) (string, string, bool) {
	for _, prefix := range []string{"/api/auth/admin/invites/", "/auth/admin/invites/"} {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		remainder := strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/")
		if remainder == "pending-count" {
			return "", "", false
		}
		parts := strings.SplitN(remainder, "/", 2)
		id := strings.TrimSpace(parts[0])
		if id == "" {
			return "", "", false
		}
		sub := ""
		if len(parts) == 2 {
			sub = strings.TrimSpace(parts[1])
			if sub != "approve" && sub != "reject" {
				return "", "", false
			}
		}
		return id, sub, true
	}
	return "", "", false
}
