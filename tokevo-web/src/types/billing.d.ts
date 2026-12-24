interface BillingCredits {
  ledger_balance: string;
  available: string;
  reserved: string;
  outstanding_debt: string;
  purchased_principal: string;
  lifetime_settled_spend: string;
  version: number;
  as_of: string;

  activation_state?: string;
  frozen?: boolean;
  frozen_at?: string;
  frozen_reason?: string;

  currency?: string;
  purchase?: BillingPurchaseBounds;
}

interface BillingPurchaseBounds {
  fee_schedule_id: string;
  fee_schedule_version: number;
  currency: string;
  min_amount: string;
  max_amount: string;
  min_fee: string;
  min_amount_minor: number;
  max_amount_minor: number;
  min_fee_minor: number;
  minor_unit_scale: number;
  fee_rate_numerator: number;
  fee_rate_denominator: number;
  rounding_mode: string;
  collects_tax: boolean;
}

interface BillingDepositRequest {
  reviewed_quote_id?: string;
  client_operation_key: string;
  amount: string;
  currency: string;
  mode?: BillingCardEntry;
  payment_method_id?: string;
  save_payment_method?: boolean;
}

type BillingCardEntry = "elements" | "checkout";

type BillingReceiptMode = "provider" | "stripe" | "tokevo" | "both";

type BillingPaymentProvider = "stripe" | "airwallex";

type BillingDepositKind = "checkout" | "elements" | "auto_topup";

interface BillingConfig {
  card_entry: BillingCardEntry;
  publishable_key: string;
  currency: string;
  receipt_mode: BillingReceiptMode;
  default_provider: BillingPaymentProvider | "";
  providers: Record<string, Record<string, unknown>>;
  takes_payments?: boolean;
}

interface BillingPaymentMethod {
  payment_method_id: string;
  provider: BillingPaymentProvider;
  provider_payment_method_id: string;
  brand: string;
  last4: string;
  exp_month: number;
  exp_year: number;
  is_default: boolean;
  attached_at: string;
}

interface BillingSetupIntentRequest {
  client_operation_key: string;
}

interface BillingSetupIntentCreated {
  setup_intent_id: string;
  client_secret: string;
  provider: BillingPaymentProvider;
  customer_id?: string;
}

interface BillingAutoTopup {
  enabled: boolean;
  threshold: string;
  amount: string;
  failures: number;
  disabled_reason?: string;
  last_attempt_at?: string;
  last_deposit_id?: string;
  default_payment_method?: Pick<BillingPaymentMethod, "brand" | "last4"> & {
    payment_method_id?: string;
  };
}

interface BillingAutoTopupUpdate {
  enabled: boolean;
  threshold: string;
  amount: string;
}

interface BillingQuoteReview {
  quote: BillingQuote;
  review_id: string;
  deposit_id?: string;
  replayed: boolean;
}

interface BillingQuote {
  fee_schedule_id: string;
  currency: string;
  principal: string;
  fee: string;
  tax: string;
  gross: string;
  principal_minor: number;
  fee_minor: number;
  tax_minor: number;
  gross_minor: number;
  quoted_at?: string;
}

interface BillingDepositCreated {
  deposit_id: string;
  status: string;
  provider: BillingPaymentProvider;
  checkout_url: string;
  hosted_launch?: { url?: string; intent_id?: string; client_secret?: string };
  checkout_session_id: string;
  quote: BillingQuote;
  replayed: boolean;
  checkout_expires_at?: string;
  callback_token?: string;

  payment_intent_id?: string;
  client_secret?: string;
  requires_action?: boolean;
  deposit_kind?: BillingDepositKind;
}

interface BillingDeposit {
  deposit_id: string;
  provider?: BillingPaymentProvider;
  status: string;
  payment_status: string;

  credited_principal: string;
  credited_at?: string;
  debt_repaid_amount: string;
  refunded_total: string;
  reversed_total: string;
  reversal_compensated_total: string;
  reversible_exposure: string;
  grant_id?: string;

  quote: BillingQuote;
  credit_expires_at?: string;
  credit_refundable_until?: string;

  livemode: boolean;
  checkout_session_id?: string;
  payment_intent_id?: string;
  balance_transaction_id?: string;

  failure_code?: string;
  failure_message?: string;

  manually_closed_at?: string;
  manual_close_reason?: string;

  needs_attention?: boolean;
  needs_attention_since?: string;

  receipt_url?: string;
  tokevo_receipt_url?: string;
  deposit_kind?: BillingDepositKind;
  payment_method?: Pick<BillingPaymentMethod, "brand" | "last4">;

  created_at: string;
  updated_at: string;
}

interface BillingDepositPage {
  deposits: BillingDeposit[];
  page_size: number;
  next?: BillingDepositCursor;
}

interface BillingDepositCursor {
  before: string;
  before_id: string;
}

interface BillingRefusalDetail {
  code: string;
  retryable: boolean;
  retry_after_seconds?: number;
  balance_url?: string;
  top_up_url?: string;
}

type ApiKeyBindingState = "bound" | "pending_org" | "legacy_unbound";
