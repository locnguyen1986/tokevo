const NAME = "tokevo-session-refresh";
const LEASE_MS = 30_000;
const POLL_MS = 100;
const SETTLE_MS = 50;

export const REFRESH_TIMEOUT_MS = 20_000;

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

function leaseHolder(): string | null {
  const [id, until] = (localStorage.getItem(NAME) ?? "").split("|");
  const left = Number(until) - Date.now();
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
    return run();
  }
  try {
    return await run();
  } finally {
    try {
      if (leaseHolder() === id) localStorage.removeItem(NAME);
    } catch {  }
  }
}

export function withSessionRefreshLock<T>(run: () => Promise<T>): Promise<T> {
  const locks = (globalThis as { navigator?: { locks?: LockManager } }).navigator?.locks;
  return typeof locks?.request === "function"
    ? (locks.request(NAME, run) as Promise<T>)
    : withLease(run);
}
