package image

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/usagetracking"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/passthrough"
	"tokevo/core/internal/handlers/inference/unknownmodel"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

const usageSource = "image"

type providerResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type forwardFunc func(context.Context, *gin.Context, passthrough.Forwarder, *domainmodel.Provider, string, passthrough.UsageRecorder, passthrough.Admission) (bool, error)

type ImageHandler struct {
	forwarder        passthrough.Forwarder
	resolver         providerResolver
	usageTrackingSvc *usagetracking.Service
	usageLimitSvc    *usagelimits.Service
	creditGate       *creditgate.Gate
	imagesCap        int64

	forward forwardFunc
}

func NewImageHandler(
	cfg *config.Config,
	inferenceProvider *inference.InferenceProvider,
	providerHandler *modelhandler.ProviderHandler,
	usageTrackingSvc *usagetracking.Service,
	usageLimitSvc *usagelimits.Service,
	creditGate *creditgate.Gate,
) *ImageHandler {
	h := &ImageHandler{
		forwarder:        inferenceProvider,
		resolver:         providerHandler,
		usageTrackingSvc: usageTrackingSvc,
		usageLimitSvc:    usageLimitSvc,
		creditGate:       creditGate,
	}
	if cfg != nil {
		h.imagesCap = cfg.BillingMaxImagesPerRequest
	}
	return h
}

func (h *ImageHandler) forwardPassthrough() forwardFunc {
	if h.forward != nil {
		return h.forward
	}
	return passthrough.Forward
}

// Generate handles POST /v1/images/generations.
// @Summary Create an image
// @Description Forwards an OpenAI Images API generation request to the provider that serves the requested model and relays the provider's response unchanged. The body is sent byte-for-byte except that `model` is replaced by the provider's own model id; results are whatever the provider returns (gpt-image models return `b64_json`). The settled generation id is returned in the `X-Tokevo-Execution-Id` header. `model` is required; a request asking for more images than one request may produce is refused 422 for billed organizations.
// @Tags Images API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body object true "OpenAI image generation request; forwarded as sent"
// @Success 200 {object} object "The provider's response, unchanged"
// @Failure 400 {object} ErrorResponse "Missing body or model"
// @Failure 404 {object} ErrorResponse "Unknown model"
// @Failure 422 {object} ErrorResponse "The request cannot be bounded for billing"
// @Failure 502 {object} ErrorResponse "The provider could not be reached"
// @Router /v1/images/generations [post]
func (h *ImageHandler) Generate(c *gin.Context) {
	h.serve(c, trafficlimit.ImagesGenerationsPath, billingroute.ProducerImageGeneration)
}

// Edit handles POST /v1/images/edits.
// @Summary Edit an image
// @Description Forwards an OpenAI Images API edit request (multipart/form-data: `image`, optional `mask`, `prompt`, `model`, …) to the provider that serves the requested model and relays the provider's response unchanged. The form is sent byte-for-byte except that the `model` field is replaced by the provider's own model id.
// @Tags Images API
// @Security BearerAuth
// @Accept multipart/form-data
// @Produce json
// @Param model formData string true "Catalog model id, e.g. openai/gpt-image-2"
// @Param prompt formData string true "Edit instruction"
// @Param image formData file true "Image(s) to edit"
// @Success 200 {object} object "The provider's response, unchanged"
// @Failure 400 {object} ErrorResponse "Missing body or model"
// @Failure 404 {object} ErrorResponse "Unknown model"
// @Failure 422 {object} ErrorResponse "The request cannot be bounded for billing"
// @Failure 502 {object} ErrorResponse "The provider could not be reached"
// @Router /v1/images/edits [post]
func (h *ImageHandler) Edit(c *gin.Context) {
	h.serve(c, trafficlimit.ImagesEditsPath, billingroute.ProducerImageEdit)
}

