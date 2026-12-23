package adminusers

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/people/invite"
	middleware "tokevo/core/internal/middleware"
)

type InviteHandler struct {
	service *invite.Service
}

func NewInviteHandler(service *invite.Service) *InviteHandler {
	return &InviteHandler{service: service}
}

func (h *InviteHandler) CreateRequest(c *gin.Context) {
	var req invite.CreateInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	inv, err := h.service.CreateRequest(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, invite.ErrInviteAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{
				"error":   "invite_exists",
				"message": "An invite request already exists for this email",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create invite request"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Invite request submitted successfully",
		"id":      inv.ID,
	})
}

func (h *InviteHandler) ValidateToken(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Token is required"})
		return
	}

	inv, err := h.service.ValidateToken(c.Request.Context(), token)
	if err != nil {
		status := http.StatusBadRequest
		message := "Invalid invite token"

		if errors.Is(err, invite.ErrInviteExpired) {
			message = "This invite has expired"
		} else if errors.Is(err, invite.ErrInviteAlreadyUsed) {
			message = "This invite has already been used"
		}

		c.JSON(status, gin.H{"error": message})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"valid": true,
		"email": inv.Email,
	})
}

func (h *InviteHandler) ListInvites(c *gin.Context) {
	var req invite.ListInvitesRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid query parameters"})
		return
	}

	if statusStr := c.Query("status"); statusStr != "" {
		status := invite.Status(statusStr)
		req.Status = &status
	}

	resp, err := h.service.List(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list invites"})
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *InviteHandler) GetInvite(c *gin.Context) {
	id := c.Param("id")

	inv, err := h.service.GetByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve invite"})
		return
	}
	if inv == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Invite not found"})
		return
	}

	c.JSON(http.StatusOK, inv.ToResponse(h.service.GetBaseURL()))
}

func (h *InviteHandler) ApproveInvite(c *gin.Context) {
	id := c.Param("id")

	principal, ok := middleware.PrincipalFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var req invite.ApproveInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	inv, err := h.service.Approve(c.Request.Context(), id, principal.ID, req)
	if err != nil {
		if errors.Is(err, invite.ErrInviteNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Invite not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to approve invite"})
		return
	}

	c.JSON(http.StatusOK, inv.ToResponse(h.service.GetBaseURL()))
}

func (h *InviteHandler) RejectInvite(c *gin.Context) {
	id := c.Param("id")

	principal, ok := middleware.PrincipalFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var req invite.RejectInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	inv, err := h.service.Reject(c.Request.Context(), id, principal.ID, req)
	if err != nil {
		if errors.Is(err, invite.ErrInviteNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Invite not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reject invite"})
		return
	}

	c.JSON(http.StatusOK, inv.ToResponse(h.service.GetBaseURL()))
}

func (h *InviteHandler) DeleteInvite(c *gin.Context) {
	id := c.Param("id")

	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete invite"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Invite deleted"})
}

func (h *InviteHandler) CountPending(c *gin.Context) {
	count, err := h.service.CountPending(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to count pending invites"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"count": count})
}
