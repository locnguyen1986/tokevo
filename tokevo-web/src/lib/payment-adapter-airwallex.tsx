import { useEffect, useRef } from "react";
import type { SDKOptions } from "@airwallex/components-sdk";

import { checkoutRedirectTarget } from "@/services/billing-service";
import type {
  CardFormHandle,
  CardFormProps,
  ConfirmPaymentResult,
  ConfirmSetupResult,
  LaunchResult,
  PaymentAdapter,
} from "./payment-adapter";

type AirwallexEnv = "demo" | "prod";

export interface SuccessDetail {
  intent?: { id?: string; status?: string };
  consent?: { id?: string; status?: string };
}

export interface ErrorDetail {
  error?: { code?: string; message?: string };
}

export interface DropInLike {
  mount(domElement: string | HTMLElement): unknown;
  unmount(): void;
  destroy(): void;
  on(event: "ready", handler: () => void): void;
  on(event: "success", handler: (e: { detail?: SuccessDetail }) => void): void;
  on(event: "error", handler: (e: { detail?: ErrorDetail }) => void): void;
  on(event: "cancel", handler: () => void): void;
  confirm?(data?: { client_secret?: string }): Promise<{ id?: string; status?: string } | undefined>;
}

export interface DropInOptions {
  mode: "payment" | "recurring";
  client_secret: string;
  currency: string;
  methods?: ["card"];
  intent_id?: string;
  customer_id?: string;
  showConfirmButton?: boolean;
  savedPaymentMethod?: { displayMode: "never"; saveMode: "disable" };
  recurringOptions?: { next_triggered_by: "merchant" | "customer"; merchant_trigger_reason?: "scheduled" | "unscheduled"; currency: string };
}

export interface Sdk {
  init(options: { env: AirwallexEnv; enabledElements: ["payments"] }): Promise<{ payments?: Payments }>;
  createElement(type: "dropIn", options: DropInOptions): Promise<DropInLike>;
}

export interface Payments {
  redirectToCheckout(props: {
    env?: AirwallexEnv;
    intent_id?: string;
    client_secret: string;
    currency: string;
    mode?: "payment" | "recurring";
    successUrl?: string;
    failUrl?: string;
  }): void | string;
}

interface AirwallexHandle extends CardFormHandle {
  readonly adapter: "airwallex";
  readonly element: DropInLike;
  readonly success: Promise<SuccessDetail>;
}

function isAirwallexHandle(handle: CardFormHandle): handle is AirwallexHandle {
  return handle.adapter === "airwallex";
}

const WRONG_ADAPTER =
  "This card form was not mounted by the Airwallex adapter, so it cannot be " +
  "confirmed. Reload and try again.";

const realSdk: Sdk = {
  init: async (options) => {
    const { init } = await import("@airwallex/components-sdk");
    return init(options satisfies SDKOptions) as Promise<{ payments?: Payments }>;
  },
  createElement: async (type, options) => {
    const { createElement } = await import("@airwallex/components-sdk");
    return createElement(
      type, options as Parameters<typeof createElement<"dropIn">>[1],
    ) as unknown as Promise<DropInLike>;
  },
};

function parseEnv(clientConfig: Record<string, unknown>): AirwallexEnv | null {
  const env = clientConfig.env;
  return env === "demo" || env === "prod" ? env : null;
}

class CancelledError extends Error {
  constructor(message = "The payment was cancelled before it was confirmed.") {
    super(message);
    this.name = "CancelledError";
  }
}

function successOf(element: DropInLike): Promise<SuccessDetail> {
  return new Promise<SuccessDetail>((resolve, reject) => {
    element.on("success", (e) => resolve(e.detail ?? {}));
    element.on("error", (e) => {
      const err = e.detail?.error;
      reject(new Error(err?.message || (err?.code ? `Airwallex refused the card (${err.code}).` : "Airwallex refused the card.")));
    });
    element.on("cancel", () => reject(new CancelledError()));
  });
}

