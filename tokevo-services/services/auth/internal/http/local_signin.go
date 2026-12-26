package httpapi

import (
	"context"
	"strings"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func newLocalSignInServices(cfg Config, store *authpostgres.Store, tokenSvc *application.TokenService) (*application.PasswordAuthService, *application.EmailLoginService, *application.SignInPolicy) {
	switch {
	case cfg.KeycloakEnabled:
		log.Fatal().Msg("PASSWORD_DIRECTORY=local cannot be combined with KEYCLOAK_ENABLED")
	case cfg.EmailCodeLoginEnabled:
		log.Fatal().Msg("PASSWORD_DIRECTORY=local has no emailed-code sign-in; unset EMAIL_CODE_LOGIN_ENABLED")
	case cfg.SelfSignupEnabled:
		log.Fatal().Msg("PASSWORD_DIRECTORY=local has no self-service sign-up; unset SELF_SIGNUP_ENABLED")
	case store == nil:
		log.Fatal().Msg("PASSWORD_DIRECTORY=local needs the auth database")
	case tokenSvc == nil:
		log.Fatal().Msg("PASSWORD_DIRECTORY=local needs JWT_SIGNING_SECRET: it issues Tokevo sessions")
	}
	verifier := application.NewLocalPasswordVerifier(store, tokenSvc)
	setSecondFactors(verifier, cfg, store, tokenSvc)
	passwordSvc := application.NewLocalPasswordAuthService(verifier, application.PasswordAuthConfig{
		LoginEnabled: true,
		Issuer:       localpassword.Issuer,
	})
	passwordSvc.SetSessionRevoker(store)
	policy := application.NewSignInPolicy(localSignInOverrides{store},
		application.SignInSwitches{Password: true},
		application.SignInSwitches{Password: true, AdminSecondFactor: strings.TrimSpace(cfg.EncryptionSecret) != ""},
		0)
	policy.SetReasons(map[string]string{
		"email_code":                      "This deployment checks passwords itself (PASSWORD_DIRECTORY=local) and sends no email.",
		authpostgres.AdminSecondFactorKey: "TOKEVO_AUTH_ENCRYPTION_SECRET is not set.",
		"self_signup":                     "Password accounts are created by an operator on this deployment (PASSWORD_DIRECTORY=local).",
	})
	passwordSvc.SetSwitches(policy)
	log.Info().Str("password_directory", "local").Msg("Tokevo local password sign-in enabled")
	return passwordSvc, nil, policy
}

type localSignInOverrides struct{ store *authpostgres.Store }

func (l localSignInOverrides) ListSignInOverrides(ctx context.Context) (map[string]bool, error) {
	all, err := l.store.ListSignInOverrides(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	if on, ok := all[authpostgres.AdminSecondFactorKey]; ok {
		out[authpostgres.AdminSecondFactorKey] = on
	}
	return out, nil
}

func setSecondFactors(verifier *application.LocalPasswordVerifier, cfg Config, store *authpostgres.Store, tokenSvc *application.TokenService) {
	signer, err := passwordauth.NewLinkSigner(cfg.EncryptionSecret)
	if err != nil {
		log.Warn().Err(err).Msg("authenticator codes are off: no encryption secret")
	}
	verifier.SetSecondFactors(store, signer, tokenSvc.IsAdministrator)
}
