# tokevo-web/src/components/form

## login.tsx

### `SentKind`

What the "check your email" view is about.

### `LoginForm`

- `const { probe: emailProbe, retry: retryEmailProbe } = usePasswordEmail();`: Without email (no SMTP, e.g. Tokevo Lite) a reset link cannot be sent, so the "Forgot password?" link is not offered at all. Read apart from the cached auth config: while it is pending or failed, email actions stay hidden, and a failed read offers a Retry that asks the server again.
- `const [ssoAvailable, setSsoAvailable] = useState(true);`: Organization single sign-on is brokered by the identity provider; a deployment without one (Tokevo Lite) has nothing to continue to.
- `if (!cancelled) setMethods(["google"]);`: The config probe failing must not leave an empty dialog: fall back to the historical Google-only page.
- `if (loginType === URL_PARAM_VALUE.CLI) {`: CLI login: after sign-in, redirect to cli-callback to show the token
- `if (isInternalPath(redirectParam)) {`: Case 1: Has redirect param (a path of this application)
- `if (url.pathname === "/login") {`: Case 2: On /login route without redirect -> go to homepage
- `if (url.searchParams.get(URL_PARAM.MODAL) === URL_PARAM_VALUE.LOGIN) {`: Case 3: Modal login (/?modal=login) -> return undefined to close modal and stay/go home
- `url.searchParams.delete(URL_PARAM.MODAL);`: Case 4: Modal opened on another page -> stay on current page (without modal params)
- `const handleSSOLogin = async (address: string) => {`: Single sign-on: the work email's domain names the organization's provider, and the browser goes straight to it through Keycloak.
- `const completeSignIn = async (session: PasswordSession) => {`: Finish a password sign-in the same way the redirect callback does. The first-login bootstrap runs BEFORE the session is stored: storing it flips isAuthenticated, and the /login route navigates away on that, so a new account would otherwise race its own provisioning.
- `setupSession.current = session;`: Held until the person has saved the recovery codes. Completing the sign-in closes the form that shows them.
- `const sendCode = async (fromView: "signin" | "code") => {`: Emailed one-time code. The same request emails a link as well; the link opens /auth/email-login on whichever device reads the mail.
- `<p className="text-center text-sm text-muted-foreground">`: No email on this deployment (Tokevo Lite): an approved invite cannot reach anyone, so accounts come from the operator.
- `<p className="text-center text-sm text-muted-foreground">`: The email capability could not be read: no email-dependent path until it is, and a neutral way to ask again.
- `null`: Still reading the email capability: offer nothing yet.
