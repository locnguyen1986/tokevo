import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";
import { billingKnownDisabled } from "@tokevo/session/deployment-store";

declare const TOKEVO_API_BASE_URL: string;

const OPS = `${TOKEVO_API_BASE_URL}v1/admin/billing/ops`;

function qs(params: object): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params as Record<string, string | number | boolean | undefined | null>)) {
    if (v === undefined || v === null || v === "" || v === false) continue;
    q.set(k, String(v));
  }
  const s = q.toString();
  return s ? `?${s}` : "";
}

export type ActivationState = "DISABLED" | "SHADOW" | "ENFORCING" | "ENFORCED" | "PAUSED_CLOSED";

export const ACTIVATION_STATES: ActivationState[] = ["DISABLED", "SHADOW", "ENFORCING", "ENFORCED", "PAUSED_CLOSED"];

export interface WalletStateTotals {
  activation_state: string;
  count: number;
  ledger_balance: string;
  outstanding_debt: string;
  reserved_authorizations: string;
  purchased_principal: string;
  lifetime_settled_spend: string;
}

export interface DepositStatusTotals {
  payment_status: string;
  count: number;
  gross_minor: number;
  fee_minor: number;
  credited_principal: string;
}

export interface DailyDeposits {
  day: string;
  count: number;
  credited_principal: string;
  fee_minor: number;
}

export interface StateCount {
  state: string;
  count: number;
  amount?: string;
}

export interface BillingReport {
  as_of: string;
  since: string;
  wallets: {
    total: number;
    frozen: number;
    auto_topup_enabled: number;
    by_activation_state: WalletStateTotals[];
  };
  deposits: {
    by_payment_status: DepositStatusTotals[];
    credited_daily: DailyDeposits[];
  };
  inbox_by_state: StateCount[];
  refunds_by_state: StateCount[];
  disputes_by_state: StateCount[];
  active_fee_schedules: number;
}

export interface OpsWallet {
  billing_subject_id: string;
  display_name: string;
  is_personal: boolean;
  activation_state: string;
  activation_effective_at?: string;
  frozen: boolean;
  frozen_at?: string;
  frozen_reason?: string;
  version: number;
  ledger_balance: string;
  available: string;
  outstanding_debt: string;
  reserved_authorizations: string;
  reserved_refunds: string;
  purchased_principal: string;
  lifetime_settled_spend: string;
  auto_topup_enabled: boolean;
  auto_topup_threshold: string;
  auto_topup_amount: string;
  provider_customers?: Record<string, string>;
  created_at: string;
  updated_at: string;
}

export interface FreezeHold {
  hold_id: string;
  kind: string;
  key: string;
  reason: string;
  actor?: string;
  placed_at: string;
  age_seconds: number;
  released_at?: string;
  release_reason?: string;
  release_actor?: string;
}

export interface WalletDetail {
  wallet: OpsWallet;
  recent_deposits?: OpsDeposit[];
  freeze_holds?: FreezeHold[];
  as_of: string;
}

export interface WalletListParams {
  activation_state?: string;
  frozen?: boolean;
  q?: string;
  limit?: number;
}

export interface DepositQuote {
  currency?: string;
  principal_minor?: number;
  fee_minor?: number;
  tax_minor?: number;
  gross_minor?: number;
  fee_schedule_id?: string;
  [key: string]: unknown;
}

export interface OpsDeposit {
  deposit_id: string;
  status: string;
  payment_status: string;
  credited_principal: string;
  credited_at?: string;
  debt_repaid_amount: string;
  refunded_total: string;
  reversed_total: string;
  quote: DepositQuote;
  livemode: boolean;
  provider?: string;
  checkout_session_id?: string;
  payment_intent_id?: string;
  failure_code?: string;
  failure_message?: string;
  needs_attention: boolean;
  needs_attention_since?: string;
  manually_closed_at?: string;
  manual_close_reason?: string;
  deposit_kind: string;
  receipt_url?: string;
  created_at: string;
  updated_at: string;
  age_seconds: number;
  reconcile_attempts: number;
  next_reconcile_at: string;
  last_reconciled_at?: string;
  last_error?: string;
  parked_at?: string;
  park_reason?: string;
  billing_subject_id: string;
}

export interface InboxEvent {
  provider_event_id: string;
  provider?: string;
  event_type: string;
  state: string;
  livemode: boolean;
  age_seconds: number;
  attempts: number;
  next_attempt_at: string;
  last_error?: string;
  settlement_command?: string;
  deposit_id?: string;
  claimed_by?: string;
  claim_expires_at?: string;
  replayed_at?: string;
  replayed_by?: string;
  received_at: string;
  processed_at?: string;
}

export interface RefundOrder {
  refund_order_id: string;
  provider?: string;
  deposit_id: string;
  billing_subject_id: string;
  state: string;
  amount: string;
  currency: string;
  provider_refund_id?: string;
  provider_refund_status?: string;
  failure_reason?: string;
  actor: string;
  on_behalf_of?: string;
  reason: string;
  age_seconds: number;
}

