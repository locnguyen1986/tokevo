import {
  explainRefusal,
  formatAmount,
  validateAmount,
  type PurchaseBounds,
  type RefusalExplanation,
  type WalletTone,
} from "./billing-presenters";
import { apiOrigin } from "@/lib/api-origin";

export interface BillingCopy {
  owner: string;
  ownerPossessive: string;
  thisOwner: string;
  pageDescription: string;
  addCreditHint: string;
  historyHint: string;
  cannotViewTitle: string;
}

export function billingCopy(isPersonal: boolean): BillingCopy {
  if (isPersonal) {
    return {
      owner: "your account",
      ownerPossessive: "Your account's",
      thisOwner: "this account",
      pageDescription:
        "Prepaid credit for your account.",
      addCreditHint: "Credit is prepaid and spent by your own API keys.",
      historyHint: "Your purchases, newest first, wherever they were made.",
      cannotViewTitle: "You cannot view billing for this account",
    };
  }
  return {
    owner: "your organization",
    ownerPossessive: "Your organization's",
    thisOwner: "this organization",
    pageDescription:
      "Prepaid credit for your organization.",
    addCreditHint: "Credit is prepaid and shared by everyone in the organization.",
    historyHint: "Purchases for this organization, newest first, wherever they were made.",
    cannotViewTitle: "You cannot view this organization's billing",
  };
}

export function isPersonalOrganization(
  org: { is_personal?: boolean } | null | undefined,
): boolean {
  return org?.is_personal === true;
}

interface CardRow {
  id: string;
  providerId: string;
  provider: string;
  label: string;
  expiry: string;
  expired: boolean;
  isDefault: boolean;
}

const BRAND_NAMES: Record<string, string> = {
  visa: "Visa",
  mastercard: "Mastercard",
  master: "Mastercard",
  amex: "American Express",
  americanexpress: "American Express",
  discover: "Discover",
  diners: "Diners Club",
  dinersclub: "Diners Club",
  jcb: "JCB",
  unionpay: "UnionPay",
  cup: "UnionPay",
  maestro: "Maestro",
};

export function cardBrandName(brand: string | null | undefined): string {
  const raw = (brand ?? "").trim();
  if (!raw) return "Card";
  const key = raw.toLowerCase().replace(/[\s_-]+/g, "");
  return BRAND_NAMES[key] ?? raw;
}

export function paymentProviderName(provider: string | null | undefined): string {
  switch ((provider ?? "").trim().toLowerCase()) {
    case "stripe":
      return "Stripe";
    case "airwallex":
      return "Airwallex";
    case "":
      return "";
    default:
      return provider!.trim();
  }
}

export function cardLabel(
  card: { brand?: string | null; last4?: string | null } | null | undefined,
): string {
  if (!card) return "No card";
  const brand = cardBrandName(card.brand);
  const last4 = (card.last4 ?? "").trim();
  return last4 ? `${brand} ending ${last4}` : brand;
}

export function cardRow(card: BillingPaymentMethod, now: Date = new Date()): CardRow {
  const month = Number.isInteger(card.exp_month) ? card.exp_month : 0;
  const year = Number.isInteger(card.exp_year) ? card.exp_year : 0;
  const hasExpiry = month >= 1 && month <= 12 && year > 0;
  const expired = hasExpiry && new Date(year, month, 1).getTime() <= now.getTime();
  const mm = String(month).padStart(2, "0");
  return {
    id: card.payment_method_id,
    providerId: card.provider_payment_method_id,
    provider: card.provider || "stripe",
    label: cardLabel(card),
    expiry: !hasExpiry
      ? "Expiry unknown"
      : expired
        ? `Expired ${mm}/${year}`
        : `Expires ${mm}/${year}`,
    expired,
    isDefault: card.is_default === true,
  };
}

export function explainCardDefault(error: unknown): { title: string; detail: string } | null {
  if (error == null) return null;
  const refusal = explainRefusal(error);
  const status = (error as { status?: number }).status;
  if (status === 409) {
    return {
      title: "This card cannot be made the default",
      detail:
        refusal?.detail ||
        "The billing service refused: the card may have been removed, or it is not attached to this account any more.",
    };
  }
  return {
    title: "The default card could not be changed",
    detail:
      refusal?.detail ||
      (error instanceof Error ? error.message : "The billing service could not be reached."),
  };
}

export function explainCardAction(
  error: unknown,
  kind: "remove" | "default" | null,
  autoTopupEnabled: boolean,
): { title: string; detail: string } | null {
  if (error == null) return null;
  if (kind === "default") return explainCardDefault(error);
  return explainCardRemoval(error, autoTopupEnabled);
}

