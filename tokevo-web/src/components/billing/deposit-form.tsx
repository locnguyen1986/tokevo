import { useCallback, useMemo, useState } from "react";
import { Loader2 } from "lucide-react";
import { Button } from "@tokevo/ui";

import { billingService } from "@/services/billing-service";
import {
  billingReturnUrl,
  isPaymentProvider,
  type CardFormHandle,
  type IntentRef,
  type PaymentAdapter,
  type PaymentAdapterRegistry,
} from "@/lib/payment-adapter";
import {
  PurchaseAlreadyOpen,
  PurchaseProtectionUnavailable,
  UnverifiedPurchaseScope,
  useBillingStore,
} from "@/stores/billing-store";
import { useBillingAccountStore } from "@/stores/billing-account-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { cardLabel } from "./billing-account-presenters";
import {
  CANNOT_QUOTE,
  currencySymbol,
  describeScale,
  explainRefusal,
  feeNote,
  formatAmount,
  isPositiveAmount,
  purchaseBounds,
  validateAmount,
} from "./billing-presenters";
import { BillingBanner } from "./billing-banner";
import { BillingDialog } from "./billing-dialog";

const PRESETS = ["10", "25", "50", "100"];

const NEW_CARD = "new";

interface DepositFormProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  description: string;
  orgId: number;
  disabled?: boolean;
  disabledReason?: string;
  adapters: PaymentAdapterRegistry;
  adapterReady: boolean;
}

interface ElementsStep {
  created: BillingDepositCreated;
  ref: IntentRef;
  adapter: PaymentAdapter;
}

