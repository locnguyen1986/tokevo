export function formatAmount(
  raw: string | null | undefined,
  currency: string | null | undefined,
  minFractionDigits = 2,
): string {
  const parsed = parseDecimal(raw);
  if (!parsed) return `—`;

  const { negative, intPart } = parsed;
  let fracPart = parsed.fracPart.replace(/0+$/, "");
  if (fracPart.length < minFractionDigits) {
    fracPart = fracPart.padEnd(minFractionDigits, "0");
  }

  const symbol = currencySymbol(currency);
  const grouped = groupThousands(stripLeadingZeros(intPart));
  const fraction = fracPart ? `.${fracPart}` : "";
  return `${negative ? "-" : ""}${symbol}${grouped}${fraction}`;
}

export function isPositiveAmount(raw: string | null | undefined): boolean {
  const parsed = parseDecimal(raw);
  if (!parsed || parsed.negative) return false;
  return !isExactZero(parsed.intPart, parsed.fracPart);
}

type AmountState = "positive" | "zero_or_below" | "unreadable";

function amountState(raw: string | null | undefined): AmountState {
  const parsed = parseDecimal(raw);
  if (!parsed) return "unreadable";
  if (parsed.negative && !isExactZero(parsed.intPart, parsed.fracPart)) {
    return "zero_or_below";
  }
  return isExactZero(parsed.intPart, parsed.fracPart) ? "zero_or_below" : "positive";
}

export function isZeroOrBelow(raw: string | null | undefined): boolean {
  return amountState(raw) !== "positive";
}

interface ParsedDecimal {
  negative: boolean;
  intPart: string;
  fracPart: string;
}

function parseDecimal(raw: string | null | undefined): ParsedDecimal | null {
  if (raw === null || raw === undefined) return null;
  const trimmed = String(raw).trim();
  if (!/^-?\d+(\.\d+)?$/.test(trimmed)) return null;
  const negative = trimmed.startsWith("-");
  const body = negative ? trimmed.slice(1) : trimmed;
  const [intPart, fracPart = ""] = body.split(".");
  return { negative, intPart, fracPart };
}

function isExactZero(intPart: string, fracPart: string): boolean {
  return /^0*$/.test(intPart) && /^0*$/.test(fracPart);
}

function stripLeadingZeros(s: string): string {
  const stripped = s.replace(/^0+/, "");
  return stripped === "" ? "0" : stripped;
}

