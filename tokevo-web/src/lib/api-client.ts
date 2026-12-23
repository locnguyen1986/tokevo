let refreshPromise: Promise<string> | null = null;

// The auth store cannot be imported statically (it imports this module), so it
// REGISTERS itself here when it loads, and the lazy import is only a fallback.
// Resolving it through `import()` on every cold load cost one extra network
// round trip in front of the first API call: Vite emits that lazy edge as its
// own tiny chunk, fetched only once a request needed it.
type UseAuth = typeof import("@/stores/auth-store").useAuth;
let registeredUseAuth: UseAuth | undefined;
export function registerAuthStore(useAuth: UseAuth): void {
  registeredUseAuth = useAuth;
}
async function authStore(): Promise<{ useAuth: UseAuth }> {
  if (registeredUseAuth) return { useAuth: registeredUseAuth };
  return import("@/stores/auth-store");
}

interface ApiErrorResponse {
  code: string;
  error: string;
  message: string;
}

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, message: string, code: string = "") {
    super(message);
    this.status = status;
    this.code = code;
    this.name = "ApiError";
  }
}

const sessionExpired = () => new ApiError(401, "Session expired. Please login again.");

/** A new access token for the person `userId`, or an error when their session is over or cannot be renewed now. */
async function refreshAccessToken(userId: User["id"] | undefined): Promise<string> {
  const { useAuth } = await authStore();
  try {
    await useAuth.getState().refreshAccessToken();
  } catch {
    if (useAuth.getState().accessToken) {
      throw new ApiError(503, "Tokevo could not be reached to renew your session. Try again in a moment.", "session_refresh_unavailable");
    }
    throw sessionExpired();
  }
  const { accessToken, user } = useAuth.getState();
  // Another tab may have signed out, or someone else in: their token must not answer this request.
  if (!accessToken || user?.id !== userId) throw sessionExpired();
  return accessToken;
}

function awaitWithAbort<T>(promise: Promise<T>, signal?: AbortSignal | null): Promise<T> {
  if (!signal) return promise;
  if (signal.aborted) return Promise.reject(signal.reason);
  return new Promise<T>((resolve, reject) => {
    const abort = () => {
      signal.removeEventListener("abort", abort);
      reject(signal.reason);
    };
    signal.addEventListener("abort", abort, { once: true });
    promise.then(
      (value) => {
        signal.removeEventListener("abort", abort);
        resolve(value);
      },
      (error) => {
        signal.removeEventListener("abort", abort);
        reject(error);
      },
    );
  });
}

interface FetchWithAuthOptions extends RequestInit {
  skipAuthRefresh?: boolean;
}

export async function fetchWithAuth(
  url: string,
  options: FetchWithAuthOptions = {},
): Promise<Response> {
  const { skipAuthRefresh = false, ...fetchOptions } = options;

  // Get auth store dynamically to avoid circular dependencies
  const { useAuth } = await authStore();
  const { accessToken, user } = useAuth.getState();

  // Add authorization header
  const headers = {
    "Content-Type": "application/json",
    Authorization: `Bearer ${accessToken}`,
    ...fetchOptions.headers,
  };

  // Make the request
  const response = await fetch(url, {
    ...fetchOptions,
    headers,
  });

  if (response.status !== 401 || skipAuthRefresh) return response;

  // Refresh once for every request that is waiting, then ask again.
  refreshPromise ??= refreshAccessToken(user?.id).finally(() => {
    refreshPromise = null;
  });
  const newAccessToken = await awaitWithAbort(refreshPromise, fetchOptions.signal);
  if (useAuth.getState().user?.id !== user?.id) throw sessionExpired();
  return fetch(url, {
    ...fetchOptions,
    headers: { ...headers, Authorization: `Bearer ${newAccessToken}` },
  });
}

const inflightGets = new Map<string, Promise<unknown>>();

/**
 * fetchJsonWithAuth for a GET that several components ask for at once (the
 * signed-in profile at boot): concurrent callers for the same URL under the
 * same session share one request. Nothing is kept once it settles, so a later
 * caller always reads fresh, and the key carries the bearer token, so a
 * sign-in, token refresh or impersonation never receives another session's
 * answer.
 */
export async function fetchJsonWithAuthShared<T>(url: string): Promise<T> {
  const { useAuth } = await authStore();
  const key = `${useAuth.getState().accessToken ?? ""} ${url}`;
  const existing = inflightGets.get(key);
  if (existing) return existing as Promise<T>;
  const request = fetchJsonWithAuth<T>(url).finally(() => {
    if (inflightGets.get(key) === request) inflightGets.delete(key);
  });
  inflightGets.set(key, request);
  return request;
}

export async function fetchJsonWithAuth<T>(
  url: string,
  options: FetchWithAuthOptions = {},
): Promise<T> {
  const response = await fetchWithAuth(url, options);

  if (!response.ok) {
    // Try to parse JSON error response from server
    let errorMessage = "Unknown error";
    let errorCode = "";

    try {
      const errorJson = (await response.json()) as ApiErrorResponse;
      errorMessage = errorJson.message || errorJson.error || errorMessage;
      errorCode = errorJson.code || "";
    } catch {
      // If JSON parsing fails, try to get text
      errorMessage = await response.text().catch(() => "Unknown error");
    }

    throw new ApiError(response.status, errorMessage, errorCode);
  }

  if (response.status === 204) {
    return undefined as T;
  }

  return response.json();
}
