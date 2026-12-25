"use client";

import { useId, useState, type FormEvent, type ReactNode } from "react";
import { Check, Copy } from "lucide-react";

import { Button } from "./button";
import { Input } from "./input";
import { Label } from "./label";

export interface AuthenticatorKey {
  secret: string;
  otpauth_uri: string;
}

const messageOf = (error: unknown) =>
  error instanceof Error && error.message ? error.message : "Something went wrong. Try again.";

const codeReady = (code: string) => {
  const compact = code.replace(/[\s-]/g, "");
  return compact.length === 6 || compact.length === 16;
};

function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = async (action: () => void | Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await action();
    } catch (err) {
      setError(messageOf(err));
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, run };
}

function Problem({ children }: { children: ReactNode }) {
  return children ? (
    <p role="alert" className="text-sm text-destructive">
      {children}
    </p>
  ) : null;
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={() => {
        void (async () => {
          try {
            await navigator.clipboard.writeText(text);
            setState("copied");
          } catch {
            setState("failed");
          }
        })();
      }}
    >
      {state === "copied" ? <Check /> : <Copy />}
      {state === "copied" ? "Copied" : state === "failed" ? "Copy it by hand" : label}
    </Button>
  );
}

export function SecondFactorForm({
  submitLabel,
  onSubmit,
  askPassword = false,
  askCode = true,
  acceptRecoveryCode = false,
  destructive = false,
  children,
}: {
  submitLabel: string;
  onSubmit: (values: { password: string; code: string }) => Promise<void>;
  askPassword?: boolean;
  askCode?: boolean;
  acceptRecoveryCode?: boolean;
  destructive?: boolean;
  children?: ReactNode;
}) {
  const id = useId();
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const { busy, error, run } = useAction();
  const submit = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      try {
        await onSubmit({ password, code: code.trim() });
      } finally {
        setCode("");
      }
    });
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-3 text-left">
      {askPassword && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-password`}>Password</Label>
          <Input
            id={`${id}-password`}
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            disabled={busy}
            required
          />
        </div>
      )}
      {askCode && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-code`}>Authenticator code</Label>
          <Input
            id={`${id}-code`}
            autoComplete="one-time-code"
            autoCapitalize="characters"
            spellCheck={false}
            maxLength={24}
            value={code}
            onChange={(event) => setCode(event.target.value)}
            disabled={busy}
            className="font-mono"
            autoFocus={!askPassword}
            required
          />
          {acceptRecoveryCode && (
            <p className="text-xs text-muted-foreground">
              Without your authenticator, enter one of your recovery codes instead.
            </p>
          )}
        </div>
      )}
      <Problem>{error}</Problem>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="submit"
          variant={destructive ? "destructive" : "default"}
          disabled={busy || (askPassword && !password) || (askCode && !codeReady(code))}
        >
          {busy ? "Checking..." : submitLabel}
        </Button>
        {children}
      </div>
    </form>
  );
}

export function AuthenticatorKeyCard({ secret, otpauth_uri }: AuthenticatorKey) {
  return (
    <div className="space-y-3 rounded-md border border-border p-3 text-left text-sm">
      <p>
        Add this key to an authenticator app as a time-based account, then enter the code the app
        shows. The key is shown only now.
      </p>
      <output aria-label="Authenticator key" className="block select-all break-all rounded bg-muted p-2 font-mono">
        {secret.match(/.{1,4}/g)?.join(" ")}
      </output>
      <div className="flex flex-wrap items-center gap-2">
        <CopyButton text={secret} label="Copy key" />
        <Button asChild variant="outline" size="sm">
          <a href={otpauth_uri}>Open in an authenticator app</a>
        </Button>
      </div>
    </div>
  );
}

export function RecoveryCodes({
  codes,
  doneLabel,
  onDone,
}: {
  codes: string[];
  doneLabel: string;
  onDone: () => void | Promise<void>;
}) {
  const { busy, error, run } = useAction();
  return (
    <div className="space-y-3 text-left text-sm">
      <p>
        Save these recovery codes somewhere safe. Each one signs you in once if you lose your
        authenticator. They are shown only now.
      </p>
      <ul
        aria-label="Recovery codes"
        className="grid gap-1 rounded-md border border-border bg-muted p-3 font-mono sm:grid-cols-2"
      >
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <Problem>{error}</Problem>
      <div className="flex flex-wrap items-center gap-2">
        <CopyButton text={codes.join("\n")} label="Copy codes" />
        <Button type="button" size="sm" disabled={busy} onClick={() => void run(onDone)}>
          {doneLabel}
        </Button>
      </div>
    </div>
  );
}

export function SecondFactorSignIn({
  setupRequired,
  onVerify,
  onStartSetup,
  onConfirmSetup,
  onSetupDone,
  onCancel,
}: {
  setupRequired: boolean;
  onVerify: (code: string) => Promise<void>;
  onStartSetup: () => Promise<AuthenticatorKey>;
  onConfirmSetup: (code: string) => Promise<string[]>;
  onSetupDone: () => void | Promise<void>;
  onCancel: () => void;
}) {
  const [key, setKey] = useState<AuthenticatorKey | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const { busy, error, run } = useAction();
  const back = (
    <Button type="button" variant="ghost" onClick={onCancel}>
      Back to sign in
    </Button>
  );
  if (codes) {
    return <RecoveryCodes codes={codes} doneLabel="I saved my codes" onDone={onSetupDone} />;
  }
  if (!setupRequired) {
    return (
      <SecondFactorForm submitLabel="Sign in" acceptRecoveryCode onSubmit={({ code }) => onVerify(code)}>
        {back}
      </SecondFactorForm>
    );
  }
  if (!key) {
    return (
      <div className="space-y-3 text-left text-sm">
        <p>
          Platform administrators of this deployment sign in with an authenticator app. Set one up
          to continue.
        </p>
        <Problem>{error}</Problem>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            disabled={busy}
            onClick={() => void run(async () => setKey(await onStartSetup()))}
          >
            Set up an authenticator
          </Button>
          {back}
        </div>
      </div>
    );
  }
  return (
    <div className="space-y-3">
      <AuthenticatorKeyCard {...key} />
      <SecondFactorForm
        submitLabel="Turn on and sign in"
        onSubmit={async ({ code }) => setCodes(await onConfirmSetup(code))}
      >
        {back}
      </SecondFactorForm>
    </div>
  );
}