func (h *ImageHandler) serve(c *gin.Context, upstreamPath string, producer billingroute.Producer) {
	ctx := c.Request.Context()
	user, ok := contract.AppUserFromContext(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "unauthorized", "")
		return
	}
	middlewares.CaptureRawBody(c)
	raw, ok := middlewares.RawBody(c)
	if !ok {
		writeError(c, http.StatusBadRequest, fmt.Sprintf("request body is required and must be at most %d bytes", middlewares.MaxRawBodyBytes), "invalid_request")
		return
	}
	req, boundary, err := parseRequest(c, raw)
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error(), "invalid_request")
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		writeError(c, http.StatusBadRequest, "model is required", "invalid_request")
		return
	}
	if req.Stream {
		writeError(c, http.StatusBadRequest, "stream is not supported on the Images API", "invalid_request")
		return
	}

	providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		log.Error().Err(err).Str("model", model).Msg("[images] model resolution failed")
		writeError(c, http.StatusInternalServerError, "could not resolve the model", "internal_error")
		return
	}
	if err != nil || providerModel == nil || provider == nil {
		unknownmodel.Note(c, model)
		writeError(c, http.StatusNotFound, fmt.Sprintf("model not found: %s", model), "model_not_found")
		return
	}
	model = passthrough.CanonicalModelKey(model, providerModel)
	upstream := strings.TrimSpace(providerModel.ProviderOriginalModelID)
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, user.ID)
	classification := billingroute.MustLookupProducer(producer)

	adm := passthrough.Admission{
		UpstreamModel:        upstream,
		Classification:       &classification,
		Source:               usageSource,
		Gate:                 h.creditGate,
		Limits:               h.usageLimitSvc,
		UserID:               user.ID,
		OrganizationID:       limitSubject.OrganizationID,
		ModelKey:             model,
		ProviderModel:        providerModel,
		Provider:             provider,
		EstimatedInputTokens: estimateTextTokens(req.TextBytes),
		Images:               req.N,
		ImagesCap:            h.imagesCap,
	}
	if req.Multipart {
		adm.RewriteBody = func(raw []byte, upstreamModel string) ([]byte, error) {
			return rewriteMultipartModel(raw, boundary, upstreamModel)
		}
		adm.Screen = multipartScreen(boundary, req)
	}
	handled, err := h.forwardPassthrough()(ctx, c, h.forwarder, provider, upstreamPath,
		func(status int, usage *inference.PassthroughUsage, ids passthrough.UsageIdentity) bool {
			return passthrough.RecordUsage(c, h.usageTrackingSvc, h.usageLimitSvc, user.ID, model,
				provider.DisplayName, status, usage, ids)
		}, adm)
	h.finish(c, handled, err)
}

func estimateTextTokens(textBytes int64) int64 {
	if textBytes <= 0 {
		return 0
	}
	tokens := textBytes / 4
	if textBytes%4 != 0 {
		tokens++
	}
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

func parseRequest(c *gin.Context, raw []byte) (trafficlimit.ImageRequest, string, error) {
	contentType, params, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	switch {
	case contentType == "multipart/form-data":
		boundary := params["boundary"]
		if boundary == "" {
			return trafficlimit.ImageRequest{}, "", errors.New("multipart/form-data requires a boundary parameter")
		}
		req, ok := trafficlimit.ParseMultipartImageRequest(raw, boundary)
		if !ok {
			return req, "", errors.New("request body must be a multipart/form-data form with one model field and an n between 1 and 128")
		}
		return req, boundary, nil
	case passthrough.IsJSONObjectRequest(c, raw):
		req, ok := trafficlimit.ParseImageRequest(raw)
		if !ok {
			return req, "", errors.New("n must be a whole number between 1 and 128")
		}
		req.Model = passthrough.ModelOfRequest(c, raw)
		return req, "", nil
	default:
		return trafficlimit.ImageRequest{}, "", errors.New("request body must be a JSON object (generations) or a multipart/form-data form (edits)")
	}
}

func (h *ImageHandler) finish(c *gin.Context, handled bool, err error) {
	if !handled {
		writeError(c, http.StatusInternalServerError, "request was not forwarded", "internal_error")
		return
	}
	if err == nil {
		return
	}
	if creditgate.WriteAdmissionRefusal(c, err) {
		return
	}
	var forwardErr *passthrough.ForwardError
	if errors.As(err, &forwardErr) {
		writeError(c, http.StatusBadGateway, forwardErr.ClientMessage(), "upstream_error")
		return
	}
	status := http.StatusBadRequest
	switch {
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound):
		status = http.StatusNotFound
	case platformerrors.IsErrorType(err, platformerrors.ErrorTypeForbidden):
		status = http.StatusForbidden
	}
	log.Warn().Err(err).Int("status", status).Msg("[image] request refused before it was forwarded")
	writeError(c, status, responses.ErrorText(err), "")
}

// ErrorResponse is the OpenAI error envelope this handler writes for its own
// errors (the ones that never reach a provider). Provider errors are relayed
// as the provider sent them.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody is the OpenAI error object.
type ErrorBody struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Code    *string `json:"code"`
	Param   *string `json:"param"`
}

func writeError(c *gin.Context, status int, message string, code string) {
	typ := "invalid_request_error"
	switch {
	case status == http.StatusUnauthorized:
		typ = "authentication_error"
	case status == http.StatusForbidden:
		typ = "permission_error"
	case status == http.StatusNotFound:
		typ = "not_found_error"
	case status == http.StatusTooManyRequests:
		typ = "rate_limit_error"
	case status >= 500:
		typ = "server_error"
	}
	var codePtr *string
	if code != "" {
		codePtr = &code
	}
	c.JSON(status, ErrorResponse{Error: ErrorBody{Message: message, Type: typ, Code: codePtr}})
}