export interface Dispute {
  dispute_id: string;
  provider?: string;
  provider_dispute_id?: string;
  deposit_id: string;
  billing_subject_id: string;
  state: string;
  provider_status: string;
  reason?: string;
  provider_charge_id: string;
  livemode: boolean;
  amount: string;
  debited_amount: string;
  platform_loss_amount: string;
  compensated_amount: string;
  opened_at: string;
  age_seconds: number;
  state_at: string;
  evidence_due_at?: string;
  closed_at?: string;
  wallet_frozen: boolean;
  wallet_frozen_reason?: string;
  active_freeze_holds: number;
  outstanding_debt: string;
  write_off_review_amount?: string;
}

export interface FeeSchedule {
  fee_schedule_id: string;
  version: number;
  currency: string;
  applies_to: string;
  effective_from: string;
  effective_to?: string;
  active: boolean;
  percentage_rate: string;
  min_fee_minor: number;
  min_principal_minor: number;
  max_principal_minor: number;
  minor_unit_scale: number;
  rounding_mode: string;
  collects_tax: boolean;
  notes?: string;
  created_at: string;
}

export interface ReasonedAction {
  reason: string;
}

export interface WriteOffDecision extends ReasonedAction {
  decision: "customer_debt" | "platform_loss";
}

export interface ActivationChange extends ReasonedAction {
  state: ActivationState;
  effective_at?: string;
  force?: boolean;
}

export interface RefundRequest extends ReasonedAction {
  requested_amount: string;
}

export interface ReconcileRequest extends ReasonedAction {
  checkout_session_id?: string;
  provider_payment_id?: string;
}

function requireReason<T extends ReasonedAction>(body: T): T {
  if (!body.reason || !body.reason.trim()) {
    throw new Error("A reason is required for every billing operator action.");
  }
  return { ...body, reason: body.reason.trim() };
}

export class BillingUnavailableError extends Error {
  constructor() {
    super("Billing is not available on this deployment.");
    this.name = "BillingUnavailableError";
  }
}

function opsFetch<T>(url: string, init?: Parameters<typeof fetchJsonWithAuth>[1]): Promise<T> {
  if (billingKnownDisabled()) return Promise.reject(new BillingUnavailableError());
  return init ? fetchJsonWithAuth<T>(url, init) : fetchJsonWithAuth<T>(url);
}

async function post<T>(path: string, body: ReasonedAction): Promise<T> {
  const result = await opsFetch<T>(`${OPS}${path}`, {
    method: "POST",
    body: JSON.stringify(requireReason(body)),
  });
  notifyAdminWriteOccurred();
  return result as T;
}

export const billingAdminService = {
  report: (days?: number) => opsFetch<BillingReport>(`${OPS}/report${qs({ days })}`),
  wallets: (p: WalletListParams = {}) =>
    opsFetch<{ wallets: OpsWallet[]; count: number; as_of: string }>(`${OPS}/wallets${qs(p)}`),
  wallet: (subject: string) => opsFetch<WalletDetail>(`${OPS}/wallets/${encodeURIComponent(subject)}`),
  freezeHolds: (subject: string, history = false) =>
    opsFetch<{ holds: FreezeHold[]; active_holds: number; frozen: boolean }>(
      `${OPS}/wallets/${encodeURIComponent(subject)}/freeze-holds${qs({ history: history ? 1 : undefined })}`,
    ),
  feeSchedules: () => opsFetch<{ fee_schedules: FeeSchedule[]; count: number; as_of: string }>(`${OPS}/fee-schedules`),
  deposits: (p: { min_age_seconds?: number; limit?: number } = {}) =>
    opsFetch<{ deposits: OpsDeposit[]; count: number; oldest_age_seconds: number; as_of: string }>(`${OPS}/deposits${qs(p)}`),
  inbox: (p: { state?: string; min_age_seconds?: number; limit?: number } = {}) =>
    opsFetch<{ events: InboxEvent[]; count: number; as_of: string }>(`${OPS}/inbox${qs(p)}`),
  refundOrders: (p: { in_flight?: boolean; billing_subject_id?: string; deposit_id?: string } = {}) =>
    opsFetch<{ refund_orders: RefundOrder[]; count: number }>(`${OPS}/refund-orders${qs(p)}`),
  disputes: (p: { state?: string; limit?: number } = {}) =>
    opsFetch<{ disputes: Dispute[]; count: number; as_of?: string }>(`${OPS}/disputes${qs(p)}`),

  setActivation: (subject: string, body: ActivationChange) =>
    post<unknown>(`/wallets/${encodeURIComponent(subject)}/activation`, body),
  overrideFreeze: (subject: string, body: ReasonedAction) =>
    post<unknown>(`/wallets/${encodeURIComponent(subject)}/freeze-override`, body),
  closeDeposit: (id: string, body: ReasonedAction) => post<unknown>(`/deposits/${encodeURIComponent(id)}/close`, body),
  reconcileDeposit: (id: string, body: ReconcileRequest) =>
    post<unknown>(`/deposits/${encodeURIComponent(id)}/reconcile`, body),
  refundDeposit: (id: string, body: RefundRequest) => post<unknown>(`/deposits/${encodeURIComponent(id)}/refund`, body),
  replayEvent: (id: string, body: ReasonedAction) => post<unknown>(`/inbox/${encodeURIComponent(id)}/replay`, body),
  decideWriteOff: (id: string, body: WriteOffDecision) =>
    post<unknown>(`/disputes/${encodeURIComponent(id)}/write-off`, body),
  closeDispute: (id: string, body: ReasonedAction) => post<unknown>(`/disputes/${encodeURIComponent(id)}/close`, body),
};