export function DepositForm({
  orgId,
  disabled,
  disabledReason,
  adapters,
  adapterReady,
  open,
  onOpenChange,
  description,
}: DepositFormProps) {
  const [amount, setAmount] = useState(
    () => useBillingStore.getState().pendingPurchase?.amount ?? "25",
  );
  const focusReview = useCallback((node: HTMLHeadingElement | null) => {
    node?.focus();
  }, []);
  const orgName = useOrganizationStore(
    (s) =>
      s.organizations.find((o) => o.id === orgId)?.name ?? "this organization",
  );
  const [review, setReview] = useState<{
    key: string;
    result: BillingQuoteReview;
  } | null>(null);
  const credits = useBillingStore((s) => s.credits);
  const billingGeneration = useBillingStore((s) => s.generation);
  const bounds = useMemo(() => purchaseBounds(credits), [credits]);
  const currency = bounds?.currency ?? credits?.currency;
  const fee = feeNote(bounds);
  const presets = useMemo(
    () => PRESETS.filter((p) => validateAmount(p, bounds) === null),
    [bounds],
  );
  const [localError, setLocalError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const startDeposit = useBillingStore((s) => s.startDeposit);
  const isDepositing = useBillingStore((s) => s.isDepositing);
  const depositError = useBillingStore((s) => s.depositError);
  const pending = useBillingStore((s) => s.pendingPurchase);
  const unverified = useBillingStore((s) => s.unverifiedPurchase);
  const forgetPendingPurchase = useBillingStore((s) => s.forgetPendingPurchase);
  const acknowledgeUnverifiedPurchase = useBillingStore(
    (s) => s.acknowledgeUnverifiedPurchase,
  );

  const config = useBillingAccountStore((s) => s.config);
  const cards = useBillingAccountStore((s) => s.cards);
  const elementsMode = config?.card_entry === "elements";
  const canSaveDuringPurchase = config?.default_provider === "stripe";
  const [cardChoice, setCardChoice] = useState<string>(NEW_CARD);
  const [saveCard, setSaveCard] = useState(false);
  const [step, setStep] = useState<ElementsStep | null>(null);
  const [formHandle, setFormHandle] = useState<CardFormHandle | null>(null);
  const [paying, setPaying] = useState(false);
  const onFormReady = useCallback((handle: CardFormHandle | null) => {
    setFormHandle(handle);
  }, []);
  const chosenCard =
    cards.find((c) => c.payment_method_id === cardChoice) ?? null;
  const usingSavedCard = elementsMode && chosenCard !== null;

  const reviewKey = JSON.stringify([
    orgId,
    billingGeneration,
    amount,
    currency,
    config?.card_entry,
    credits?.purchase,
    config?.default_provider,
    chosenCard?.payment_method_id,
    saveCard,
    pending?.opKey,
  ]);
  const reviewed = review?.key === reviewKey ? review.result : null;
  const validation = validateAmount(amount, bounds);
  const refusal = explainRefusal(depositError);
  const cannotQuote = bounds === null;

  function finish(depositId: string) {
    window.location.assign(
      billingReturnUrl(window.location.origin, "deposit", depositId),
    );
  }

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (validation || isDepositing || confirming || disabled) return;
    if (!bounds) {
      setLocalError(CANNOT_QUOTE);
      return;
    }
    setLocalError(null);

    const org = useOrganizationStore.getState();
    if (org.activeOrganizationId !== orgId || org.isSwitching) {
      setLocalError(
        "The active organization is changing, so this purchase was not " +
          "started. Nothing has been charged. Try again once the switch has " +
          "finished.",
      );
      return;
    }

    setConfirming(true);
    useOrganizationStore.setState({ lastError: null });
    try {
      await useOrganizationStore.getState().fetchOrganizations(true);
    } finally {
      setConfirming(false);
    }
    const confirmed = useOrganizationStore.getState();
    if (confirmed.lastError) {
      setLocalError(
        "This browser could not confirm which organization it is acting for " +
          `(${confirmed.lastError}), so the purchase was not started. Nothing ` +
          "has been charged. Try again in a moment.",
      );
      return;
    }
    if (confirmed.activeOrganizationId !== orgId || confirmed.isSwitching) {
      setLocalError(
        "This browser was acting for a different organization than the screen " +
          "showed — most likely because another tab switched it. Nothing has " +
          "been charged. Reload and try again.",
      );
      return;
    }

    if (!reviewed) {
      setConfirming(true);
      try {
        const result = await billingService.getDepositQuote(
          orgId,
          amount,
          bounds.currency,
          pending?.opKey,
        );
        const active = useOrganizationStore.getState();
        if (
          active.activeOrganizationId === orgId &&
          !active.isSwitching &&
          useBillingStore.getState().generation === billingGeneration
        ) {
          setReview({ key: reviewKey, result });
        }
      } catch (err) {
        setLocalError(
          err instanceof Error
            ? err.message
            : "Could not load the purchase quote. Try again.",
        );
      } finally {
        setConfirming(false);
      }
      return;
    }

    try {
      const created = await startDeposit(orgId, amount, bounds.currency, {
        reviewedQuoteId: reviewed.review_id,
        mode: config?.card_entry,
        paymentMethodId: usingSavedCard
          ? chosenCard.payment_method_id
          : undefined,
        savePaymentMethod:
          !usingSavedCard && elementsMode && canSaveDuringPurchase && saveCard
            ? true
            : undefined,
      });

      const after = useOrganizationStore.getState();
      if (after.activeOrganizationId !== orgId || after.isSwitching) {
        setLocalError(
          "The active organization changed while this purchase was starting, " +
            "so it was not opened. The purchase is saved as " +
            `${created.deposit_id}; resume it from the organization it belongs ` +
            "to rather than starting another one.",
        );
        return;
      }

      if (!isPaymentProvider(created.provider)) {
        setLocalError(
          "The billing service created the purchase but did not name its payment " +
            `provider, so this app cannot pay it. Quote purchase id ${created.deposit_id} to support.`,
        );
        return;
      }
      let providerAdapter: PaymentAdapter;
      try {
        providerAdapter = await adapters.get(created.provider);
      } catch (err) {
        setLocalError(
          `${err instanceof Error ? err.message : "The payment form could not be loaded."} ` +
            `The purchase is saved as ${created.deposit_id}; submitting the same amount retries it.`,
        );
        return;
      }
      const afterLoad = useOrganizationStore.getState();
      if (afterLoad.activeOrganizationId !== orgId || afterLoad.isSwitching) {
        setLocalError(
          "The active organization changed while the payment form was loading, so " +
            `the purchase was not opened. It is saved as ${created.deposit_id}; resume it ` +
            "from the organization it belongs to.",
        );
        return;
      }
      const currency = created.quote?.currency ?? bounds.currency;

      if (created.checkout_url || created.hosted_launch) {
        const launched = await providerAdapter.launchHosted(
          created.hosted_launch ?? { url: created.checkout_url },
          {
            successUrl: billingReturnUrl(
              window.location.origin,
              "deposit",
              created.deposit_id,
            ),
            cancelUrl: billingReturnUrl(
              window.location.origin,
              "deposit",
              created.deposit_id,
            ),
          },
          currency,
        );
        if ("error" in launched) {
          setLocalError(
            `${launched.error} Quote purchase id ${created.deposit_id} to support to find out ` +
              "where it stands.",
          );
        }
        return;
      }

      if (!created.client_secret) {
        setLocalError(
          "The billing service created the purchase but returned neither a " +
            "checkout link nor a card form to pay it with. Quote purchase id " +
            `${created.deposit_id} to support.`,
        );
        return;
      }

      const ref: IntentRef = {
        provider: created.provider,
        clientSecret: created.client_secret,
        intentId: created.payment_intent_id ?? "",
        currency,
      };

      if (usingSavedCard) {
        if (created.requires_action) {
          setPaying(true);
          const result = await providerAdapter.handleNextAction(ref);
          setPaying(false);
          if ("error" in result) {
            setLocalError(
              `${result.error} The purchase is saved as ${created.deposit_id}; ` +
                "submitting the same amount retries it rather than starting another.",
            );
            return;
          }
        }
        finish(created.deposit_id);
        return;
      }

      setStep({ created, ref, adapter: providerAdapter });
    } catch (err) {
      if (err instanceof UnverifiedPurchaseScope) {
        setLocalError(err.message);
        return;
      }
      if (err instanceof PurchaseAlreadyOpen) {
        setLocalError(err.message);
        return;
      }
      if (err instanceof PurchaseProtectionUnavailable) {
        setLocalError(err.message);
        return;
      }
    }
  }

  async function handlePay() {
    const acting = useOrganizationStore.getState();
    if (
      !step ||
      !formHandle ||
      paying ||
      disabled ||
      acting.isSwitching ||
      acting.activeOrganizationId !== orgId
    )
      return;
    setLocalError(null);
    setPaying(true);
    const returnUrl = billingReturnUrl(
      window.location.origin,
      "deposit",
      step.created.deposit_id,
    );
    const result = await step.adapter.confirmPayment(
      step.ref,
      formHandle,
      returnUrl,
    );
    setPaying(false);
    const active = useOrganizationStore.getState();
    if (
      active.isSwitching ||
      active.activeOrganizationId !== orgId ||
      useBillingStore.getState().generation !== billingGeneration
    )
      return;
    if ("error" in result) {
      setLocalError(result.error);
      return;
    }
    finish(step.created.deposit_id);
  }

  const gross = step?.created.quote?.gross;
  const grossCurrency = step?.created.quote?.currency ?? currency;

  const content = step ? (
    <div className="space-y-4" data-testid="deposit-pay-step">
      <BillingBanner
        tone="warning"
        title={`Pay ${formatAmount(gross, grossCurrency)} to add ${formatAmount(step.created.quote?.principal, grossCurrency)} of credit`}
        detail={
          `Credit goes to ${orgName}. Purchase ${step.created.deposit_id}. The charge includes a ` +
          `${formatAmount(step.created.quote?.fee, grossCurrency)} processing fee` +
          (step.created.quote && isPositiveAmount(step.created.quote.tax)
            ? ` and ${formatAmount(step.created.quote.tax, grossCurrency)} tax`
            : "") +
          ". Your card details go to the payment provider, not to Tokevo."
        }
      />
      <step.adapter.CardForm
        {...step.ref}
        mode="payment"
        onReady={onFormReady}
      />
      {localError && (
        <BillingBanner
          tone="blocked"
          title="The payment was not confirmed"
          detail={localError}
        />
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          onClick={() => void handlePay()}
          disabled={!formHandle || paying || disabled}
          data-testid="deposit-pay"
        >
          {paying && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
          Pay {formatAmount(gross, grossCurrency)}
        </Button>
        <Button
          type="button"
          variant="ghost"
          disabled={paying}
          onClick={() => {
            setStep(null);
            setLocalError(null);
          }}
        >
          Back
        </Button>
      </div>
    </div>
  ) : (
    <form
      onSubmit={handleSubmit}
      className="space-y-4"
      data-testid="deposit-form"
    >
      {cannotQuote && (
        <BillingBanner
          tone="warning"
          title="Credit cannot be purchased right now"
          detail={CANNOT_QUOTE}
        />
      )}

      <div className="space-y-2">
        <label htmlFor="deposit-amount" className="text-sm font-medium">
          Amount to add
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center rounded-md border px-3 py-2">
            <span className="mr-1 text-muted-foreground">
              {currencySymbol(currency)}
            </span>
            <input
              id="deposit-amount"
              inputMode="decimal"
              value={amount}
              onChange={(e) => {
                setAmount(e.target.value);
                setReview(null);
              }}
              disabled={cannotQuote}
              className="w-28 bg-transparent tabular-nums outline-none disabled:opacity-60"
              aria-describedby="deposit-amount-help"
              aria-invalid={validation !== null}
              data-testid="deposit-amount"
            />
          </div>
          {presets.map((preset) => (
            <button
              key={preset}
              type="button"
              onClick={() => {
                setAmount(preset);
                setReview(null);
              }}
              className="rounded-md border px-3 py-2 text-sm hover:bg-muted"
            >
              {formatAmount(preset, currency, 0)}
            </button>
          ))}
        </div>
        <p id="deposit-amount-help" className="text-xs text-muted-foreground">
          {validation ??
            (bounds
              ? `Between ${formatAmount(bounds.minAmount, currency, 0)} and ` +
                `${formatAmount(bounds.maxAmount, currency, 0)}, ` +
                `${describeScale(bounds.minorUnitScale)}. ` +
                (fee ??
                  "A processing fee is added to the payment and shown before you pay.")
              : CANNOT_QUOTE)}
        </p>
      </div>

      {elementsMode && cards.length > 0 && (
        <fieldset className="space-y-2" data-testid="deposit-card-picker">
          <legend className="text-sm font-medium">Pay with</legend>
          {cards.map((card) => (
            <label
              key={card.payment_method_id}
              className="flex items-center gap-2 text-sm"
            >
              <input
                type="radio"
                name="deposit-card"
                value={card.payment_method_id}
                aria-label={`${cardLabel(card)}${card.is_default ? ", default card" : ""}`}
                checked={cardChoice === card.payment_method_id}
                onChange={() => {
                  setCardChoice(card.payment_method_id);
                  setReview(null);
                }}
              />
              <span>
                {cardLabel(card)}
                {card.is_default ? (
                  <span className="ml-2 text-xs text-muted-foreground">
                    default
                  </span>
                ) : null}
              </span>
            </label>
          ))}
          <label className="flex items-center gap-2 text-sm">
            <input
              type="radio"
              name="deposit-card"
              value={NEW_CARD}
              checked={cardChoice === NEW_CARD}
              onChange={() => {
                setCardChoice(NEW_CARD);
                setReview(null);
              }}
            />
            <span>A new card</span>
          </label>
        </fieldset>
      )}
      {elementsMode && !usingSavedCard && canSaveDuringPurchase && (
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={saveCard}
            onChange={(e) => {
              setSaveCard(e.target.checked);
              setReview(null);
            }}
            data-testid="deposit-save-card"
          />
          <span>Save this card for later purchases and auto top-up</span>
        </label>
      )}

      {refusal && (
        <BillingBanner
          tone="blocked"
          title={refusal.title}
          detail={refusal.detail}
        />
      )}

      {!refusal && depositError != null && (
        <BillingBanner
          tone="blocked"
          title="The purchase could not be started"
          detail={
            depositError instanceof Error
              ? depositError.message
              : "Something went wrong reaching the billing service. Nothing has been charged."
          }
        />
      )}

      {localError && (
        <BillingBanner
          tone="blocked"
          title={
            elementsMode
              ? "The purchase was not completed"
              : "Checkout was not opened"
          }
          detail={localError}
        />
      )}

      {unverified && (
        <div className="space-y-2 rounded-md border border-destructive/30 bg-destructive/10 p-3 text-xs text-foreground">
          <p>
            A purchase was created while the active organization was changing,
            so this browser cannot say which organization it belongs to (id{" "}
            {unverified.depositId}). It will not be re-opened from here. Quote
            that id to support.
          </p>
          <button
            type="button"
            onClick={() =>
              void acknowledgeUnverifiedPurchase(unverified.depositId)
            }
            className="underline underline-offset-2"
          >
            I have quoted that id to support — unblock purchases
          </button>
        </div>
      )}

      {pending && !pending.scopeUnverified && (
        <div className="space-y-2 rounded-md border border-warning/30 bg-warning/10 p-3 text-xs text-foreground">
          <p>
            {pending.depositId ? (
              <>
                A purchase of{" "}
                {formatAmount(pending.amount, pending.currency || currency)} is
                already open (id {pending.depositId}). Submitting the same
                amount re-opens THAT payment rather than starting another one —
                a payment you walked away from can still be completed until it
                expires.
              </>
            ) : (
              <>
                A purchase of{" "}
                {formatAmount(pending.amount, pending.currency || currency)} was
                started and this browser never saw the answer. It may exist.
                Submitting the same amount asks the billing service to finish
                THAT attempt rather than making a second one.
              </>
            )}
          </p>

          <button
            type="button"
            onClick={() => void forgetPendingPurchase(orgId, pending.opKey)}
            className="underline underline-offset-2"
          >
            Start a separate purchase instead
          </button>
        </div>
      )}

      {disabled && disabledReason && (
        <p className="text-xs text-muted-foreground">{disabledReason}</p>
      )}

      {elementsMode && !adapterReady && (
        <p className="text-xs text-muted-foreground">
          The payment form is still loading…
        </p>
      )}

      {reviewed && (
        <div
          role="status"
          className="rounded-lg border p-4 space-y-2"
          data-testid="purchase-quote-review"
        >
          <h4 ref={focusReview} tabIndex={-1} className="font-medium">
            {reviewed.replayed ? "Resume existing purchase" : "Review purchase"}{" "}
            &middot; {orgName}
          </h4>
          <dl className="grid grid-cols-2 gap-2 text-sm">
            <dt>Credit added</dt>
            <dd>
              {formatAmount(reviewed.quote.principal, reviewed.quote.currency)}
            </dd>
            <dt>Processing fee</dt>
            <dd>{formatAmount(reviewed.quote.fee, reviewed.quote.currency)}</dd>
            <dt>Tax</dt>
            <dd>{formatAmount(reviewed.quote.tax, reviewed.quote.currency)}</dd>
            <dt className="font-medium">Total payment</dt>
            <dd className="font-medium">
              {formatAmount(reviewed.quote.gross, reviewed.quote.currency)}
            </dd>
          </dl>
          <p className="text-xs text-muted-foreground">
            {reviewed.replayed
              ? "This is the original purchase quote. Continuing recovers that purchase; it may already have been paid."
              : "No payment has been submitted. Changing the amount or card requires another review."}
          </p>
        </div>
      )}

      <Button
        type="submit"
        disabled={
          !!validation ||
          isDepositing ||
          confirming ||
          paying ||
          disabled ||
          (elementsMode && !adapterReady)
        }
        data-testid="deposit-submit"
      >
        {(isDepositing || confirming || paying) && (
          <Loader2 className="mr-2 h-4 w-4 animate-spin" />
        )}
        {!reviewed
          ? "Review purchase"
          : reviewed.replayed
            ? "Resume purchase"
            : usingSavedCard
              ? `Pay ${formatAmount(reviewed.quote.gross, reviewed.quote.currency)} with ${cardLabel(chosenCard)}`
              : elementsMode
                ? "Continue to payment"
                : "Continue to checkout"}
      </Button>
    </form>
  );
  return (
    <BillingDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Add credit · ${orgName}`}
      description={description}
      busy={paying || confirming || isDepositing}
      returnFocusId="add-credit"
    >
      {content}
    </BillingDialog>
  );
}