export function explainCardRemoval(
  error: unknown,
  autoTopupEnabled: boolean,
): { title: string; detail: string; code: "last_card_auto_topup" | "other" } | null {
  if (error == null) return null;
  const status = (error as { status?: number }).status;
  const refusal = explainRefusal(error);
  if (status === 409) {
    return {
      code: "last_card_auto_topup",
      title: "This card cannot be removed yet",
      detail:
        (autoTopupEnabled
          ? "Auto top-up is on and this is the only card it could charge. "
          : "The billing service refused because auto top-up still depends on it. ") +
        "Turn auto top-up off, or add another card and make it the default, " +
        "then remove this one." +
        (refusal?.detail ? ` (${refusal.detail})` : ""),
    };
  }
  return {
    code: "other",
    title: "The card could not be removed",
    detail:
      refusal?.detail ||
      (error instanceof Error
        ? error.message
        : "The billing service could not be reached."),
  };
}

interface AutoTopupState {
  kind: "off" | "on" | "disabled_by_service" | "no_card";
  tone: WalletTone;
  title: string;
  detail: string;
}

const AUTO_TOPUP_AMOUNT_NOT_PURCHASABLE = "amount_not_purchasable";

export function autoTopupState(
  rule: BillingAutoTopup | null,
  hasDefaultCard: boolean,
  currency: string | null | undefined,
): AutoTopupState | null {
  if (!rule) return null;
  const reason = rule.disabled_reason?.trim();
  if (!rule.enabled && reason) {
    if (reason === AUTO_TOPUP_AMOUNT_NOT_PURCHASABLE) {
      return {
        kind: "disabled_by_service",
        tone: "blocked",
        title: "Auto top-up was turned off",
        detail:
          `The amount ${formatAmount(rule.amount, currency)} can no longer be bought under the ` +
          "current pricing. Choose a new amount, then turn it back on.",
      };
    }
    const failures = Number.isInteger(rule.failures) ? rule.failures : 0;
    return {
      kind: "disabled_by_service",
      tone: "blocked",
      title: "Auto top-up was turned off",
      detail:
        reason +
        (failures > 0
          ? ` (${failures} failed ${failures === 1 ? "attempt" : "attempts"}).`
          : ".") +
        " Fix the card, then turn it back on.",
    };
  }
  if (rule.enabled) {
    return {
      kind: "on",
      tone: "ok",
      title: "Auto top-up is on",
      detail:
        `When your available credit falls below ${formatAmount(rule.threshold, currency)}, ` +
        `${formatAmount(rule.amount, currency)} of credit is bought automatically` +
        (rule.default_payment_method
          ? ` and charged to ${cardLabel(rule.default_payment_method)}.`
          : "."),
    };
  }
  if (!hasDefaultCard) {
    return {
      kind: "no_card",
      tone: "warning",
      title: "Auto top-up needs a saved card",
      detail:
        "Add a default card to use auto top-up.",
    };
  }
  return {
    kind: "off",
    tone: "warning",
    title: "Auto top-up is off",
    detail:
      "Your balance is not refilled automatically. Paid requests are refused " +
      "with HTTP 402 once it runs out.",
  };
}

export function validateAutoTopup(
  threshold: string,
  amount: string,
  bounds: PurchaseBounds | null,
): { threshold: string | null; amount: string | null } {
  const amountError = validateAmount(amount, bounds);
  let thresholdError: string | null = null;
  const t = threshold.trim();
  if (!bounds) {
    thresholdError = amountError;
  } else if (t === "") {
    thresholdError = "Enter a threshold.";
  } else if (!thresholdRule(bounds.minorUnitScale).test(t)) {
    thresholdError =
      bounds.minorUnitScale <= 0
        ? "Enter a whole amount, with no decimal places."
        : `Enter a plain amount with at most ${bounds.minorUnitScale} decimal places.`;
  } else if (Number(t) === 0) {
    thresholdError = "Enter a threshold above zero: the top-up is bought when the balance falls below it.";
  }
  return { threshold: thresholdError, amount: amountError };
}

function thresholdRule(scale: number): RegExp {
  return scale <= 0 ? /^\d+$/ : new RegExp(`^\\d+(\\.\\d{1,${scale}})?$`);
}

export function editableAmount(raw: string | undefined | null): string {
  const s = (raw ?? "").trim();
  if (s === "") return "";
  if (!/^-?\d*(\.\d*)?$/.test(s)) return s;
  let out = s;
  if (out.includes(".")) {
    out = out.replace(/0+$/, "").replace(/\.$/, "");
  }
  if (out === "" || out === "-" || Number(out) === 0) return "";
  return out;
}

