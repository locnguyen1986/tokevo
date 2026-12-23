const RELOAD_KEY = "tokevo:chunk-reload-at";
export const CHUNK_RELOAD_WINDOW_MS = 10_000;

interface ChunkReloadTarget {
  addEventListener(type: string, listener: (event: Event) => void): void;
  location: { reload(): void };
}

type ReloadStore = Pick<Storage, "getItem" | "setItem">;

function sessionStore(): ReloadStore | null {
  try {
    return window.sessionStorage;
  } catch {
    return null;
  }
}

export function shouldReloadForChunkError(store: ReloadStore | null, now: number): boolean {
  if (!store) return false;
  try {
    const recorded = store.getItem(RELOAD_KEY);
    const last = recorded === null ? Number.NaN : Number(recorded);
    if (Number.isFinite(last) && now - last >= 0 && now - last < CHUNK_RELOAD_WINDOW_MS) return false;
    store.setItem(RELOAD_KEY, String(now));
    return true;
  } catch {
    return false;
  }
}

export function installChunkReload(
  target: ChunkReloadTarget = window,
  store: ReloadStore | null = sessionStore(),
  now: () => number = Date.now,
): void {
  target.addEventListener("vite:preloadError", (event) => {
    if (!shouldReloadForChunkError(store, now())) return;
    event.preventDefault();
    target.location.reload();
  });
}
