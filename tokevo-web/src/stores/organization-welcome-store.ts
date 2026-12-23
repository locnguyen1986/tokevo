import { create } from "zustand";
import { persist } from "zustand/middleware";
import { hasSeenOrganizationWelcome, rememberOrganizationWelcome } from "@/lib/organization-welcome-memory";

interface OrganizationWelcomeState {
  pendingFor: string | null;
  ask: (userId: string) => void;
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
