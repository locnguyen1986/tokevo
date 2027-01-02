import { cn } from "@/lib/utils";
import { Button, Input, Label, SecondFactorSignIn, Tok } from "@tokevo/ui";
import {
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@tokevo/ui";
import { Google, Microsoft } from "@interfaces/svgs";
import { buildIdpAuthUrl } from "@tokevo/session/oauth";
import { isInternalPath } from "@tokevo/session/redirects";
import { bootstrapLogin } from "@/lib/post-login";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { useRouter } from "@tanstack/react-router";
import { URL_PARAM, URL_PARAM_VALUE, ROUTE } from "@/constants";
import { useAuth } from "@/stores/auth-store";
import {
  getAuthConfig,
  identityProvidersOf,
  loginMethodsOf,
  type IdentityProvider,
  type LoginMethod,
} from "@tokevo/session/auth-config";
import { emailActionsAllowed, emailKnownOff, usePasswordEmail } from "@tokevo/session/password-email-probe";
import {
  MIN_PASSWORD_LENGTH,
  PasswordAuthError,
  completeSecondFactor,
  confirmRequiredSecondFactor,
  discoverSSO,
  isSecondFactorStep,
  passwordLogin,
  registerWithPassword,
  requestPasswordReset,
  resendVerificationEmail,
  startEmailCode,
  startRequiredSecondFactor,
  verifyEmailCode,
  type PasswordSession,
  type SecondFactorStep,
} from "@tokevo/session/password-auth";
import { ArrowLeft, Building2, Loader2, Mail } from "lucide-react";

type View = "signin" | "signup" | "forgot" | "sent" | "code" | "sso" | "factor";

type SentKind = "verify" | "reset";

const PROVIDER_LABEL: Record<IdentityProvider, string> = {
  google: "Continue with Google",
  microsoft: "Continue with Microsoft",
};

function ProviderIcon({ provider }: { provider: IdentityProvider }) {
  return provider === "google" ? <Google className="size-4" /> : <Microsoft className="size-4" />;
}

export function LoginForm({
  className,
  onSuccess,
  presentation = "dialog",
  ...props
}: React.ComponentProps<"div"> & {
  onSuccess?: (redirectUrl?: string) => void;
  presentation?: "dialog" | "inline";
}) {
  const router = useRouter();
  const formId = useId();
  const loginWithOAuth = useAuth((state) => state.loginWithOAuth);

  const [methods, setMethods] = useState<LoginMethod[] | null>(null);
  const [signupEnabled, setSignupEnabled] = useState(false);
  const { probe: emailProbe, retry: retryEmailProbe } = usePasswordEmail();
  const passwordEmail = emailActionsAllowed(emailProbe);
  const [ssoAvailable, setSsoAvailable] = useState(true);
  const [view, setView] = useState<View>("signin");
  const [sentKind, setSentKind] = useState<SentKind>("verify");

  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [hiding, setHiding] = useState(false);
  const [code, setCode] = useState("");
  const [challengeId, setChallengeId] = useState<string | null>(null);
  const [factorStep, setFactorStep] = useState<SecondFactorStep | null>(null);
  const setupSession = useRef<PasswordSession | null>(null);

  const [busy, setBusy] = useState<"password" | "code" | IdentityProvider | "resend" | "sso" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [settingUpAccount, setSettingUpAccount] = useState(false);
  const [errorCode, setErrorCode] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    getAuthConfig()
      .then((cfg) => {
        if (cancelled) return;
        setMethods(loginMethodsOf(cfg));
        setSignupEnabled(Boolean(cfg.self_signup));
        setSsoAvailable(Boolean(cfg.auth_url?.trim()) || cfg.auth_mode === "preview_local");
      })
      .catch(() => {
        if (!cancelled) setMethods(["google"]);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const providers = methods ? identityProvidersOf(methods) : [];
  const passwordEnabled = methods?.includes("password") ?? false;
  const codeEnabled = methods?.includes("email_code") ?? false;
  const emailFormEnabled = passwordEnabled || codeEnabled;

  const getRedirectUrl = () => {
    const url = new URL(window.location.href);
    const redirectParam = url.searchParams.get(URL_PARAM.REDIRECT);
    const loginType = url.searchParams.get("type");

    if (loginType === URL_PARAM_VALUE.CLI) {
      return ROUTE.AUTH_CLI_CALLBACK;
    }

    if (isInternalPath(redirectParam)) {
      return redirectParam;
    }

    if (url.pathname === "/login") {
      return undefined;
    }

    if (url.searchParams.get(URL_PARAM.MODAL) === URL_PARAM_VALUE.LOGIN) {
      return undefined;
    }

    url.searchParams.delete(URL_PARAM.MODAL);
    url.searchParams.delete(URL_PARAM.REDIRECT);
    return url.pathname + url.search;
  };

  const clearMessages = () => {
    setError(null);
    setErrorCode(null);
    setNotice(null);
  };

  const switchView = (next: View) => {
    clearMessages();
    setPassword("");
    setFactorStep(null);
    setView(next);
  };

  const showError = (err: unknown, fallback: string) => {
    if (err instanceof PasswordAuthError) {
      setError(err.message);
      setErrorCode(err.code);
      return;
    }
    setError(err instanceof Error && err.message ? err.message : fallback);
    setErrorCode(null);
  };

  const handleProviderLogin = async (provider: IdentityProvider | null) => {
    try {
      setBusy(provider ?? "password");
      clearMessages();
      window.location.href = await buildIdpAuthUrl(provider, getRedirectUrl());
    } catch {
      setError("Could not start sign-in. Please try again.");
      setBusy(null);
    }
  };

  const handleSSOLogin = async (address: string) => {
    const trimmed = address.trim();
    if (!trimmed) {
      setError("Enter your work email address.");
      return;
    }
    clearMessages();
    setBusy("sso");
    try {
      const found = await discoverSSO(trimmed);
      if (!found.sso || !found.provider) {
        setError("Single sign-on is not set up for that email domain. Sign in another way, or ask your administrator.");
        setBusy(null);
        return;
      }
      window.location.href = await buildIdpAuthUrl(found.provider, getRedirectUrl(), trimmed);
    } catch (err) {
      showError(err, "Could not start single sign-on. Please try again.");
      setBusy(null);
    }
  };

  const completeSignIn = async (session: PasswordSession) => {
    const redirectUrl = getRedirectUrl();
    setSettingUpAccount(true);
    try {
      await bootstrapLogin(session.access_token, { returnTo: redirectUrl });
    } finally {
      setSettingUpAccount(false);
    }
    loginWithOAuth(session);
    onSuccess?.(redirectUrl);
  };

  const handleSignIn = async (e: FormEvent) => {
    e.preventDefault();
    clearMessages();
    setBusy("password");
    try {
      const answer = await passwordLogin(email.trim(), password);
      if (isSecondFactorStep(answer)) {
        setPassword("");
        setFactorStep(answer);
        setView("factor");
        setBusy(null);
        return;
      }
      await completeSignIn(answer);
    } catch (err) {
      showError(err, "Sign-in failed. Please try again.");
      setBusy(null);
    }
  };

  const handleSignUp = async (e: FormEvent) => {
    e.preventDefault();
    clearMessages();
    if (password.length < MIN_PASSWORD_LENGTH) {
      setError(`Use at least ${MIN_PASSWORD_LENGTH} characters.`);
      setErrorCode("weak_password");
      return;
    }
    setBusy("password");
    try {
      await registerWithPassword({ email: email.trim(), password, name: name.trim() });
      setPassword("");
      setSentKind("verify");
      setView("sent");
    } catch (err) {
      showError(err, "Could not create the account. Please try again.");
    } finally {
      setBusy(null);
    }
  };

  const handleForgot = async (e: FormEvent) => {
    e.preventDefault();
    clearMessages();
    setBusy("password");
    try {
      await requestPasswordReset(email.trim());
      setSentKind("reset");
      setView("sent");
    } catch (err) {
      showError(err, "Could not send the email. Please try again.");
    } finally {
      setBusy(null);
    }
  };

  const handleResendVerification = async () => {
    clearMessages();
    setBusy("resend");
    try {
      await resendVerificationEmail(email.trim());
      setNotice(`If ${email.trim()} has an unconfirmed account, a new confirmation link is on its way.`);
    } catch (err) {
      showError(err, "Could not send the email. Please try again.");
    } finally {
      setBusy(null);
    }
  };

  const sendCode = async (fromView: "signin" | "code") => {
    clearMessages();
    if (!email.trim()) {
      setError("Enter your email address first.");
      return;
    }
    setBusy(fromView === "code" ? "resend" : "code");
    try {
      const challenge = await startEmailCode(email.trim());
      setChallengeId(challenge.challenge_id);
      setCode("");
      setPassword("");
      setView("code");
      if (fromView === "code") {
        setNotice("A new code is on its way. The previous one no longer works.");
      }
    } catch (err) {
      showError(err, "Could not send the code. Please try again.");
    } finally {
      setBusy(null);
    }
  };

  const handleCodeSignIn = async (e: FormEvent) => {
    e.preventDefault();
    if (!challengeId) return;
    clearMessages();
    setBusy("code");
    try {
      const session = await verifyEmailCode(challengeId, code);
      await completeSignIn(session);
    } catch (err) {
      showError(err, "Sign-in failed. Please try again.");
      setBusy(null);
    }
  };

  const handleInviteRequest = () => {
    const url = new URL(window.location.href);
    url.searchParams.set(URL_PARAM.MODAL, URL_PARAM_VALUE.INVITE_REQUEST);
    router.navigate({ to: url.pathname + url.search });
  };

  const isBusy = busy !== null;
  const mood = isBusy ? "thinking" : hiding ? "shy" : error ? "stopped" : "idle";

  const title =
    view === "factor" ? "Confirm it is you"
    : view === "code" ? "Check your email"
    : view === "signup" ? "Create your account"
    : view === "forgot" ? "Reset your password"
    : view === "sent" ? "Check your email"
    : "Welcome to Tokevo";
  const description =
    view === "factor" ? (factorStep?.status === "second_factor_setup"
      ? "Your password is right. One more step before you are signed in."
      : "Your password is right. Enter the code your authenticator app shows.")
    : view === "code" ? `We sent a 6-digit code to ${email.trim()}. Enter it here, or open the link in the email. Both expire in 10 minutes.`
    : view === "signup" ? "Use your work email. We will send a link to confirm it."
    : view === "forgot" ? "Enter your account email and we will send you a link to choose a new password."
    : view === "sent" ? (sentKind === "verify"
      ? `We sent a confirmation link to ${email.trim()}. Open it on any device to finish signing up.`
      : `If ${email.trim()} has a Tokevo account, a link to choose a new password is on its way. It expires in 1 hour.`)
    : "Sign in to continue";

  return (
    <div
      className={cn("flex flex-col gap-6", className)}
      onFocus={(e) => setHiding(e.target instanceof HTMLInputElement && e.target.type === "password")}
      onBlur={() => setHiding(false)}
      {...props}
    >
      {presentation === "dialog" ? (
        <DialogHeader className="text-left">
          <DialogTitle className="text-xl">{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
      ) : (
        <header className="text-left">
          <Tok state={mood} className="mb-4 h-14" />
          <h2 className="text-xl font-semibold">{title}</h2>
          <p className="mt-2 text-sm text-muted-foreground">{description}</p>
        </header>
      )}

      {settingUpAccount && <p role="status" className="text-sm text-muted-foreground">Setting up your account and organizations. This can take up to 90 seconds…</p>}
      {error && (
        <div role="alert" className="rounded-md bg-destructive/10 p-3 text-sm text-destructive">
          <p>{error}</p>
          {errorCode === "email_not_verified" && (
            <button
              type="button"
              onClick={() => void handleResendVerification()}
              disabled={isBusy}
              className="mt-2 font-medium underline underline-offset-2 disabled:opacity-50"
            >
              {busy === "resend" ? "Sending..." : "Resend confirmation email"}
            </button>
          )}
          {(errorCode === "account_setup_required" || errorCode === "second_factor_required") && (
            <button
              type="button"
              onClick={() => void handleProviderLogin(null)}
              disabled={isBusy}
              className="mt-2 font-medium underline underline-offset-2 disabled:opacity-50"
            >
              Continue to secure sign-in
            </button>
          )}
          {errorCode === "sso_required" && (
            <button
              type="button"
              onClick={() => void handleSSOLogin(email)}
              disabled={isBusy}
              className="mt-2 font-medium underline underline-offset-2 disabled:opacity-50"
            >
              {busy === "sso" ? "Redirecting..." : "Continue with single sign-on"}
            </button>
          )}
        </div>
      )}
      {notice && (
        <div role="status" className="rounded-md bg-success/10 p-3 text-sm text-success">
          {notice}
        </div>
      )}

      {methods === null ? (
        <div className="flex h-24 items-center justify-center" aria-busy="true">
          <Loader2 className="size-5 animate-spin text-muted-foreground" />
        </div>
      ) : methods.length === 0 ? (
        <p role="status" className="text-sm text-muted-foreground">Sign-in is currently unavailable. Contact your administrator.</p>
      ) : view === "factor" && factorStep ? (
        <SecondFactorSignIn
          setupRequired={factorStep.status === "second_factor_setup"}
          onVerify={async (value) => completeSignIn(await completeSecondFactor(factorStep.challenge, value))}
          onStartSetup={() => startRequiredSecondFactor(factorStep.challenge)}
          onConfirmSetup={async (value) => {
            const { recoveryCodes, session } = await confirmRequiredSecondFactor(factorStep.challenge, value);
            setupSession.current = session;
            return recoveryCodes;
          }}
          onSetupDone={async () => {
            if (setupSession.current) await completeSignIn(setupSession.current);
            else switchView("signin");
          }}
          onCancel={() => switchView("signin")}
        />
      ) : view === "code" ? (
        <form onSubmit={handleCodeSignIn} className="flex flex-col gap-3">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`login-code-${formId}`}>Sign-in code</Label>
            <Input
              id={`login-code-${formId}`}
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder="123 456"
              maxLength={7}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              disabled={isBusy}
              className="text-center font-mono text-lg tracking-[0.3em]"
              autoFocus
              required
            />
          </div>
          <Button type="submit" className="h-11" disabled={isBusy || code.replace(/\D/g, "").length !== 6}>
            {busy === "code" ? "Signing in..." : "Sign in"}
          </Button>
          <div className="flex items-center justify-between text-sm">
            <button
              type="button"
              onClick={() => switchView("signin")}
              className="inline-flex items-center gap-1 font-medium text-muted-foreground hover:text-foreground"
            >
              <ArrowLeft className="size-3.5" />
              Use a different email
            </button>
            <button
              type="button"
              onClick={() => void sendCode("code")}
              disabled={isBusy}
              className="font-medium text-primary hover:underline disabled:opacity-50"
            >
              {busy === "resend" ? "Sending..." : "Send a new code"}
            </button>
          </div>
        </form>
      ) : view === "sent" ? (
        <div className="flex flex-col gap-3">
          <div className="flex items-center gap-3 rounded-md border p-3 text-sm text-muted-foreground">
            <Mail className="size-4 shrink-0" />
            <span>Did not get it? Check spam, or try again in a minute.</span>
          </div>
          {sentKind === "verify" && (
            <Button type="button" variant="outline" className="h-11" disabled={isBusy} onClick={() => void handleResendVerification()}>
              {busy === "resend" ? "Sending..." : "Resend confirmation email"}
            </Button>
          )}
          <Button type="button" variant="ghost" className="h-11" onClick={() => switchView("signin")}>
            <ArrowLeft className="size-4" />
            Back to sign in
          </Button>
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          {view === "signin" && providers.length > 0 && (
            <div className="flex flex-col gap-3">
              {providers.map((provider) => (
                <Button
                  key={provider}
                  type="button"
                  variant="outline"
                  onClick={() => void handleProviderLogin(provider)}
                  disabled={isBusy}
                  className="h-11"
                >
                  <ProviderIcon provider={provider} />
                  {busy === provider ? "Redirecting..." : PROVIDER_LABEL[provider]}
                </Button>
              ))}
            </div>
          )}

          {view === "signin" && ssoAvailable && (
            <Button
              type="button"
              variant="outline"
              onClick={() => switchView("sso")}
              disabled={isBusy}
              className="h-11"
            >
              <Building2 className="size-4" />
              Continue with single sign-on
            </Button>
          )}

          {view === "sso" && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void handleSSOLogin(email);
              }}
              className="flex flex-col gap-3"
            >
              <p className="text-sm text-muted-foreground">
                Enter your work email. If your organization uses single sign-on, you will continue at its identity provider.
              </p>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`sso-email-${formId}`}>Work email</Label>
                <Input
                  id={`sso-email-${formId}`}
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={isBusy}
                  required
                  autoFocus
                />
              </div>
              <Button type="submit" className="h-11" disabled={isBusy || !email}>
                {busy === "sso" ? "Redirecting..." : "Continue"}
              </Button>
              <Button type="button" variant="ghost" className="h-11" onClick={() => switchView("signin")}>
                <ArrowLeft className="size-4" />
                Back to sign in
              </Button>
            </form>
          )}

          {view === "signin" && providers.length > 0 && emailFormEnabled && (
            <div className="flex items-center gap-3 text-xs uppercase text-muted-foreground" aria-hidden="true">
              <span className="h-px flex-1 bg-border" />
              or
              <span className="h-px flex-1 bg-border" />
            </div>
          )}

          {passwordEnabled && view === "signin" && (
            <form onSubmit={handleSignIn} className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`login-email-${formId}`}>Email</Label>
                <Input
                  id={`login-email-${formId}`}
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={isBusy}
                  required
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between">
                  <Label htmlFor={`login-password-${formId}`}>Password</Label>
                  {passwordEmail && (
                    <button
                      type="button"
                      onClick={() => switchView("forgot")}
                      className="text-xs font-medium text-primary hover:underline"
                    >
                      Forgot password?
                    </button>
                  )}
                </div>
                <Input
                  id={`login-password-${formId}`}
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  disabled={isBusy}
                  required
                />
              </div>
              <Button type="submit" className="h-11" disabled={isBusy || !email || !password}>
                {busy === "password" ? "Signing in..." : "Sign in"}
              </Button>
              {codeEnabled && (
                <Button
                  type="button"
                  variant="outline"
                  className="h-11"
                  disabled={isBusy || !email}
                  onClick={() => void sendCode("signin")}
                >
                  <Mail className="size-4" />
                  {busy === "code" ? "Sending..." : "Email me a sign-in code"}
                </Button>
              )}
            </form>
          )}

          {!passwordEnabled && codeEnabled && view === "signin" && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void sendCode("signin");
              }}
              className="flex flex-col gap-3"
            >
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`login-email-${formId}`}>Email</Label>
                <Input
                  id={`login-email-${formId}`}
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={isBusy}
                  required
                />
              </div>
              <Button type="submit" className="h-11" disabled={isBusy || !email}>
                {busy === "code" ? "Sending..." : "Email me a sign-in code"}
              </Button>
              <p className="text-center text-xs text-muted-foreground">
                We will email you a one-time code and link. No password needed.
              </p>
            </form>
          )}

          {passwordEnabled && view === "signup" && (
            <form onSubmit={handleSignUp} className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`signup-name-${formId}`}>Full name</Label>
                <Input
                  id={`signup-name-${formId}`}
                  autoComplete="name"
                  value={name}
                  maxLength={120}
                  onChange={(e) => setName(e.target.value)}
                  disabled={isBusy}
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`signup-email-${formId}`}>Work email</Label>
                <Input
                  id={`signup-email-${formId}`}
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={isBusy}
                  required
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`signup-password-${formId}`}>Password</Label>
                <Input
                  id={`signup-password-${formId}`}
                  type="password"
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  disabled={isBusy}
                  aria-describedby={`signup-password-hint-${formId}`}
                  required
                />
                <p id={`signup-password-hint-${formId}`} className="text-xs text-muted-foreground">
                  At least {MIN_PASSWORD_LENGTH} characters.
                </p>
              </div>
              <Button type="submit" className="h-11" disabled={isBusy || !email || !password}>
                {busy === "password" ? "Creating account..." : "Create account"}
              </Button>
            </form>
          )}

          {passwordEnabled && view === "forgot" && (
            <form onSubmit={handleForgot} className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`forgot-email-${formId}`}>Email</Label>
                <Input
                  id={`forgot-email-${formId}`}
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={isBusy}
                  required
                />
              </div>
              <Button type="submit" className="h-11" disabled={isBusy || !email}>
                {busy === "password" ? "Sending..." : "Send reset link"}
              </Button>
            </form>
          )}

          {view === "signin" ? (
            signupEnabled && !passwordEnabled && codeEnabled ? (
              <p className="text-center text-sm text-muted-foreground">
                New to Tokevo? Enter your email above. Your account is created when you sign in.
              </p>
            ) : passwordEnabled && signupEnabled && passwordEmail ? (
              <p className="text-center text-sm text-muted-foreground">
                New to Tokevo?{" "}
                <button
                  type="button"
                  onClick={() => switchView("signup")}
                  className="font-medium text-primary hover:underline"
                >
                  Create an account
                </button>
              </p>
            ) : emailKnownOff(emailProbe) && passwordEnabled ? (
              <p className="text-center text-sm text-muted-foreground">
                Need an account? Ask your Tokevo administrator.
              </p>
            ) : emailProbe.status === "failed" && passwordEnabled ? (
              <p className="text-center text-sm text-muted-foreground">
                <button
                  type="button"
                  onClick={retryEmailProbe}
                  className="font-medium text-primary hover:underline"
                >
                  Retry
                </button>{" "}
                loading account options.
              </p>
            ) : emailProbe.status === "pending" && passwordEnabled ? (
              null
            ) : (
              <Button
                variant="outline"
                type="button"
                onClick={handleInviteRequest}
                disabled={isBusy}
                className="h-11"
              >
                <Mail className="size-4" />
                Request an Invite
              </Button>
            )
          ) : (
            <p className="text-center text-sm text-muted-foreground">
              {view === "signup" ? "Already have an account? " : "Remembered it? "}
              <button
                type="button"
                onClick={() => switchView("signin")}
                className="font-medium text-primary hover:underline"
              >
                Sign in
              </button>
            </p>
          )}
        </div>
      )}
    </div>
  );
}
