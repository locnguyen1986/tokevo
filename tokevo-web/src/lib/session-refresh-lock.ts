// One session refresh at a time across every tab of this origin.
//
// A refresh token Tokevo issued works once, so two tabs that refresh with the
// same one sign the person out. Web Locks settle that where they exist. They
// need a secure context, and a self-hosted install is often plain HTTP on a
// private network, so a short lease in localStorage stands in there.

const NAME = "tokevo-session-refresh";
/** Longer than a refresh can take (see REFRESH_TIMEOUT_MS), so a live holder never loses it. */
const LEASE_MS = 30_000;
const POLL_MS = 100;
/** How long a claim has to survive before it counts: two tabs can write at once. */
const SETTLE_MS = 50;

/** How long one refresh request may take before it counts as unreachable. */
export const REFRESH_TIMEOUT_MS = 20_000;

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

function leaseHolder(): string | null {
  const [id, until] = (localStorage.getItem(NAME) ?? "").split("|");
  const left = Number(until) - Date.now();
  // A lease further away than a lease can last was written under another clock.
  return id && left > 0 && left <= LEASE_MS ? id : null;
}

async function withLease<T>(run: () => Promise<T>): Promise<T> {
  const id = `${Date.now().toString(36)}${Math.random().toString(36).slice(2)}`;
  try {
    for (;;) {
      if (leaseHolder() === null) {
        localStorage.setItem(NAME, `${id}|${Date.now() + LEASE_MS}`);
        await wait(SETTLE_MS);
        if (leaseHolder() === id) break;
      }
      await wait(POLL_MS);
    }
  } catch {
    // Without storage the tabs share no session either, so there is nothing to guard.
    return run();
  }
  try {
    return await run();
  } finally {
    try {
      if (leaseHolder() === id) localStorage.removeItem(NAME);
    } catch { /* it runs out by itself */ }
  }
}

export function withSessionRefreshLock<T>(run: () => Promise<T>): Promise<T> {
  const locks = (globalThis as { navigator?: { locks?: LockManager } }).navigator?.locks;
  return typeof locks?.request === "function"
    ? (locks.request(NAME, run) as Promise<T>)
    : withLease(run);
}
