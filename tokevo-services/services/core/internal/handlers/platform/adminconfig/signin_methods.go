package adminconfig

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/signinsettings"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/middleware"
)

const loginMethodsKey = "LOGIN_METHODS"

type signInConfigStore interface {
	GetEntry(ctx context.Context, key string) (*adminconfig.AdminConfigEntry, error)
	UpdateEntry(ctx context.Context, key, value, updatedBy string) (*adminconfig.AdminConfigEntry, error)
	ResetEntry(ctx context.Context, key string) (*adminconfig.AdminConfigEntry, error)
}

type signInMethodDTO struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Kind           string `json:"kind"`
	Enabled        bool   `json:"enabled"`
	Available      bool   `json:"available"`
	Reason         string `json:"reason,omitempty"`
	Source         string `json:"source"`
	DefaultEnabled bool   `json:"default_enabled"`
	Note           string `json:"note,omitempty"`
}

type signInMethodsResponse struct {
	Methods       []signInMethodDTO `json:"methods"`
	SelfSignup    signInMethodDTO   `json:"self_signup"`
	AdminFactor   signInMethodDTO   `json:"admin_second_factor"`
	AuthReachable bool              `json:"auth_reachable"`
	Hot           bool              `json:"hot"`
}

type signInView struct {
	google, microsoft               bool
	defaultGoogle, defaultMicrosoft bool
	idpOverridden                   bool
	auth                            signinsettings.State
	authOK                          bool
}

const idpNote = "Enabled with the identity provider itself. This only shows or hides the button."

func (v signInView) response(hot bool) signInMethodsResponse {
	source := func(key string) string {
		if _, ok := v.auth.Overrides[key]; ok {
			return "console"
		}
		return "env"
	}
	idpSource := "env"
	if v.idpOverridden {
		idpSource = "console"
	}
	tokevo := func(id, label, key string, enabled, def bool) signInMethodDTO {
		dto := signInMethodDTO{ID: id, Label: label, Kind: "tokevo", Enabled: v.authOK && enabled, DefaultEnabled: def, Source: source(key)}
		dto.Available = v.authOK && v.auth.Capable.Get(key)
		switch {
		case !v.authOK:
			dto.Reason = "The auth service did not answer."
			dto.Source = "env"
		case !dto.Available:
			dto.Reason = v.auth.NotConfigured[key]
		}
		return dto
	}
	resp := signInMethodsResponse{
		Methods: []signInMethodDTO{
			{ID: "google", Label: "Google", Kind: "identity_provider", Enabled: v.google, Available: true, Source: idpSource, DefaultEnabled: v.defaultGoogle, Note: idpNote},
			{ID: "microsoft", Label: "Microsoft", Kind: "identity_provider", Enabled: v.microsoft, Available: true, Source: idpSource, DefaultEnabled: v.defaultMicrosoft, Note: idpNote},
			tokevo("password", "Email and password", "password", v.auth.Effective.Password, v.auth.Defaults.Password),
			tokevo("email_code", "Emailed sign-in code", "email_code", v.auth.Effective.EmailCode, v.auth.Defaults.EmailCode),
		},
		SelfSignup:    tokevo("self_signup", "Let new people create an account", "self_signup", v.auth.Effective.SelfSignup, v.auth.Defaults.SelfSignup),
		AdminFactor:   tokevo(signinsettings.AdminSecondFactor, "Require an authenticator for platform administrators", signinsettings.AdminSecondFactor, v.auth.Effective.AdminSecondFactor, v.auth.Defaults.AdminSecondFactor),
		AuthReachable: v.authOK,
		Hot:           hot,
	}
	return resp
}

type signInChange struct {
	Google     *bool `json:"google"`
	Microsoft  *bool `json:"microsoft"`
	Password   *bool `json:"password"`
	EmailCode  *bool `json:"email_code"`
	SelfSignup *bool `json:"self_signup"`

	AdminSecondFactor *bool `json:"admin_second_factor"`
}

func (c signInChange) none() bool {
	return c.Google == nil && c.Microsoft == nil && c.Password == nil && c.EmailCode == nil && c.SelfSignup == nil && c.AdminSecondFactor == nil
}

type signInRefusal struct {
	Status  int
	Code    string
	Message string
	Setting string
	Reason  string
}

func (r *signInRefusal) Error() string { return r.Code + ": " + r.Message }

type signInPlan struct {
	IdpChanged bool
	IdpValue   string
	Auth       map[string]bool
}

func pick(change *bool, current bool) bool {
	if change != nil {
		return *change
	}
	return current
}

