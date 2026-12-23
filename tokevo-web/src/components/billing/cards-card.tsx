import { useCallback, useEffect, useRef, useState } from "react";
import { CreditCard, Loader2, Plus, Star, Trash2 } from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@tokevo/ui";

import {
  billingReturnUrl,
  isPaymentProvider,
  type CardFormHandle,
  type IntentRef,
  type PaymentAdapter,
  type PaymentAdapterRegistry,
} from "@/lib/payment-adapter";
import { useBillingAccountStore } from "@/stores/billing-account-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { BillingBanner } from "./billing-banner";
import {
  cardRow,
  explainCardAction,
  paymentProviderName,
} from "./billing-account-presenters";
import { explainRefusal } from "./billing-presenters";

const CARDS_SECTION_ID = "saved-cards";

interface CardsCardProps {
  expanded: boolean;
  onExpandedChange: (expanded: boolean) => void;
  orgId: number;
  canManage: boolean;
  adapters: PaymentAdapterRegistry;
  adapterReady: boolean;
  returnedFromSetup?: boolean;
}

type AddPhase =
  | { kind: "closed" }
  | { kind: "starting" }
  | { kind: "entering"; ref: IntentRef; adapter: PaymentAdapter }
  | { kind: "confirming"; ref: IntentRef; adapter: PaymentAdapter }
  | { kind: "waiting"; paymentMethodId: string }
  | { kind: "done"; label: string }
  | { kind: "not_yet"; paymentMethodId: string }
  | {
      kind: "error";
      message: string;
      ref?: IntentRef;
      adapter?: PaymentAdapter;
    };

