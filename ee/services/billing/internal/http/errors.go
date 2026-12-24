package httpapi

import (
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code              string   `json:"code"`
	Message           string   `json:"message,omitempty"`
	Rule              string   `json:"rule,omitempty"`
	RetryAfterSeconds int      `json:"retry_after_seconds,omitempty"`
	Conditions        []string `json:"conditions,omitempty"`
}

const retryAfterSeconds = 5

func writeError(c *gin.Context, err error) {
	pe := billing.AsProtocolError(err)
	if pe == nil {
		c.Status(http.StatusOK)
		return
	}
	body := errorBody{
		Code: pe.Code, Message: pe.Message, Rule: pe.Rule, Conditions: pe.Conditions,
	}
	if pe.Retryable {
		body.RetryAfterSeconds = retryAfterSeconds
		c.Header("Retry-After", itoa(retryAfterSeconds))
	}
	if pe.NoStore {
		c.Header("Cache-Control", "no-store")
	}
	logAlert(pe.Alert, pe.Code, pe.Rule, pe.Message)
	c.AbortWithStatusJSON(pe.Status, errorEnvelope{Error: body})
}

func logAlert(level billingcontract.AlertLevel, code, rule, message string) {
	switch level {
	case billingcontract.AlertPage:
		log.Error().Str("code", code).Str("rule", rule).Str("alert", "page").Msg(message)
	case billingcontract.AlertWarn:
		log.Warn().Str("code", code).Str("rule", rule).Str("alert", "alert").Msg(message)
	case billingcontract.AlertCount:
		log.Info().Str("code", code).Str("rule", rule).Str("alert", "counter").Msg(message)
	case billingcontract.AlertNone:
	}
}

var adrRulePattern = regexp.MustCompile(`^((?:AZ|AT|LG|BS|PP|PB|EX)-[0-9]+[a-z]*)(?:: (.*))?$`)

func splitRule(s string) (rule, detail string) {
	m := adrRulePattern.FindStringSubmatch(s)
	if m == nil {
		return "", s
	}
	return m[1], m[2]
}

const refusedMessage = "the operation was refused; the stored state is unchanged"

func logRefusal(level billingcontract.AlertLevel, code, problem string) {
	logProblem(code, problem)
	rule, _ := splitRule(problem)
	logAlert(level, code, rule, "authorization operation "+code)
}

func logProblem(code, problem string) {
	if problem == "" {
		return
	}
	log.Debug().Str("code", code).Str("problem_scaled_1e12", problem).Msg("billing protocol diagnostic")
}
