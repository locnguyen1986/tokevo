import { useState } from "react";
import { readLinkToken } from "@tokevo/session/password-auth";

export function useLinkToken(): string | null {
  const [token] = useState<string | null>(() => {
    const value = readLinkToken();
    if (value) {
      const { pathname, search } = window.location;
      window.history.replaceState(window.history.state, "", pathname + search);
    }
    return value;
  });
  return token;
}