export function CardsCard({
  orgId,
  canManage,
  adapters,
  adapterReady,
  returnedFromSetup = false,
  expanded,
  onExpandedChange,
}: CardsCardProps) {
  const cards = useBillingAccountStore((s) => s.cards);
  const cardsLoaded = useBillingAccountStore((s) => s.cardsLoaded);
  const cardsLoading = useBillingAccountStore((s) => s.cardsLoading);
  const cardsError = useBillingAccountStore((s) => s.cardsError);
  const cardBusyId = useBillingAccountStore((s) => s.cardBusyId);
  const cardActionError = useBillingAccountStore((s) => s.cardActionError);
  const cardActionKind = useBillingAccountStore((s) => s.cardActionKind);
  const autoTopup = useBillingAccountStore((s) => s.autoTopup);
  const loadCards = useBillingAccountStore((s) => s.loadCards);
  const beginSetup = useBillingAccountStore((s) => s.beginSetup);
  const awaitCard = useBillingAccountStore((s) => s.awaitCard);
  const abandonSetup = useBillingAccountStore((s) => s.abandonSetup);
  const setDefaultCard = useBillingAccountStore((s) => s.setDefaultCard);
  const removeCard = useBillingAccountStore((s) => s.removeCard);
  const clearCardActionError = useBillingAccountStore(
    (s) => s.clearCardActionError,
  );

  const config = useBillingAccountStore((s) => s.config);
  const [addFor, setAddFor] = useState<{ orgId: number; phase: AddPhase }>({
    orgId,
    phase: { kind: "closed" },
  });
  const add: AddPhase =
    addFor.orgId === orgId ? addFor.phase : { kind: "closed" };
  const setAdd = useCallback(
    (phase: AddPhase) => setAddFor({ orgId, phase }),
    [orgId],
  );
  const [formHandle, setFormHandle] = useState<CardFormHandle | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);

  useEffect(() => {
    void loadCards(orgId, returnedFromSetup);
  }, [orgId, returnedFromSetup, loadCards]);
  function stillActingAs(): boolean {
    const org = useOrganizationStore.getState();
    return org.activeOrganizationId === orgId && !org.isSwitching;
  }

  const onFormReady = useCallback((handle: CardFormHandle | null) => {
    setFormHandle(handle);
  }, []);
  useEffect(() => {
    if (add.kind === "entering" && formHandle?.providerConfirms)
      void confirmAdd();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [add.kind, formHandle]);

  async function openAdd() {
    setAdd({ kind: "starting" });
    try {
      const created = await beginSetup(orgId);
      if (!isPaymentProvider(created.provider)) {
        throw new Error(
          "The billing service started the card setup but did not name its payment provider.",
        );
      }
      const adapter = await adapters.get(created.provider);
      const after = useOrganizationStore.getState();
      if (after.activeOrganizationId !== orgId || after.isSwitching) {
        throw new Error(
          "The active organization changed while the card form was loading, so the card was not started. " +
            "Nothing was saved.",
        );
      }
      setAdd({
        kind: "entering",
        adapter,
        ref: {
          provider: created.provider,
          clientSecret: created.client_secret,
          intentId: created.setup_intent_id,
          currency: config?.currency ?? "",
          customerId: created.customer_id,
        },
      });
    } catch (err) {
      const refusal = explainRefusal(err);
      setAdd({
        kind: "error",
        message:
          refusal?.detail ||
          (err instanceof Error
            ? err.message
            : "The billing service could not be reached."),
      });
    }
  }

  const confirmInFlight = useRef<string | null>(null);

  async function confirmAdd() {
    if (add.kind !== "entering" || !formHandle) return;
    const intentId = add.ref.intentId;
    if (confirmInFlight.current === intentId) return;
    confirmInFlight.current = intentId;
    try {
      await runConfirmAdd(add.ref, add.adapter, formHandle);
    } finally {
      if (confirmInFlight.current === intentId) confirmInFlight.current = null;
    }
  }

  async function runConfirmAdd(
    ref: IntentRef,
    adapter: PaymentAdapter,
    handle: CardFormHandle,
  ) {
    setAdd({ kind: "confirming", ref, adapter });
    const returnUrl = billingReturnUrl(
      window.location.origin,
      "setup",
      ref.intentId,
    );
    const result = await adapter.confirmSetup(ref, handle, returnUrl);
    if (!stillActingAs()) {
      setAdd({ kind: "closed" });
      return;
    }
    if ("error" in result) {
      setAdd({ kind: "error", message: result.error, ref, adapter });
      return;
    }
    setAdd({ kind: "waiting", paymentMethodId: result.payment_method_id });
    const card = await awaitCard(orgId, ref.provider, result.payment_method_id);
    if (!stillActingAs()) {
      setAdd({ kind: "closed" });
      return;
    }
    if (card) {
      setAdd({ kind: "done", label: cardRow(card).label });
    } else {
      setAdd({ kind: "not_yet", paymentMethodId: result.payment_method_id });
    }
  }

  function closeAdd() {
    if (
      add.kind === "entering" ||
      add.kind === "starting" ||
      add.kind === "error"
    ) {
      abandonSetup(orgId);
    }
    setAdd({ kind: "closed" });
  }

  const dialogOpen = add.kind !== "closed";
  const busy =
    add.kind === "starting" ||
    add.kind === "confirming" ||
    add.kind === "waiting";
  const removal = explainCardAction(
    cardActionError,
    cardActionKind,
    autoTopup?.enabled === true,
  );
  const rows = cards.map((c) => cardRow(c));
  const defaultRow = rows.find((row) => row.isDefault);

  return (
    <section className="space-y-3 border-b py-3 scroll-mt-24">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <h3 className="text-sm font-medium">Saved cards</h3>
          <p className="text-sm text-muted-foreground">
            {cardsError
              ? "Cards could not be loaded"
              : !cardsLoaded
                ? "Loading cards…"
                : defaultRow
                  ? `${defaultRow.label} · Default${defaultRow.expired ? " · Expired" : ""}`
                  : rows.length
                    ? `${rows.length} saved card${rows.length === 1 ? "" : "s"} · No default card`
                    : "No saved cards"}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            id={CARDS_SECTION_ID}
            variant="outline"
            size="sm"
            aria-expanded={expanded}
            aria-controls="saved-cards-panel"
            onClick={() => onExpandedChange(!expanded)}
          >
            {expanded ? "Done" : rows.length ? "Manage cards" : "Set up card"}
          </Button>
          {canManage && expanded && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void openAdd()}
              disabled={!adapterReady || busy}
              data-testid="add-card"
            >
              <Plus className="mr-1 h-4 w-4" />
              Add a card
            </Button>
          )}
        </div>
      </div>

      {returnedFromSetup && (
        <BillingBanner
          tone="ok"
          title="Checking your saved cards"
          detail="The list below shows cards confirmed by the billing service. Refresh if your new card has not appeared yet."
        />
      )}

      {removal && (
        <BillingBanner
          tone="blocked"
          title={removal.title}
          detail={removal.detail}
        >
          <button
            type="button"
            className="text-xs underline underline-offset-2"
            onClick={clearCardActionError}
          >
            Dismiss
          </button>
        </BillingBanner>
      )}

      {cardsError != null && (
        <BillingBanner
          tone="warning"
          title="Your saved cards could not be read"
          detail={
            explainRefusal(cardsError)?.detail ||
            (cardsError instanceof Error
              ? cardsError.message
              : "The billing service could not be reached.")
          }
        >
          <button
            type="button"
            className="text-xs underline underline-offset-2"
            onClick={() => void loadCards(orgId, true)}
          >
            Try again
          </button>
        </BillingBanner>
      )}

      <div
        id="saved-cards-panel"
        hidden={!expanded}
        className="rounded-md border"
        data-testid="cards-list"
      >
        {!cardsLoaded || (cardsLoading && rows.length === 0) ? (
          <div className="p-6 text-center text-sm text-muted-foreground">
            Loading cards…
          </div>
        ) : rows.length === 0 ? (
          <div className="p-6 text-center text-sm text-muted-foreground">
            {cardsError != null
              ? "Saved cards could not be read."
              : "No saved cards yet."}
          </div>
        ) : (
          <ul className="divide-y">
            {rows.map((row) => (
              <li
                key={row.id}
                className="flex flex-wrap items-center gap-3 p-4 text-sm"
                data-testid="card-row"
                data-card-id={row.id}
                data-default={row.isDefault ? "true" : "false"}
              >
                <CreditCard className="h-4 w-4 text-muted-foreground" />
                <div className="min-w-0 flex-1">
                  <p className="font-medium">
                    {row.label}
                    {paymentProviderName(row.provider) && (
                      <span
                        className="ml-2 text-xs font-normal text-muted-foreground"
                        data-testid="card-provider"
                      >
                        via {paymentProviderName(row.provider)}
                      </span>
                    )}
                    {row.isDefault && (
                      <span className="ml-2 inline-flex items-center rounded-full bg-success/10 px-2 py-0.5 text-xs font-medium text-success">
                        Default
                      </span>
                    )}
                  </p>
                  <p
                    className={`text-xs ${row.expired ? "text-destructive" : "text-muted-foreground"}`}
                  >
                    {row.expiry}
                  </p>
                </div>
                {canManage && (
                  <div className="flex items-center gap-2">
                    {!row.isDefault && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={cardBusyId !== null}
                        onClick={() =>
                          void setDefaultCard(orgId, row.id).catch(() => {})
                        }
                        data-testid="card-make-default"
                      >
                        {cardBusyId === row.id ? (
                          <Loader2 className="mr-1 h-4 w-4 animate-spin" />
                        ) : (
                          <Star className="mr-1 h-4 w-4" />
                        )}
                        Make default
                      </Button>
                    )}
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      disabled={cardBusyId !== null}
                      onClick={() => setRemoving(row.id)}
                      data-testid="card-remove"
                    >
                      <Trash2 className="mr-1 h-4 w-4" />
                      Remove
                    </Button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>

      <AlertDialog
        open={removing !== null}
        onOpenChange={(open) => !open && setRemoving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove this card?</AlertDialogTitle>
            <AlertDialogDescription>
              {removing
                ? `${rows.find((r) => r.id === removing)?.label ?? "This card"} will no longer be ` +
                  "available for purchases or auto top-up. Purchases already made are unaffected."
                : ""}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              data-testid="card-remove-confirm"
              onClick={() => {
                const id = removing;
                setRemoving(null);
                if (id) void removeCard(orgId, id).catch(() => {});
              }}
            >
              Remove card
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog
        open={dialogOpen}
        onOpenChange={(open) => !open && !busy && closeAdd()}
      >
        <DialogContent
          className="sm:max-w-md max-sm:top-auto max-sm:bottom-0 max-sm:translate-y-0 max-sm:max-h-[95dvh] max-sm:rounded-b-none"
          data-testid="add-card-dialog"
          showCloseButton={!busy}
          onInteractOutside={(event) => event.preventDefault()}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            document.getElementById(CARDS_SECTION_ID)?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>Add a card</DialogTitle>
            <DialogDescription>
              The card is saved with the payment provider for later purchases
              and auto top-up. Nothing is charged now.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 py-2">
            {add.kind === "starting" && (
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" /> Preparing…
              </p>
            )}
            {(add.kind === "entering" || add.kind === "confirming") && (
              <add.adapter.CardForm
                {...add.ref}
                mode="setup"
                onReady={onFormReady}
              />
            )}
            {add.kind === "entering" && formHandle?.providerConfirms && (
              <p className="text-xs text-muted-foreground">
                Confirm the card in the form above; it is saved as soon as the
                provider verifies it.
              </p>
            )}
            {add.kind === "waiting" && (
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" /> Card confirmed —
                waiting for the billing service to record it…
              </p>
            )}
            {add.kind === "done" && (
              <BillingBanner
                tone="ok"
                title="Card saved"
                detail={`${add.label} is now on file.`}
              />
            )}
            {add.kind === "not_yet" && (
              <BillingBanner
                tone="warning"
                title="Card confirmed, not yet listed"
                detail={
                  "The provider accepted the card but the billing service has not " +
                  "recorded it yet. It should appear in a moment — reload if it does not. " +
                  `Provider reference: ${add.paymentMethodId}.`
                }
              />
            )}
            {add.kind === "error" && (
              <BillingBanner
                tone="blocked"
                title="The card was not saved"
                detail={add.message}
              />
            )}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={closeAdd}
              disabled={busy}
            >
              {add.kind === "done" || add.kind === "not_yet"
                ? "Close"
                : "Cancel"}
            </Button>
            {(add.kind === "entering" || add.kind === "confirming") &&
              !formHandle?.providerConfirms && (
                <Button
                  type="button"
                  onClick={() => void confirmAdd()}
                  disabled={!formHandle || add.kind === "confirming"}
                  data-testid="add-card-save"
                >
                  {add.kind === "confirming" && (
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  )}
                  Save card
                </Button>
              )}
            {add.kind === "error" && add.ref && add.adapter && (
              <Button
                type="button"
                onClick={() =>
                  setAdd({
                    kind: "entering",
                    ref: add.ref!,
                    adapter: add.adapter!,
                  })
                }
              >
                Try again
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}
