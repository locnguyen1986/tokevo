type BindingTone = "ok" | "pending" | "action-needed" | "unknown";

interface BindingPresentation {
  state: ApiKeyBindingState | "unknown";
  tone: BindingTone;
  label: string | null;
  explanation: string;
  canBind: boolean;
}

export function bindingPresentation(key: ApiKey): BindingPresentation {
  const state = key.binding_state;

  if (state === undefined || state === null) {
    return {
      state: "unknown",
      tone: "unknown",
      label: null,
      explanation:
        "This deployment does not report key binding state, so nothing can be " +
        "said about which organization this key spends against.",
      canBind: false,
    };
  }

  switch (state) {
    case "bound":
      return {
        state,
        tone: "ok",
        label: null,
        explanation: key.billing_subject_id
          ? `Spends against ${key.billing_subject_id}.`
          : "Bound to an organization.",
        canBind: false,
      };

    case "pending_org":
      return {
        state,
        tone: "pending",
        label: "Provisioning",
        explanation:
          "An organization is being provisioned for this key. Until it is ready " +
          "the key cannot serve any request — not even a free model — and its " +
          "settings cannot be changed. Nothing is required of you.",
        canBind: false,
      };

    case "legacy_unbound":
      return {
        state,
        tone: "action-needed",
        label: "Not bound",
        explanation:
          "This key predates organization binding. It can call free models only, " +
          "it is excluded from billing, and its settings cannot be changed until " +
          "it is bound. Binding is permanent.",
        canBind: true,
      };

    default:
      return {
        state: "unknown",
        tone: "unknown",
        label: String(state),
        explanation:
          "This key reports a binding state this version of the app does not " +
          "recognise. Refresh, or ask support.",
        canBind: false,
      };
  }
}

export function bindingDeadlineNote(key: ApiKey): string | null {
  if (!key.binding_required_after) return null;
  try {
    const when = new Date(key.binding_required_after);
    if (Number.isNaN(when.getTime())) return null;
    return `Must be bound by ${when.toLocaleDateString("en-US", {
      month: "short",
      day: "numeric",
      year: "numeric",
    })}.`;
  } catch {
    return null;
  }
}

export function explainBindingFailure(error: unknown): string {
  const e = error as { status?: number; code?: string; message?: string } | null;
  switch (e?.code) {
    case "binding_immutable":
      return (
        "This key is already bound to an organization, and a binding cannot be " +
        "changed — it is what every charge against the key is attributed to. " +
        "Create a new key if it belongs to a different organization."
      );
    case "api_key_binding_required":
      return (
        "This key must be bound to an organization before it can be changed or " +
        "used for anything but free models."
      );
    case "organization_required":
      return (
        "Choose the organization this key should spend against. The system will " +
        "not guess: the binding is permanent and decides who pays."
      );
    case "not_org_member":
      return (
        "You are not a member of that organization, so you cannot bind a key to it."
      );
    case "org_provisioning_pending":
      return (
        "The organization is still being provisioned. This usually clears in a " +
        "moment — try again shortly."
      );
    default:
      return (
        e?.message ||
        "The key could not be bound. Try again, or contact support if it persists."
      );
  }
}