func planSignInChange(v signInView, ch signInChange) (signInPlan, *signInRefusal) {
	if ch.none() {
		return signInPlan{}, &signInRefusal{Status: http.StatusBadRequest, Code: "invalid_request", Message: "Nothing to change."}
	}
	tokevo := []struct {
		key     string
		change  *bool
		current bool
	}{
		{"password", ch.Password, v.auth.Effective.Password},
		{"email_code", ch.EmailCode, v.auth.Effective.EmailCode},
		{"self_signup", ch.SelfSignup, v.auth.Effective.SelfSignup},
		{signinsettings.AdminSecondFactor, ch.AdminSecondFactor, v.auth.Effective.AdminSecondFactor},
	}
	plan := signInPlan{Auth: map[string]bool{}}
	for _, t := range tokevo {
		if t.change == nil {
			continue
		}
		if !v.authOK {
			return signInPlan{}, &signInRefusal{Status: http.StatusBadGateway, Code: "auth_unavailable",
				Message: "The auth service did not answer, so email sign-in settings cannot be changed right now.", Setting: t.key}
		}
		if *t.change && !v.auth.Capable.Get(t.key) {
			return signInPlan{}, &signInRefusal{Status: http.StatusConflict, Code: "not_configured",
				Message: "This sign-in method is not configured on this deployment.", Setting: t.key, Reason: v.auth.NotConfigured[t.key]}
		}
		if *t.change != t.current {
			plan.Auth[t.key] = *t.change
		}
	}

	google, microsoft := pick(ch.Google, v.google), pick(ch.Microsoft, v.microsoft)
	password := v.authOK && pick(ch.Password, v.auth.Effective.Password)
	code := v.authOK && pick(ch.EmailCode, v.auth.Effective.EmailCode)
	if !google && !microsoft && !password && !code {
		return signInPlan{}, &signInRefusal{Status: http.StatusConflict, Code: "no_sign_in_method",
			Message: "At least one sign-in method must stay on, or nobody could sign in."}
	}

	if google != v.google || microsoft != v.microsoft {
		plan.IdpChanged = true
		plan.IdpValue = loginMethodsValue(google, microsoft)
	}
	return plan, nil
}

func loginMethodsValue(google, microsoft bool) string {
	switch {
	case google && microsoft:
		return "google,microsoft"
	case google:
		return "google"
	case microsoft:
		return "microsoft"
	}
	return config.LoginMethodsNone
}

func providerButtons(value string) (google, microsoft bool) {
	methods, err := config.ParseLoginMethods(value)
	if err != nil {
		return true, false
	}
	return buttonsOf(methods)
}

func buttonsOf(methods []string) (google, microsoft bool) {
	if methods == nil {
		return true, false
	}
	for _, m := range methods {
		switch m {
		case "google":
			google = true
		case "microsoft":
			microsoft = true
		}
	}
	return google, microsoft
}

func (h *Handler) signInView(c *gin.Context) (signInView, error) {
	ctx := c.Request.Context()
	var v signInView
	v.google, v.microsoft = buttonsOf(h.loginMethods())
	if entry, err := h.configStore.GetEntry(ctx, loginMethodsKey); err == nil && entry != nil && entry.Source == adminconfig.SourceAdmin {
		v.idpOverridden = true
	}
	baseline := h.cfg
	if p := config.Pristine(); p != nil {
		baseline = p
	}
	if baseline != nil {
		v.defaultGoogle, v.defaultMicrosoft = buttonsOf(baseline.LoginMethods)
	}
	if h.signIn != nil {
		if state, err := h.signIn.Get(ctx); err == nil {
			v.auth, v.authOK = state, true
		} else {
			h.logger.Warn().Err(err).Msg("sign-in methods: auth service did not answer")
		}
	}
	return v, nil
}

func (h *Handler) loginMethods() []string {
	if rt := config.Runtime(); rt != nil && rt.LoginMethods != nil {
		return rt.LoginMethods
	}
	if h.cfg != nil {
		return h.cfg.LoginMethods
	}
	return nil
}

func signInHot() bool {
	return adminconfig.RegistryMap[loginMethodsKey].Reload == adminconfig.ReloadHot
}

func (h *Handler) GetSignInMethods(c *gin.Context) {
	v, err := h.signInView(c)
	if err != nil {
		h.respondError(c, err, "failed to read the sign-in methods")
		return
	}
	c.JSON(http.StatusOK, v.response(signInHot()))
}