export function estimateGross(
  principal: string,
  bounds: PurchaseBounds | null,
): { fee: string; gross: string } | null {
  if (!bounds) return null;
  if (validateAmount(principal, bounds) !== null) return null;
  if (bounds.feeRateDenominator <= 0) return null;
  const scale = bounds.minorUnitScale;
  const principalMinor = toMinor(principal.trim(), scale);
  const minFeeMinor = toMinor(bounds.minFee, scale);
  if (principalMinor === null || minFeeMinor === null) return null;

  const num = BigInt(bounds.feeRateNumerator);
  const den = BigInt(bounds.feeRateDenominator);
  const scaled = principalMinor * num;
  let fee = scaled / den;
  const remainder = scaled % den;
  switch (bounds.roundingMode) {
    case "ceil":
      if (remainder !== 0n) fee += 1n;
      break;
    case "floor":
      break;
    default:
      if (remainder !== 0n && remainder * 2n >= den) fee += 1n;
      break;
  }
  if (fee < minFeeMinor) fee = minFeeMinor;
  return {
    fee: fromMinor(fee, scale),
    gross: fromMinor(principalMinor + fee, scale),
  };
}

function toMinor(amount: string, scale: number): bigint | null {
  if (!/^\d+(\.\d+)?$/.test(amount)) return null;
  const [intPart, frac = ""] = amount.split(".");
  const keep = frac.slice(0, scale);
  if (/[1-9]/.test(frac.slice(scale))) return null;
  return BigInt(intPart + keep.padEnd(scale, "0"));
}

function fromMinor(minor: bigint, scale: number): string {
  const digits = minor.toString().padStart(scale + 1, "0");
  if (scale === 0) return digits;
  return `${digits.slice(0, -scale)}.${digits.slice(-scale)}`;
}

type AutoTopupRefusal = Omit<RefusalExplanation, "action"> & {
  action?: "add_card" | "top_up" | "view_balance";
};

export function explainAutoTopupRefusal(
  error: unknown,
  wasEnabling: boolean,
): AutoTopupRefusal | null {
  if (error == null) return null;
  const base = explainRefusal(error);
  if (!base) {
    return {
      code: "",
      title: "Auto top-up could not be saved",
      detail:
        error instanceof Error
          ? error.message
          : "The billing service could not be reached. Nothing was changed.",
      retryable: true,
    };
  }
  const status = (error as { status?: number }).status;
  if (status === 422 && wasEnabling) {
    return {
      ...base,
      title: "Add a card before turning auto top-up on",
      detail:
        base.detail ||
        "The billing service needs a default card to charge. Save one and make it the default.",
      action: "add_card",
      actionLabel: "Go to saved cards",
    };
  }
  return {
    ...base,
    title:
      base.title === "Request refused" ? "Auto top-up could not be saved" : base.title,
  };
}

export function receiptLink(
  deposit: Pick<BillingDeposit, "receipt_url" | "tokevo_receipt_url">,
): { href: string; label: string; source: "tokevo" | "provider" } | null {
  const tokevo = safeReceiptUrl(deposit.tokevo_receipt_url);
  if (tokevo) return { href: tokevo, label: "Receipt", source: "tokevo" };
  const provider = safeReceiptUrl(deposit.receipt_url);
  if (provider) return { href: provider, label: "Receipt", source: "provider" };
  return null;
}

function safeReceiptUrl(raw: string | undefined): string | null {
  if (!raw) return null;
  let parsed: URL;
  try {
    parsed = raw.startsWith("/") ? new URL(raw, apiOrigin()) : new URL(raw);
  } catch {
    return null;
  }
  if (parsed.protocol === "https:") return parsed.toString();
  if (parsed.protocol === "http:") {
    const h = parsed.hostname.toLowerCase();
    if (h === "localhost" || h === "127.0.0.1" || h === "[::1]") {
      return parsed.toString();
    }
  }
  return null;
}

export type AutoTopupAction = "enable" | "disable" | "save_amounts";

export function autoTopupUpdate(
  action: AutoTopupAction,
  draft: { threshold: string; amount: string },
  currentlyEnabled: boolean,
): BillingAutoTopupUpdate {
  switch (action) {
    case "disable":
      return { enabled: false, threshold: "", amount: "" };
    case "enable":
      return { enabled: true, threshold: draft.threshold.trim(), amount: draft.amount.trim() };
    case "save_amounts":
      return {
        enabled: currentlyEnabled,
        threshold: draft.threshold.trim(),
        amount: draft.amount.trim(),
      };
  }
}
