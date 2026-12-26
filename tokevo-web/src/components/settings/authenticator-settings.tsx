import { useCallback, useEffect, useState } from "react";
import {
  AuthenticatorKeyCard,
  Badge,
  Button,
  RecoveryCodes,
  SecondFactorForm,
  Skeleton,
  toast,
  type AuthenticatorKey,
} from "@tokevo/ui";
import { ApiError } from "@tokevo/session/api-client";
import { secondFactor, type SecondFactorStatus } from "@tokevo/session/password-auth";

type Step =
  | { name: "idle" }
  | { name: "password" }
  | { name: "confirm"; key: AuthenticatorKey }
  | { name: "codes"; codes: string[] }
  | { name: "replace" }
  | { name: "disable" };

const UNAVAILABLE: SecondFactorStatus = { available: false, enabled: false, required: false, recovery_codes_left: 0 };

export function AuthenticatorSettings() {
  const [status, setStatus] = useState<SecondFactorStatus | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [step, setStep] = useState<Step>({ name: "idle" });

  const load = useCallback(async () => {
    try {
      setStatus(await secondFactor.status().catch((err: unknown) => {
        if (err instanceof ApiError && err.status === 404) return UNAVAILABLE;
        throw err;
      }));
      setProblem(null);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : "Could not load your authenticator.");
    }
  }, []);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void load();
  }, [load]);

  if (problem) {
    return (
      <div className="space-y-3">
        <p role="alert" className="text-sm text-destructive">{problem}</p>
        <Button variant="outline" size="sm" onClick={() => void load()}>Try again</Button>
      </div>
    );
  }
  if (!status) return <Skeleton className="h-24 w-full max-w-xl" />;
  if (!status.available) {
    return (
      <p className="max-w-xl text-sm text-muted-foreground">
        Tokevo does not check a password for this account, so there is no authenticator to set up here. Your sign-in
        provider has its own settings for this.
      </p>
    );
  }

  const cancel = (
    <Button type="button" variant="ghost" onClick={() => setStep({ name: "idle" })}>Cancel</Button>
  );
  const showCodes = async (codes: string[]) => {
    setStep({ name: "codes", codes });
    await load();
  };

  return (
    <section aria-label="Authenticator" className="max-w-xl space-y-4">
      <div className="flex items-center gap-2">
        <h2 className="text-base font-semibold">Authenticator</h2>
        <Badge variant={status.enabled ? "default" : "outline"}>{status.enabled ? "On" : "Off"}</Badge>
      </div>
      <p className="text-sm text-muted-foreground">
        {status.enabled
          ? `Password sign-in also asks for a code. You have ${status.recovery_codes_left} recovery ${status.recovery_codes_left === 1 ? "code" : "codes"} left.`
          : "Password sign-in asks only for your password. An authenticator app on your phone or in your password manager adds a code that changes every 30 seconds."}
      </p>
      {status.required && (
        <p className="text-sm text-muted-foreground">
          This deployment requires an authenticator for platform administrators.
        </p>
      )}

      {step.name === "idle" && (status.enabled ? (
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => setStep({ name: "replace" })}>New recovery codes</Button>
          {!status.required && (
            <Button variant="outline" onClick={() => setStep({ name: "disable" })}>Turn off</Button>
          )}
        </div>
      ) : (
        <Button onClick={() => setStep({ name: "password" })}>Set up an authenticator</Button>
      ))}

      {step.name === "password" && (
        <SecondFactorForm
          key="password"
          submitLabel="Continue"
          askPassword
          askCode={false}
          onSubmit={async ({ password }) => setStep({ name: "confirm", key: await secondFactor.setup(password) })}
        >
          {cancel}
        </SecondFactorForm>
      )}
      {step.name === "confirm" && (
        <div className="space-y-3">
          <AuthenticatorKeyCard {...step.key} />
          <SecondFactorForm
            key="confirm"
            submitLabel="Turn on"
            onSubmit={async ({ code }) => showCodes(await secondFactor.confirm(code))}
          >
            {cancel}
          </SecondFactorForm>
        </div>
      )}
      {step.name === "codes" && (
        <RecoveryCodes codes={step.codes} doneLabel="I saved my codes" onDone={() => setStep({ name: "idle" })} />
      )}
      {step.name === "replace" && (
        <SecondFactorForm
          key="replace"
          submitLabel="Replace recovery codes"
          askPassword
          acceptRecoveryCode
          onSubmit={async ({ password, code }) => showCodes(await secondFactor.newRecoveryCodes(password, code))}
        >
          {cancel}
        </SecondFactorForm>
      )}
      {step.name === "disable" && (
        <SecondFactorForm
          key="disable"
          submitLabel="Turn off"
          destructive
          askPassword
          acceptRecoveryCode
          onSubmit={async ({ password, code }) => {
            await secondFactor.disable(password, code);
            toast.success("Authenticator turned off");
            setStep({ name: "idle" });
            await load();
          }}
        >
          {cancel}
        </SecondFactorForm>
      )}
    </section>
  );
}
