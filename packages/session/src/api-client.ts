import type { User } from "./types";

let refreshPromise: Promise<string> | null = null;

type UseAuth = typeof import("./auth-store").useAuth;
let registeredUseAuth: UseAuth | undefined;
export function registerAuthStore(useAuth: UseAuth): void {
  registeredUseAuth = useAuth;
}
async function authStore(): Promise<{ useAuth: UseAuth }> {
  if (registeredUseAuth) return { useAuth: registeredUseAuth };
  return import("./auth-store");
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

export class ImpersonationEndedError extends ApiError {
  constructor() {
    super(401, "The impersonation session has ended. You are back in your own session.");
    this.name = "ImpersonationEndedError";
  }
}

const sessionExpired = () => new ApiError(401, "Session expired. Please login again.");

async function refreshAccessToken(userId: User["id"] | undefined): Promise<string> {
  const { useAuth } = await authStore();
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

  const { useAuth } = await authStore();
  const { accessToken, user, isImpersonating } = useAuth.getState();

  const headers = {
    "Content-Type": "application/json",
    Authorization: `Bearer ${accessToken}`,
    ...fetchOptions.headers,
  };

  const response = await fetch(url, {
    ...fetchOptions,
    headers,
  });

  if (response.status !== 401 || skipAuthRefresh) return response;

  if (isImpersonating && !useAuth.getState().isImpersonating) throw new ImpersonationEndedError();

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
