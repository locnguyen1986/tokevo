declare const TOKEVO_API_BASE_URL: string;
let refreshPromise: Promise<string> | null = null;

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

/**
 * An impersonation session cannot be renewed. When it runs out the store puts
 * the operator back in their own session and throws this, so the request made as
 * the impersonated person fails instead of being repeated as the operator.
 */
export class ImpersonationEndedError extends ApiError {
  constructor() {
    super(401, "The impersonation session has ended. You are back in your own session.");
    this.name = "ImpersonationEndedError";
  }
}

const sessionExpired = () => new ApiError(401, "Session expired. Please login again.");

/** A new access token for the person `userId`, or an error when their session is over or cannot be renewed now. */
async function refreshAccessToken(userId: User["id"] | undefined): Promise<string> {
  const { useAuth } = await import("@/stores/auth-store");
  try {
    await useAuth.getState().refreshAccessToken();
  } catch (error) {
    if (error instanceof ImpersonationEndedError) throw error;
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

interface FetchWithAuthOptions extends RequestInit {
  skipAuthRefresh?: boolean;
}

export async function fetchWithAuth(
  url: string,
  options: FetchWithAuthOptions = {},
): Promise<Response> {
  const { skipAuthRefresh = false, ...fetchOptions } = options;

  // Get auth store dynamically to avoid circular dependencies
  const { useAuth } = await import("@/stores/auth-store");

  const { accessToken, user, isImpersonating } = useAuth.getState();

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

  // The answer belongs to an identity this console no longer holds.
  if (isImpersonating && !useAuth.getState().isImpersonating) throw new ImpersonationEndedError();

  // Refresh once for every request that is waiting, then ask again.
  refreshPromise ??= refreshAccessToken(user?.id).finally(() => {
    refreshPromise = null;
  });
  const newAccessToken = await refreshPromise;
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
  const { useAuth } = await import("@/stores/auth-store");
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
    // The body is JSON from Tokevo, or plain text or a page from a proxy.
    const text = await response.text().catch(() => "");
    let errorMessage = text.trim();
    let errorCode = "";
    try {
      const errorJson = JSON.parse(text) as Partial<ApiErrorResponse> | null;
      errorMessage = errorJson?.message || errorJson?.error || "";
      errorCode = errorJson?.code || "";
    } catch {
      if (errorMessage.startsWith("<")) errorMessage = "";
    }
    errorMessage ||= `The server answered ${response.status}${response.statusText ? ` ${response.statusText}` : ""}`;

    throw new ApiError(response.status, errorMessage, errorCode);
  }

  if (response.status === 204) {
    return undefined as T;
  }

  return response.json();
}
