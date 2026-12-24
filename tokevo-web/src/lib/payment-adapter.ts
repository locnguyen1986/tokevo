import type { ComponentType } from "react";

import { createStripePaymentAdapter } from "./payment-adapter-stripe";
import { createAirwallexPaymentAdapter } from "./payment-adapter-airwallex";
import { createStubPaymentAdapter } from "./payment-adapter-stub";

declare const TOKEVO_STRIPE_ADAPTER: string;
declare const TOKEVO_FAKESTRIPE_URL: string;
declare const TOKEVO_FAKEAIRWALLEX_URL: string;

export type PaymentProvider = "stripe" | "airwallex";

export type PaymentAdapterKind = "stripe" | "airwallex" | "stub";

export function isPaymentProvider(v: unknown): v is PaymentProvider {
  return v === "stripe" || v === "airwallex";
}

export interface IntentRef {
  provider: PaymentProvider;
  clientSecret: string;
  intentId: string;
  currency: string;
  customerId?: string;
}

export type NextActionInput = IntentRef;

export interface CardFormHandle {
  readonly adapter: PaymentAdapterKind;
  readonly providerConfirms?: boolean;
}

export interface CardFormProps extends IntentRef {
  mode: "payment" | "setup";
  onReady: (handle: CardFormHandle | null) => void;
}

export type ConfirmSetupResult = { payment_method_id: string } | { error: string };

export type ConfirmPaymentResult = { status: string } | { error: string };

export interface HostedLaunch {
  url?: string;
  intent_id?: string;
  client_secret?: string;
}

export interface HostedReturnUrls {
  successUrl: string;
  cancelUrl: string;
}

export type LaunchResult = { launched: true } | { error: string };

export interface PaymentAdapter {
  readonly kind: PaymentAdapterKind;
  readonly provider: PaymentProvider;
  load(clientConfig: Record<string, unknown>): Promise<void>;
  CardForm: ComponentType<CardFormProps>;
  confirmSetup(ref: IntentRef, form: CardFormHandle, returnUrl: string): Promise<ConfirmSetupResult>;
  confirmPayment(ref: IntentRef, form: CardFormHandle, returnUrl: string): Promise<ConfirmPaymentResult>;
  handleNextAction(input: NextActionInput): Promise<ConfirmPaymentResult>;
  launchHosted(launch: HostedLaunch, urls: HostedReturnUrls, currency: string): Promise<LaunchResult>;
}

export function billingReturnUrl(origin: string, kind: "deposit" | "setup", id: string): string {
  const url = new URL("/settings/billing", origin);
  url.searchParams.set(kind, id);
  return url.toString();
}

interface FakeProviderUrls {
  stripe?: string;
  airwallex?: string;
}

export function selectPaymentAdapter(
  provider: PaymentProvider,
  kind: string | undefined,
  fakes: FakeProviderUrls,
): PaymentAdapter {
  if (kind === "stub") return createStubPaymentAdapter(provider, fakes[provider] ?? "");
  if (provider === "airwallex") return createAirwallexPaymentAdapter();
  return createStripePaymentAdapter();
}

const adapters = new Map<PaymentProvider, PaymentAdapter>();

function getPaymentAdapter(provider: PaymentProvider): PaymentAdapter {
  const existing = adapters.get(provider);
  if (existing) return existing;
  const kind = typeof TOKEVO_STRIPE_ADAPTER === "string" ? TOKEVO_STRIPE_ADAPTER : "real";
  const fakes: FakeProviderUrls = {
    stripe: typeof TOKEVO_FAKESTRIPE_URL === "string" ? TOKEVO_FAKESTRIPE_URL : "",
    airwallex: typeof TOKEVO_FAKEAIRWALLEX_URL === "string" ? TOKEVO_FAKEAIRWALLEX_URL : "",
  };
  const created =
    kind === "stub"
      ? createStubPaymentAdapter(provider, fakes[provider] ?? "")
      : provider === "airwallex"
        ? createAirwallexPaymentAdapter()
        : createStripePaymentAdapter();
  adapters.set(provider, created);
  return created;
}

export interface PaymentAdapterRegistry {
  get(provider: PaymentProvider): Promise<PaymentAdapter>;
  loaded(provider: PaymentProvider): PaymentAdapter | null;
  providers(): PaymentProvider[];
}

export function createPaymentAdapterRegistry(
  providers: Record<string, Record<string, unknown>>,
  factory: (provider: PaymentProvider) => PaymentAdapter = getPaymentAdapter,
): PaymentAdapterRegistry {
  const loads = new Map<PaymentProvider, Promise<PaymentAdapter>>();
  const ready = new Map<PaymentProvider, PaymentAdapter>();
  const names = Object.keys(providers).filter(isPaymentProvider);
  return {
    providers: () => names,
    loaded: (provider) => ready.get(provider) ?? null,
    get(provider) {
      const pending = loads.get(provider);
      if (pending) return pending;
      const config = providers[provider];
      if (!config) {
        return Promise.reject(
          new Error(
            `This deployment publishes no client configuration for the ${provider} payment ` +
              "provider, so its card form cannot be shown. Reload the page; if this persists, " +
              "the billing service and this app disagree about which providers are configured.",
          ),
        );
      }
      const adapter = factory(provider);
      const load = adapter
        .load(config)
        .then(() => {
          ready.set(provider, adapter);
          return adapter;
        })
        .catch((err: unknown) => {
          loads.delete(provider);
          throw err;
        });
      loads.set(provider, load);
      return load;
    },
  };
}
