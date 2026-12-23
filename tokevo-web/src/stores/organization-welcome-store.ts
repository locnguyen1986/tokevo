import { create } from "zustand";
import { persist } from "zustand/middleware";
import { hasSeenOrganizationWelcome, rememberOrganizationWelcome } from "@/lib/organization-welcome-memory";

interface OrganizationWelcomeState {
  /** The person still to be asked which organization to open. */
  pendingFor: string | null;
  /** Asks on a person's first sign-in on this device; later the remembered organization opens directly. */
  ask: (userId: string) => void;
  /** Asks again, after the choice could not be carried out. */
  askAgain: (userId: string) => void;
  dismiss: () => void;
}

export const useOrganizationWelcomeStore = create<OrganizationWelcomeState>()(
  persist(
    (set, get) => ({
      pendingFor: null,
      ask: (userId) => set({ pendingFor: hasSeenOrganizationWelcome(userId) ? null : userId }),
      askAgain: (userId) => set({ pendingFor: userId }),
      dismiss: () => {
        rememberOrganizationWelcome(get().pendingFor);
        set({ pendingFor: null });
      },
    }),
    { name: "organization-welcome" },
  ),
);
