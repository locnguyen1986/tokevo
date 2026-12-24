import { useState } from "react";
import { readEmailLoginLink } from "@tokevo/session/password-auth";

export function useEmailLoginLink(): { challengeId: string; secret: string } | null {
  const [link] = useState(() => {
    const value = readEmailLoginLink();
    if (value) {
      const { pathname, search } = window.location;
      window.history.replaceState(window.history.state, "", pathname + search);
    }
    return value;
  });
  return link;
}
