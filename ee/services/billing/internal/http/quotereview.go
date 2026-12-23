package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/app/deposits"
)

func (a *DepositAPI) GetDepositQuote(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	result, err := a.Service.Quote(c.Request.Context(), deposits.QuoteRequest{
		SubjectID: subjectID, Amount: c.Query("amount"), Currency: c.Query("currency"),
		ClientOpKey: c.Query("client_operation_key"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}
