import { useCallback, useEffect, useRef, useState } from "react";
import { getPasswordEmail } from "./auth-config";

export type PasswordEmailProbe =
  | { status: "pending" }
  | { status: "failed" }
  | { status: "ready"; email: boolean };

export function probeStateOf(result: boolean | null): PasswordEmailProbe {
  return result === null ? { status: "failed" } : { status: "ready", email: result };
}

export async function probePasswordEmail(
  read: () => Promise<boolean | null> = getPasswordEmail,
): Promise<PasswordEmailProbe> {
  try {
    return probeStateOf(await read());
  } catch {
    return { status: "failed" };
  }
}

export function emailActionsAllowed(probe: PasswordEmailProbe): boolean {
  return probe.status === "ready" && probe.email;
}

export function emailKnownOff(probe: PasswordEmailProbe): boolean {
  return probe.status === "ready" && !probe.email;
}

export function usePasswordEmail(enabled = true): { probe: PasswordEmailProbe; retry: () => void } {
  const [probe, setProbe] = useState<PasswordEmailProbe>({ status: "pending" });
  const seq = useRef(0);

  const run = useCallback(() => {
    const id = ++seq.current;
    setProbe({ status: "pending" });
    void probePasswordEmail().then((next) => {
      if (seq.current === id) setProbe(next);
    });
  }, []);

  useEffect(() => {
    if (!enabled) return;
    run();
    return () => {
      seq.current++;
    };
  }, [enabled, run]);

  return { probe, retry: run };
}
