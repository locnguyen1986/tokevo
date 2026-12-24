package responses

import (
	"context"
	"errors"
	"net/http"
	"time"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

type ErrorResponse struct {
	Code          string `json:"code"` // UUID from PlatformError
	Error         string `json:"error"`
	Message       string `json:"message,omitempty"`
	ErrorInstance error  `json:"-"`
	RequestID     string `json:"request_id,omitempty"`
}

func HandleInternalError(reqCtx *gin.Context, err error, message string) {
	ctx := context.Background()
	if reqCtx.Request != nil {
		ctx = reqCtx.Request.Context()
	}
	internal := platformerrors.NewErrorWithContext(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeInternal,
		message, err, "", map[string]any{"route": reqCtx.FullPath()})
	platformerrors.LogError(log.Logger, internal)
	HandleError(reqCtx, internal, message)
}

func NewInternalServerError(reqCtx *gin.Context, errResp ErrorResponse) {
	if errResp.ErrorInstance != nil {
		_ = reqCtx.Error(errResp.ErrorInstance)
	}
	if errResp.Message == "" {
		errResp.Message = errResp.Error
	}
	reqCtx.AbortWithStatusJSON(http.StatusInternalServerError, errResp)
}

func HandleError(reqCtx *gin.Context, err error, message string) {
	var domainErr *platformerrors.PlatformError
	if errors.As(err, &domainErr) {
		statusCode := platformerrors.ErrorTypeToHTTPStatus(domainErr.GetErrorType())

		responseMessage := domainErr.Message
		if responseMessage == "" {
			responseMessage = message
		}

		errResp := ErrorResponse{
			Code:          domainErr.GetUUID(),
			Error:         message,
			Message:       responseMessage,
			ErrorInstance: domainErr,
			RequestID:     domainErr.GetRequestID(),
		}

		reqCtx.AbortWithStatusJSON(statusCode, errResp)
		return
	} else {
		errResp := ErrorResponse{
			Error:         message,
			Message:       message,
			ErrorInstance: err,
		}
		reqCtx.AbortWithStatusJSON(http.StatusInternalServerError, errResp)
	}
}

func ErrorText(err error) string {
	var domainErr *platformerrors.PlatformError
	if errors.As(err, &domainErr) && domainErr.Message != "" {
		return domainErr.Message
	}
	return err.Error()
}

func HandleErrorWithStatus(reqCtx *gin.Context, statusCode int, err error, message string) {
	var domainErr *platformerrors.PlatformError
	if errors.As(err, &domainErr) {
		errResp := ErrorResponse{
			Code:          domainErr.GetUUID(),
			Error:         message,
			Message:       message,
			ErrorInstance: domainErr,
			RequestID:     domainErr.GetRequestID(),
		}

		reqCtx.AbortWithStatusJSON(statusCode, errResp)
		return
	} else {
		errResp := ErrorResponse{
			Error:         message,
			Message:       message,
			ErrorInstance: err,
		}
		reqCtx.AbortWithStatusJSON(statusCode, errResp)
	}
}

func HandleNewError(reqCtx *gin.Context, errorType platformerrors.ErrorType, message string, uuid string) {
	ctx := reqCtx.Request.Context()
	err := platformerrors.NewError(ctx, platformerrors.LayerRoute, errorType, message, nil, uuid)

	statusCode := platformerrors.ErrorTypeToHTTPStatus(err.GetErrorType())

	errResp := ErrorResponse{
		Code:          err.GetUUID(),
		Error:         message,
		Message:       message,
		ErrorInstance: err,
		RequestID:     err.GetRequestID(),
	}

	reqCtx.AbortWithStatusJSON(statusCode, errResp)
}

type GeneralResponse[T any] struct {
	Status string `json:"status"`
	Result T      `json:"result"`
}

type ListResponse[T any] struct {
	Total   int64   `json:"total"`
	Results []T     `json:"results"`
	FirstID *string `json:"first_id"`
	LastID  *string `json:"last_id"`
	HasMore bool    `json:"has_more"`
}

type PageCursor struct {
	FirstID *string
	LastID  *string
	HasMore bool
	Total   int64
}

func BuildCursorPage[T any](
	items []*T,
	getID func(*T) *string,
	hasMoreFunc func() ([]*T, error),
	CountFunc func() (int64, error),
) (*PageCursor, error) {
	cursorPage := &PageCursor{}
	if len(items) > 0 {
		cursorPage.FirstID = getID(items[0])
		cursorPage.LastID = getID(items[len(items)-1])
		moreRecords, err := hasMoreFunc()
		if len(moreRecords) > 0 {
			cursorPage.HasMore = true
		}
		if err != nil {
			return nil, err
		}
	}
	count, err := CountFunc()
	if err != nil {
		return cursorPage, err
	}
	cursorPage.Total = count
	return cursorPage, nil
}

func NewCookieWithSecurity(name string, value string, expires time.Time) *http.Cookie {
	if config.IsDev() {
		return &http.Cookie{ //nolint:gosec // G124: SameSite=None is required for the cross-origin frontend; Secure and HttpOnly are set
			Name:     name,
			Value:    value,
			Expires:  expires,
			HttpOnly: true,
			Secure:   true,
			Path:     "/",
			SameSite: http.SameSiteNoneMode,
		}
	}
	return &http.Cookie{ //nolint:gosec // G124: SameSite=None is required for the cross-origin frontend; Secure and HttpOnly are set
		Name:     name,
		Value:    value,
		Expires:  expires,
		HttpOnly: true,
		Secure:   true,
		Path:     "/",
		SameSite: http.SameSiteNoneMode,
	}
}