func (h *Handler) UpdateSignInMethods(c *gin.Context) {
	var ch signInChange
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body", "code": "invalid_request"})
		return
	}
	v, err := h.signInView(c)
	if err != nil {
		h.respondError(c, err, "failed to read the sign-in methods")
		return
	}
	plan, refusal := planSignInChange(v, ch)
	if refusal != nil {
		h.logSignInAudit(c, "update_sign_in_methods", nil, refusal, refusal.Status)
		writeSignInRefusal(c, refusal)
		return
	}

	ctx := c.Request.Context()
	by := h.updatedBy(c)
	changed := map[string]bool{}
	previous := copyOverrides(v.auth.Overrides)
	if len(plan.Auth) > 0 {
		if _, err := h.signIn.Put(ctx, plan.Auth, by); err != nil {
			refusal := authRefusal(err)
			h.logSignInAudit(c, "update_sign_in_methods", nil, refusal, refusal.Status)
			writeSignInRefusal(c, refusal)
			return
		}
		for k, val := range plan.Auth {
			changed[k] = val
		}
	}
	if plan.IdpChanged {
		if _, err := h.configStore.UpdateEntry(ctx, loginMethodsKey, plan.IdpValue, by); err != nil {
			if rbErr := h.restoreAuthOverrides(ctx, previous, mapKeys(plan.Auth), by); rbErr != nil {
				h.logger.Error().Err(rbErr).Msg("sign-in methods: could not roll back the email switches after a failed save")
				h.logSignInAudit(c, "update_sign_in_methods", changed, err, http.StatusInternalServerError)
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": "The save failed part-way and the email switches could not be put back. Reload the page to see what is in force.",
					"code":  "partial_save",
				})
				return
			}
			h.logSignInAudit(c, "update_sign_in_methods", nil, err, errorStatus(err))
			h.respondError(c, err, "failed to update the sign-in buttons")
			return
		}
		google, microsoft := providerButtons(plan.IdpValue)
		changed["google"], changed["microsoft"] = google, microsoft
	}
	h.logSignInAudit(c, "update_sign_in_methods", changed, nil, http.StatusOK)

	v, err = h.signInView(c)
	if err != nil {
		h.respondError(c, err, "failed to read the sign-in methods")
		return
	}
	c.JSON(http.StatusOK, v.response(signInHot()))
}

func (h *Handler) ResetSignInMethods(c *gin.Context) {
	ctx := c.Request.Context()
	by := h.updatedBy(c)
	var previous map[string]bool
	if h.signIn != nil {
		if state, err := h.signIn.Get(ctx); err == nil {
			previous = copyOverrides(state.Overrides)
		}
		if _, err := h.signIn.Reset(ctx); err != nil {
			refusal := authRefusal(err)
			h.logSignInAudit(c, "reset_sign_in_methods", nil, refusal, refusal.Status)
			writeSignInRefusal(c, refusal)
			return
		}
	}
	if _, idpErr := h.configStore.ResetEntry(ctx, loginMethodsKey); idpErr != nil {
		if rbErr := h.restoreAuthOverrides(ctx, previous, mapKeys(previous), by); rbErr != nil {
			h.logger.Error().Err(rbErr).Msg("sign-in methods: could not restore the email switches after a failed reset")
			h.logSignInAudit(c, "reset_sign_in_methods", nil, idpErr, http.StatusInternalServerError)
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "The reset failed part-way and the email switches could not be put back. Reload the page to see what is in force.",
				"code":  "partial_save",
			})
			return
		}
		h.logSignInAudit(c, "reset_sign_in_methods", nil, idpErr, errorStatus(idpErr))
		h.respondError(c, idpErr, "failed to reset the sign-in buttons")
		return
	}
	h.logSignInAudit(c, "reset_sign_in_methods", nil, nil, http.StatusOK)
	v, err := h.signInView(c)
	if err != nil {
		h.respondError(c, err, "failed to read the sign-in methods")
		return
	}
	c.JSON(http.StatusOK, v.response(signInHot()))
}

func (h *Handler) restoreAuthOverrides(ctx context.Context, previous map[string]bool, keys []string, by string) error {
	if h.signIn == nil || len(keys) == 0 {
		return nil
	}
	puts := map[string]bool{}
	var clears []string
	for _, k := range keys {
		if val, ok := previous[k]; ok {
			puts[k] = val
		} else {
			clears = append(clears, k)
		}
	}
	if len(puts) > 0 {
		if _, err := h.signIn.Put(ctx, puts, by); err != nil {
			return err
		}
	}
	if len(clears) > 0 {
		if _, err := h.signIn.Reset(ctx, clears...); err != nil {
			return err
		}
	}
	return nil
}

func mapKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func copyOverrides(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func authRefusal(err error) *signInRefusal {
	var se *signinsettings.Error
	if errors.As(err, &se) && (se.Status == http.StatusConflict || se.Status == http.StatusBadRequest) {
		return &signInRefusal{Status: se.Status, Code: se.Code, Message: se.Message, Reason: se.Reason}
	}
	return &signInRefusal{Status: http.StatusBadGateway, Code: "auth_unavailable",
		Message: "The auth service did not accept the change. Nothing was saved there."}
}

func writeSignInRefusal(c *gin.Context, r *signInRefusal) {
	body := gin.H{"error": r.Message, "code": r.Code}
	if r.Setting != "" {
		body["setting"] = r.Setting
	}
	if r.Reason != "" {
		body["reason"] = r.Reason
	}
	c.JSON(r.Status, body)
}

func (h *Handler) logSignInAudit(c *gin.Context, action string, changed map[string]bool, err error, status int) {
	if h.audit == nil {
		return
	}
	var payload any
	if len(changed) > 0 {
		payload = changed
	}
	principal, _ := middlewares.PrincipalFromContext(c)
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{
		AdminUserID: principal.ID,
		AdminEmail:  principal.Email,
		Action:      action,
		Resource:    "platform_setting",
		ResourceID:  "SIGN_IN_METHODS",
		Payload:     payload,
		StatusCode:  status,
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		Error:       err,
	})
}