function dropInOptions(props: Pick<CardFormProps, "mode" | "clientSecret" | "intentId" | "currency" | "customerId">): DropInOptions {
  if (props.mode === "setup") {
    return {
      mode: "recurring",
      client_secret: props.clientSecret,
      currency: props.currency,
      methods: ["card"],
      customer_id: props.customerId,
      showConfirmButton: true,
      recurringOptions: { next_triggered_by: "merchant", merchant_trigger_reason: "unscheduled", currency: props.currency },
    };
  }
  return {
    mode: "payment",
    client_secret: props.clientSecret,
    currency: props.currency,
    methods: ["card"],
    intent_id: props.intentId,
    showConfirmButton: false,
    savedPaymentMethod: { displayMode: "never", saveMode: "disable" },
  };
}

function navigateTo(url: string): void {
  window.location.assign(url);
}

function redirectTargetFor(raw: string): string | null {
  return checkoutRedirectTarget(raw, undefined, "airwallex");
}

export function createAirwallexPaymentAdapter(
  sdk: Sdk = realSdk,
  navigate: (url: string) => void = navigateTo,
  redirectTarget: (raw: string) => string | null = redirectTargetFor,
): PaymentAdapter {
  let initPromise: Promise<{ payments?: Payments }> | null = null;
  let initEnv: AirwallexEnv | null = null;
  let payments: Payments | null = null;

  function ensureInit(env: AirwallexEnv): Promise<{ payments?: Payments }> {
    if (initPromise && initEnv === env) return initPromise;
    initEnv = env;
    const attempt = sdk
      .init({ env, enabledElements: ["payments"] })
      .then((res) => {
        if (initPromise !== attempt) {
          throw new Error("The Airwallex SDK was re-initialised for another environment before this one finished; reload the page.");
        }
        payments = res.payments ?? null;
        return res;
      })
      .catch((err: unknown) => {
        if (initPromise === attempt) {
          initPromise = null;
          initEnv = null;
          payments = null;
        }
        throw err;
      });
    initPromise = attempt;
    return initPromise;
  }

  function AirwallexCardForm(props: CardFormProps) {
    const { onReady, mode, clientSecret, intentId, currency, customerId } = props;
    const container = useRef<HTMLDivElement | null>(null);
    useEffect(() => {
      if (!initPromise) {
        return;
      }
      let element: DropInLike | null = null;
      let cancelled = false;
      void initPromise
        .then(() => sdk.createElement("dropIn", dropInOptions({ mode, clientSecret, intentId, currency, customerId })))
        .then((el) => {
          if (cancelled || !container.current) {
            el.destroy();
            return;
          }
          element = el;
          el.mount(container.current);
          const success = successOf(el);
          success.catch(() => undefined);
          el.on("ready", () => {
            if (!cancelled) {
              const handle: AirwallexHandle = { adapter: "airwallex", element: el, success, providerConfirms: mode === "setup" };
              onReady(handle);
            }
          });
        })
        .catch(() => {
          if (!cancelled) onReady(null);
        });
      return () => {
        cancelled = true;
        onReady(null);
        element?.destroy();
      };
    }, [onReady, mode, clientSecret, intentId, currency, customerId]);
    if (!initPromise) {
      return (
        <p className="text-sm text-muted-foreground">
          The payment form is still loading. If this persists, reload the page.
        </p>
      );
    }
    return <div ref={container} data-testid="airwallex-drop-in" data-mode={mode} className="min-h-[12rem]" />;
  }

  return {
    kind: "airwallex",
    provider: "airwallex",

    async load(clientConfig) {
      const env = parseEnv(clientConfig);
      if (!env) {
        throw new Error(
          "The billing service published no Airwallex environment (expected `demo` or `prod`), " +
            "so the Airwallex drop-in cannot be initialised.",
        );
      }
      await ensureInit(env);
    },

    CardForm: AirwallexCardForm,

    async confirmSetup(_ref, form): Promise<ConfirmSetupResult> {
      if (!isAirwallexHandle(form)) return { error: WRONG_ADAPTER };
      try {
        const detail = await form.success;
        const id = detail.consent?.id;
        if (!id) {
          return {
            error:
              "Airwallex verified the card but did not name the consent. It may still appear " +
              "in your saved cards in a moment.",
          };
        }
        return { payment_method_id: id };
      } catch (err) {
        return { error: err instanceof Error ? err.message : "The card could not be saved." };
      }
    },

    async confirmPayment(_ref, form): Promise<ConfirmPaymentResult> {
      if (!isAirwallexHandle(form)) return { error: WRONG_ADAPTER };
      if (!form.element.confirm) return { error: "The Airwallex drop-in cannot be confirmed from this page." };
      try {
        const intent = await form.element.confirm({});
        return { status: intent?.status ?? "unknown" };
      } catch (err) {
        return { error: err instanceof Error && err.message ? err.message : "The payment could not be confirmed." };
      }
    },

    async handleNextAction(input): Promise<ConfirmPaymentResult> {
      if (!initPromise) return { error: "The Airwallex SDK is not loaded." };
      if (!input.intentId || !input.clientSecret) {
        return { error: "The billing service returned no payment intent to complete the card check for." };
      }
      if (typeof document === "undefined") return { error: "The Airwallex challenge needs a browser document." };
      const overlay = document.createElement("div");
      overlay.setAttribute("data-testid", "airwallex-next-action");
      overlay.style.cssText =
        "position:fixed;inset:0;z-index:1000;display:flex;align-items:center;justify-content:center;background:rgba(0,0,0,.5)";
      const box = document.createElement("div");
      box.style.cssText = "background:#fff;border-radius:8px;padding:16px;min-width:20rem;max-width:32rem";
      const close = document.createElement("button");
      close.type = "button";
      close.textContent = "Cancel";
      close.setAttribute("data-testid", "airwallex-next-action-cancel");
      close.style.cssText = "display:block;margin:0 0 8px auto";
      let cancelChallenge: (() => void) | null = null;
      let wasCancelled = false;
      const cancelled = new Promise<never>((_, reject) => {
        cancelChallenge = () => {
          wasCancelled = true;
          reject(new CancelledError("The card check was closed before it finished."));
        };
      });
      cancelled.catch(() => undefined);
      close.onclick = () => cancelChallenge?.();
      box.appendChild(close);
      overlay.appendChild(box);
      document.body.appendChild(overlay);
      let element: DropInLike | null = null;
      try {
        const creating = sdk.createElement("dropIn", {
          mode: "payment",
          client_secret: input.clientSecret,
          currency: input.currency,
          methods: ["card"],
          intent_id: input.intentId,
          showConfirmButton: true,
          savedPaymentMethod: { displayMode: "never", saveMode: "disable" },
        });
        creating.then((late) => { if (wasCancelled) late.destroy(); }, () => undefined);
        element = await Promise.race([creating, cancelled]);
        element.mount(box);
        const success = successOf(element);
        const detail = await Promise.race([success, cancelled]);
        return { status: detail.intent?.status ?? "unknown" };
      } catch (err) {
        return { error: err instanceof Error && err.message ? err.message : "The card issuer declined the check." };
      } finally {
        element?.destroy();
        overlay.remove();
      }
    },

    async launchHosted(launch, urls, currency): Promise<LaunchResult> {
      if (!launch.intent_id || !launch.client_secret) {
        return { error: "The billing service returned no intent to launch the Airwallex hosted page from." };
      }
      if (!initPromise || !initEnv) return { error: "The Airwallex SDK is not loaded." };
      await initPromise;
      if (!payments) return { error: "The Airwallex SDK exposed no payments surface, so the hosted page cannot be launched." };
      const handed = payments.redirectToCheckout({
        env: initEnv,
        intent_id: launch.intent_id,
        client_secret: launch.client_secret,
        currency,
        mode: "payment",
        successUrl: urls.successUrl,
      });
      if (typeof handed === "string") {
        const target = redirectTarget(handed);
        if (!target) {
          return { error: "The Airwallex SDK handed back a hosted-page address this app will not open, so the purchase was not launched." };
        }
        navigate(target);
      }
      return { launched: true };
    },
  };
}
