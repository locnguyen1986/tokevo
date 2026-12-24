package httpapi

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

type DepositAPI struct {
	Service         *deposits.Service
	Store           billing.DepositStore
	SubjectResolver *SubjectResolver
	Now             func() time.Time
	ReceiptMode     billing.ReceiptMode
	Providers       *billing.ProviderRegistry
}

func (a *DepositAPI) providerHasReceipt(d billing.Deposit) bool {
	if a.Providers == nil {
		return false
	}
	p, err := a.Providers.Get(d.Provider)
	if err != nil {
		return false
	}
	return p.Capabilities().ProviderReceiptURL
}

type createDepositRequest struct {
	ClientOperationKey string `json:"client_operation_key"`
	ReviewedQuoteID    string `json:"reviewed_quote_id"`
	Amount             string `json:"amount"`
	Currency           string `json:"currency"`
	Mode               string `json:"mode"`
	PaymentMethodID    string `json:"payment_method_id"`
	SavePaymentMethod  bool   `json:"save_payment_method"`
}

func (a *DepositAPI) PostDeposit(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var req createDepositRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	key := strings.TrimSpace(req.ClientOperationKey)
	if key == "" {
		key = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}

	email := ""
	if claims := claimsFrom(c); claims != nil {
		email = claims.TokevoPrincipalEmail
	}
	res, err := a.Service.Create(c.Request.Context(), deposits.CreateRequest{
		SubjectID:         subjectID,
		ClientOpKey:       key,
		ReviewedQuoteID:   strings.TrimSpace(req.ReviewedQuoteID),
		Amount:            req.Amount,
		Currency:          req.Currency,
		Mode:              req.Mode,
		PaymentMethodID:   strings.TrimSpace(req.PaymentMethodID),
		SavePaymentMethod: req.SavePaymentMethod,
		PrincipalEmail:    email,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	c.JSON(status, res)
}

func (a *DepositAPI) GetDeposit(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	dep, err := a.Store.ReadDeposit(c.Request.Context(), c.Param("depositId"))
	if err != nil {
		writeError(c, err)
		return
	}
	if dep.SubjectID != subjectID {
		writeError(c, billing.ErrDepositNotFound(c.Param("depositId")))
		return
	}
	c.JSON(http.StatusOK, depositToDTOWith(dep, a.receiptMode(), a.providerHasReceipt(dep)))
}

func (a *DepositAPI) receiptMode() billing.ReceiptMode {
	if a.ReceiptMode == "" {
		return billing.ReceiptModeBoth
	}
	return a.ReceiptMode
}

func (a *DepositAPI) GetDeposits(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}

	q := billing.DepositHistoryQuery{SubjectID: subjectID}
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, cerr := strconv.Atoi(raw)
		if cerr != nil || n <= 0 {
			writeError(c, billing.ErrInvalidRequest("limit must be a positive integer"))
			return
		}
		q.Limit = n
	}
	before, beforeID := strings.TrimSpace(c.Query("before")), strings.TrimSpace(c.Query("before_id"))
	if (before == "") != (beforeID == "") {
		writeError(c, billing.ErrInvalidRequest(
			"before and before_id are one cursor and must be given together"))
		return
	}
	if before != "" {
		at, perr := time.Parse(time.RFC3339Nano, before)
		if perr != nil {
			writeError(c, billing.ErrInvalidRequest("before must be an RFC3339 timestamp"))
			return
		}
		q.Before, q.BeforeID = at, beforeID
	}

	found, err := a.Store.ListDepositsBySubject(c.Request.Context(), q)
	if err != nil {
		writeError(c, err)
		return
	}

	out := make([]depositResponse, 0, len(found))
	for _, d := range found {
		out = append(out, depositToDTOWith(d, a.receiptMode(), a.providerHasReceipt(d)))
	}
	body := gin.H{"deposits": out, "page_size": q.PageSize()}
	if len(found) == q.PageSize() {
		last := found[len(found)-1]
		body["next"] = gin.H{
			"before":    last.CreatedAt.UTC().Format(time.RFC3339Nano),
			"before_id": last.DepositID,
		}
	}
	c.JSON(http.StatusOK, body)
}

func (a *DepositAPI) GetSuccessCallback(c *gin.Context) {
	depositID := c.Param("depositId")
	dep, err := a.Store.ReadDeposit(c.Request.Context(), depositID)
	if err != nil {
		writeError(c, invalidCapability())
		return
	}
	if !a.authorizeCallback(c, dep) {
		writeError(c, invalidCapability())
		return
	}

	if a.Service.NeedsReconcile(dep) {
		if updated, rerr := a.Service.Reconcile(c.Request.Context(), dep); rerr != nil {
			log.Warn().Err(rerr).Str("deposit_id", depositID).
				Msg("checkout callback could not reconcile the deposit; the webhook and the sweep still will")
		} else {
			dep = updated
		}
	}

	if target := a.Service.AppReturnURL(); target != "" {
		c.Redirect(http.StatusSeeOther, appendDepositQuery(target, dep))
		return
	}
	c.JSON(http.StatusOK, checkoutOutcomeToDTO(dep))
}

func (a *DepositAPI) GetCancelCallback(c *gin.Context) {
	if target := a.Service.AppReturnURL(); target != "" {
		c.Redirect(http.StatusSeeOther, appendQuery(target, "checkout=cancelled"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"checkout": "cancelled"})
}

func (a *DepositAPI) authorizeCallback(c *gin.Context, dep billing.Deposit) bool {
	now := a.now()
	if token := strings.TrimSpace(c.Query("token")); token != "" {
		return billing.VerifyCapabilityToken(
			dep.CallbackTokenHash, dep.CallbackTokenExpiresAt, token, now) == nil
	}
	sessionID := strings.TrimSpace(c.Query("session_id"))
	if sessionID == "" || dep.ProviderSessionID == "" {
		return false
	}
	if exp := dep.CallbackTokenExpiresAt; exp == nil || now.After(*exp) {
		return false
	}
	return subtle.ConstantTimeCompare(
		[]byte(sessionID), []byte(dep.ProviderSessionID)) == 1
}

func (a *DepositAPI) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now().UTC()
}

func invalidCapability() error {
	return &billing.ProtocolError{
		Code: billing.CodeInvalidCapability, Status: http.StatusNotFound,
		Message: "this checkout link is not valid", NoStore: true,
	}
}

func appendDepositQuery(target string, dep billing.Deposit) string {
	return appendQuery(target,
		"deposit="+url.QueryEscape(dep.DepositID)+"&status="+url.QueryEscape(dep.DisplayStatus()))
}

func appendQuery(target, query string) string {
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + query
}