function groupThousands(intPart: string): string {
  return intPart.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

export function currencySymbol(currency: string | null | undefined): string {
  switch ((currency ?? "").toUpperCase()) {
    case "":
      return "";
    case "USD":
      return "$";
    case "EUR":
      return "€";
    case "GBP":
      return "£";
    default:
      return `${(currency ?? "").toUpperCase()} `;
  }
}

export type WalletTone = "ok" | "warning" | "blocked";

interface WalletState {
  kind:
    | "stale"
    | "frozen"
    | "in_debt"
    | "empty"
    | "unenrolled"
    | "unknown"
    | "unreadable"
    | "ok";
  tone: WalletTone;
  title: string;
  detail: string;
  canDeposit: boolean;
}

export function walletState(
  credits: BillingCredits | null,
  stale = false,
): WalletState | null {
  if (!credits) return null;

  if (stale) {
    return {
      kind: "stale",
      tone: "warning",
      title: "Showing your last known balance",
      detail:
        "The balance could not be re-read just now, so the figures below are " +
        `as they stood at ${credits.as_of || "the last successful read"} and ` +
        "may be out of date. Nothing about the current state of this " +
        "organization's billing can be told from them.",
      canDeposit: true,
    };
  }

  if (credits.frozen) {
    return {
      kind: "frozen",
      tone: "blocked",
      title: "Billing is frozen",
      detail:
        credits.frozen_reason?.trim() ||
        "This organization's billing is frozen pending review of a payment dispute. " +
          "Your balance stays visible and deposits are still accepted; inference is " +
          "refused until the freeze is lifted.",
      canDeposit: true,
    };
  }

  if (amountState(credits.outstanding_debt) === "unreadable") {
    return {
      kind: "unreadable",
      tone: "warning",
      title: "Balance could not be read",
      detail:
        "The billing service answered without a usable figure for money owed. " +
        "Whether anything is outstanding is not something this screen can tell " +
        "you — contact support rather than assuming either way.",
      canDeposit: true,
    };
  }

  if (isPositiveAmount(credits.outstanding_debt)) {
    return {
      kind: "in_debt",
      tone: "blocked",
      title: "Outstanding balance owed",
      detail:
        `A reversed payment left ${formatAmount(credits.outstanding_debt, credits.currency)} owed. ` +
        "Paid and free models are both refused until it is cleared. Your next deposit " +
        "repays the debt first; whatever remains becomes spendable credit.",
      canDeposit: true,
    };
  }

  const activation = activationOf(credits);

  if (activation === "unenforced") {
    return {
      kind: "unenrolled",
      tone: "ok",
      title: "Billing is not enforced for this organization",
      detail:
        "Requests are served and recorded, but nothing is charged. You can add " +
        "credit ahead of enforcement.",
      canDeposit: true,
    };
  }

  if (activation === "unknown") {
    return {
      kind: "unknown",
      tone: "warning",
      title: "Billing state unclear",
      detail:
        `The billing service reported an activation state this app does not ` +
        `recognise${credits.activation_state ? ` (“${credits.activation_state}”)` : ""}. ` +
        "The balance below is what the service reports; whether requests are " +
        "charged against it is not something this screen can tell you. Nor is " +
        "what a purchase would do here — contact support before adding credit.",
      canDeposit: true,
    };
  }

  if (amountState(credits.available) === "unreadable") {
    return {
      kind: "unreadable",
      tone: "warning",
      title: "Balance could not be read",
      detail:
        "The billing service answered without a usable balance figure. That " +
        "says nothing about whether you have credit — contact support rather " +
        "than assuming either way.",
      canDeposit: true,
    };
  }

  if (isZeroOrBelow(credits.available)) {
    return {
      kind: "empty",
      tone: "warning",
      title: "No credit available",
      detail:
        "Paid models are refused with HTTP 402 until you add funds. Free models " +
        "continue to work while the balance is not negative.",
      canDeposit: true,
    };
  }

  return {
    kind: "ok",
    tone: "ok",
    title: "Billing is active",
    detail: `${formatAmount(credits.available, credits.currency)} available to spend.`,
    canDeposit: true,
  };
}

type Activation = "enforced" | "unenforced" | "unknown";

function activationOf(credits: BillingCredits): Activation {
  switch ((credits.activation_state ?? "").toUpperCase()) {
    case "ENFORCED":
      return "enforced";
    case "DISABLED":
    case "SHADOW":
      return "unenforced";
    default:
      return "unknown";
  }
}

export function reservedNote(credits: BillingCredits | null): string | null {
  if (!credits || !isPositiveAmount(credits.reserved)) return null;
  return (
    `${formatAmount(credits.reserved, credits.currency)} is reserved for pending requests or refunds. ` +
    "Holds are released or captured when those operations settle."
  );
}

export type RefusalAction = "top_up" | "view_balance";

export interface RefusalExplanation {
  code: string;
  title: string;
  detail: string;
  action?: RefusalAction;
  actionLabel?: string;
  retryable: boolean;
  retryAfterSeconds?: number;
}

export function explainRefusal(error: unknown): RefusalExplanation | null {
  if (!error || typeof error !== "object") return null;
  const e = error as {
    status?: number;
    code?: string;
    message?: string;
    billing?: BillingRefusalDetail;
  };
  if (typeof e.status !== "number") return null;

  const code = e.billing?.code || e.code || "";
  const detail = e.message || "";
  const retryable = e.billing?.retryable ?? false;
  const retryAfterSeconds = e.billing?.retry_after_seconds;

  const base: RefusalExplanation = {
    code,
    title: titleForRefusal(e.status, code),
    detail,
    retryable,
    retryAfterSeconds,
  };

  if (e.billing?.top_up_url) {
    base.action = "top_up";
    base.actionLabel = "Add credit";
  } else if (e.billing?.balance_url) {
    base.action = "view_balance";
    base.actionLabel = "View balance";
  }
  return base;
}

function titleForRefusal(status: number, code: string): string {
  switch (code) {
    case "insufficient_credit":
      return "Not enough credit";
    case "billing_frozen":
      return "Billing is frozen";
    case "not_safely_billable":
      return "This request cannot be priced";
    case "billing_unavailable":
      return "Billing is temporarily unavailable";
    case "principal_provisioning":
    case "org_provisioning_pending":
      return "Your organization is still being set up";
    default:
      if (status === 402) return "Payment required";
      if (status === 403) return "Refused";
      if (status === 503) return "Temporarily unavailable";
      return "Request refused";
  }
}

interface DepositRow {
  id: string;
  status: string;
  tone: WalletTone;
  stale: boolean;
  needsAttention: boolean;
  creditedLabel: string;
  reductionNote: string | null;
  createdAt: string;
}

export function depositRow(
  deposit: BillingDeposit,
  stale = false,
  now: Date = new Date(),
): DepositRow {
  const currency = deposit.quote?.currency;

  const notes: string[] = [];
  if (isPositiveAmount(deposit.debt_repaid_amount)) {
    notes.push(
      `${formatAmount(deposit.debt_repaid_amount, currency)} repaid outstanding debt`,
    );
  }
  if (isPositiveAmount(deposit.refunded_total)) {
    notes.push(`${formatAmount(deposit.refunded_total, currency)} refunded`);
  }
  if (isPositiveAmount(deposit.reversed_total)) {
    notes.push(
      `${formatAmount(deposit.reversed_total, currency)} reversed by a chargeback`,
    );
  }
  if (deposit.failure_message) notes.push(deposit.failure_message);
  if (deposit.manual_close_reason) {
    notes.push(`closed by support: ${deposit.manual_close_reason}`);
  }
  const needsAttention =
    deposit.needs_attention === true && UNFINISHED_STATUSES.has(deposit.status);
  if (needsAttention) {
    const waiting = waitingLabel(deposit.needs_attention_since, now);
    notes.push(
      waiting
        ? `not progressing automatically for ${waiting} — support has been notified`
        : "not progressing automatically — support has been notified",
    );
  }
  if (stale) {
    notes.push("could not be re-read — this row may be out of date");
  }

  return {
    id: deposit.deposit_id,
    status: deposit.status,
    stale,
    needsAttention,
    tone: stale ? demote(depositTone(deposit)) : depositTone(deposit),
    creditedLabel: formatAmount(deposit.credited_principal, currency),
    reductionNote: notes.length ? notes.join(" · ") : null,
    createdAt: deposit.created_at,
  };
}

const UNFINISHED_STATUSES: ReadonlySet<string> = new Set(["pending", "paid_pending_credit"]);

export function waitingLabel(
  sinceIso: string | null | undefined,
  now: Date = new Date(),
): string | null {
  if (!sinceIso) return null;
  const since = new Date(sinceIso).getTime();
  if (!Number.isFinite(since)) return null;
  const seconds = Math.floor((now.getTime() - since) / 1000);
  if (seconds < 0) return null;
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return days === 1 ? "1 day" : `${days} days`;
  const hours = Math.floor(seconds / 3600);
  if (hours >= 1) return hours === 1 ? "1 hour" : `${hours} hours`;
  const minutes = Math.floor(seconds / 60);
  if (minutes >= 1) return minutes === 1 ? "1 minute" : `${minutes} minutes`;
  return "less than a minute";
}

function demote(tone: WalletTone): WalletTone {
  return tone === "ok" ? "warning" : tone;
}

function depositTone(deposit: BillingDeposit): WalletTone {
  switch (deposit.status) {
    case "credited":
      return "ok";
    case "partially_refunded":
    case "refunded":
    case "paid_pending_credit":
    case "pending":
      return "warning";
    case "charged_back":
    case "partially_charged_back":
    case "failed":
    case "cancelled":
    case "closed":
      return "blocked";
    default:
      return "warning";
  }
}

interface CheckoutLanding {
  kind: "returned" | "cancelled";
  depositId?: string;
}

export function checkoutLanding(
  search: URLSearchParams,
): CheckoutLanding | null {
  if (search.get("checkout") === "cancelled") {
    return { kind: "cancelled" };
  }
  const depositId = search.get("deposit");
  if (!depositId) return null;
  return { kind: "returned", depositId };
}

interface LandingMessage {
  kind:
    | "checking"
    | "credited"
    | "reduced"
    | "reversed"
    | "pending"
    | "stalled"
    | "cancelled"
    | "failed"
    | "unknown";
  tone: WalletTone;
  title: string;
  detail: string;
}

export function landingMessage(
  landing: CheckoutLanding | null,
  deposit: BillingDeposit | undefined,
  now: Date = new Date(),
): LandingMessage | null {
  if (!landing) return null;

  if (landing.kind === "cancelled") {
    return {
      kind: "cancelled",
      tone: "warning",
      title: "Checkout not completed",
      detail:
        "You returned without finishing the payment. If you did complete it, " +
        "your balance updates as soon as the provider confirms — this page does " +
        "not need to stay open.",
    };
  }

  if (!deposit) {
    return {
      kind: "checking",
      tone: "warning",
      title: "Checking your payment",
      detail: "Reading the outcome of this purchase from the billing service…",
    };
  }

  const currency = deposit.quote?.currency;

  if (deposit.needs_attention === true && UNFINISHED_STATUSES.has(deposit.status)) {
    const waiting = waitingLabel(deposit.needs_attention_since, now);
    const paid = deposit.status === "paid_pending_credit";
    return {
      kind: "stalled",
      tone: "blocked",
      title: "This purchase needs attention",
      detail:
        (paid
          ? "The provider confirmed your payment, but applying the credit did not complete automatically. "
          : "This purchase stopped progressing before it could be confirmed. ") +
        (waiting ? `It has been waiting ${waiting}. ` : "") +
        "It is no longer being retried automatically and has been flagged for " +
        "review. Contact support with the purchase id below — nothing further " +
        "is needed from your card.",
    };
  }

  switch (deposit.status) {
    case "credited": {
      const repaid = isPositiveAmount(deposit.debt_repaid_amount);
      return {
        kind: "credited",
        tone: "ok",
        title: "Payment applied",
        detail: repaid
          ? `${formatAmount(deposit.credited_principal, currency)} was applied, of ` +
            `which ${formatAmount(deposit.debt_repaid_amount, currency)} repaid an ` +
            "outstanding balance. The spendable figure is the one shown below."
          : `${formatAmount(deposit.credited_principal, currency)} ` +
            "has been credited to this organization's balance.",
      };
    }

    case "partially_refunded":
    case "refunded":
      return {
        kind: "reduced",
        tone: "warning",
        title:
          deposit.status === "refunded"
            ? "This purchase was refunded"
            : "This purchase was partly refunded",
        detail:
          `${formatAmount(deposit.credited_principal, currency)} was credited and ` +
          `${formatAmount(deposit.refunded_total, currency)} has since been refunded. ` +
          "The balance below is what the billing service last reported.",
      };

    case "charged_back":
    case "partially_charged_back":
      return {
        kind: "reversed",
        tone: "blocked",
        title:
          deposit.status === "charged_back"
            ? "This payment was reversed"
            : "This payment was partly reversed",
        detail:
          `${formatAmount(deposit.credited_principal, currency)} was credited and ` +
          `${formatAmount(deposit.reversed_total, currency)} has since been reversed by ` +
          "the card issuer. A reversal can leave an amount owed and can freeze " +
          "billing for this organization — see the balance and banners below.",
      };

    case "failed":
    case "cancelled":
    case "closed":
      return {
        kind: "failed",
        tone: "blocked",
        title: "Payment did not complete",
        detail:
          (deposit.failure_message ||
            "The provider did not settle this payment. Nothing has been credited.") +
          " If your card was charged, contact support with the purchase id below.",
      };

    case "paid_pending_credit":
      return {
        kind: "pending",
        tone: "warning",
        title: "Payment received, credit pending",
        detail:
          "The provider has confirmed the payment; the credit is being applied " +
          "and appears in a moment. This page does not need to stay open.",
      };

    case "pending":
      return {
        kind: "pending",
        tone: "warning",
        title: "Payment not confirmed yet",
        detail:
          "The provider has not confirmed this payment. If you completed it, " +
          "your balance updates as soon as they do — usually within a minute.",
      };

    default:
      return {
        kind: "unknown",
        tone: "warning",
        title: "Purchase status unclear",
        detail:
          `The billing service reported a status this app does not recognise ` +
          `(“${deposit.status}”). Contact support with the purchase id if the ` +
          "balance below does not look right.",
      };
  }
}

const PLAIN_DECIMAL = /^\d+(\.\d+)?$/;

function stringOr(value: unknown): string {
  return typeof value === "string" ? value : "";
}

export interface PurchaseBounds {
  currency: string;
  minAmount: string;
  maxAmount: string;
  minFee: string;
  minorUnitScale: number;
  feeRateNumerator: number;
  feeRateDenominator: number;
  roundingMode: string;
  collectsTax: boolean;
  feeScheduleId: string;
  feeScheduleVersion: number;
}

export function purchaseBounds(
  credits: BillingCredits | null | undefined,
): PurchaseBounds | null {
  const raw = credits?.purchase;
  if (!raw) return null;

  const currency = (
    stringOr(raw.currency) ||
    stringOr(credits?.currency) ||
    ""
  ).trim();
  if (!/^[A-Za-z]{3}$/.test(currency)) return null;

  const scale = raw.minor_unit_scale;
  if (!Number.isInteger(scale) || scale < 0 || scale > 12) return null;

  if (
    typeof raw.min_amount !== "string" ||
    typeof raw.max_amount !== "string" ||
    typeof raw.min_fee !== "string"
  ) {
    return null;
  }
  const min = raw.min_amount.trim();
  const max = raw.max_amount.trim();
  const fee = raw.min_fee.trim();
  if (![min, max, fee].every((v) => PLAIN_DECIMAL.test(v))) return null;
  if (compareDecimal(min, max) > 0) return null;

  const numerator = raw.fee_rate_numerator;
  const denominator = raw.fee_rate_denominator;
  const rateUsable =
    Number.isSafeInteger(numerator) &&
    Number.isSafeInteger(denominator) &&
    numerator >= 0 &&
    denominator > 0;

  return {
    currency: currency.toUpperCase(),
    minAmount: min,
    maxAmount: max,
    minFee: fee,
    minorUnitScale: scale,
    feeRateNumerator: rateUsable ? numerator : 0,
    feeRateDenominator: rateUsable ? denominator : 0,
    roundingMode: raw.rounding_mode ?? "",
    collectsTax: raw.collects_tax === true,
    feeScheduleId: raw.fee_schedule_id ?? "",
    feeScheduleVersion: raw.fee_schedule_version ?? 0,
  };
}

export function feeNote(bounds: PurchaseBounds | null): string | null {
  if (!bounds) return null;
  const percent = ratePercent(bounds.feeRateNumerator, bounds.feeRateDenominator);
  const hasMinFee = isPositiveAmount(bounds.minFee);
  if (!percent && !hasMinFee) return null;

  const minFee = `minimum ${formatAmount(bounds.minFee, bounds.currency)}`;
  const tax = bounds.collectsTax ? ", plus tax" : "";
  if (!percent) return `A processing fee of ${minFee} is added to the payment${tax}.`;
  if (!hasMinFee) {
    return `A processing fee of ${percent} is added to the payment${tax}.`;
  }
  return `A processing fee of ${percent} (${minFee}) is added to the payment${tax}.`;
}

function ratePercent(
  numerator: number,
  denominator: number,
  maxDigits = 6,
): string | null {
  if (!Number.isSafeInteger(numerator) || !Number.isSafeInteger(denominator)) {
    return null;
  }
  if (denominator <= 0 || numerator < 0) return null;

  const den = BigInt(denominator);
  let remainder = BigInt(numerator) * 100n;
  const whole = remainder / den;
  remainder %= den;

  let fraction = "";
  for (let i = 0; i < maxDigits && remainder !== 0n; i++) {
    remainder *= 10n;
    fraction += (remainder / den).toString();
    remainder %= den;
  }
  if (remainder !== 0n) return null;

  fraction = fraction.replace(/0+$/, "");
  return fraction ? `${whole}.${fraction}%` : `${whole}%`;
}

function compareDecimal(a: string, b: string): number {
  const [aInt, aFrac = ""] = a.split(".");
  const [bInt, bFrac = ""] = b.split(".");

  const ai = aInt.replace(/^0+(?=\d)/, "");
  const bi = bInt.replace(/^0+(?=\d)/, "");
  if (ai.length !== bi.length) return ai.length < bi.length ? -1 : 1;
  if (ai !== bi) return ai < bi ? -1 : 1;

  const width = Math.max(aFrac.length, bFrac.length);
  const af = aFrac.padEnd(width, "0");
  const bf = bFrac.padEnd(width, "0");
  if (af === bf) return 0;
  return af < bf ? -1 : 1;
}

export const CANNOT_QUOTE =
  "No usable purchase limits are available, so this screen cannot say what a " +
  "valid amount is or what it would cost. Nothing has been sent. Try again " +
  "shortly, or contact support if it persists.";

export function validateAmount(
  raw: string,
  bounds: PurchaseBounds | null,
): string | null {
  if (!bounds) return CANNOT_QUOTE;
  const trimmed = raw.trim();
  if (trimmed === "") return "Enter an amount.";
  if (!fractionRule(bounds.minorUnitScale).test(trimmed)) {
    return (
      `Enter a plain amount ${describeScale(bounds.minorUnitScale)}, for ` +
      `example ${formatAmount("25", bounds.currency, 0)}` +
      (bounds.minorUnitScale > 0
        ? ` or ${formatAmount("25", bounds.currency, Math.min(2, bounds.minorUnitScale))}.`
        : ".")
    );
  }
  if (compareDecimal(trimmed, bounds.minAmount) < 0) {
    return `The minimum purchase is ${formatAmount(bounds.minAmount, bounds.currency, 0)}.`;
  }
  if (compareDecimal(trimmed, bounds.maxAmount) > 0) {
    return `The maximum purchase is ${formatAmount(bounds.maxAmount, bounds.currency, 0)}.`;
  }
  return null;
}

function fractionRule(scale: number): RegExp {
  return scale <= 0 ? /^\d+$/ : new RegExp(`^\\d+(\\.\\d{1,${scale}})?$`);
}

export function describeScale(scale: number): string {
  if (scale <= 0) return "with no decimal places";
  if (scale === 1) return "with at most one decimal place";
  if (scale === 2) return "with at most two decimal places";
  return `with at most ${scale} decimal places`;
}
