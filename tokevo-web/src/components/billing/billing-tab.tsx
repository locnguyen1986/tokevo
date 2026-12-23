import { useEffect, useMemo, useState } from "react";
import { Loader2 } from "lucide-react";

import {
  createPaymentAdapterRegistry,
  isPaymentProvider,
  type PaymentAdapterRegistry,
} from "@/lib/payment-adapter";
import { useBillingAccountStore } from "@/stores/billing-account-store";
import { useBillingStore } from "@/stores/billing-store";
import {
  resolveActiveOrganization,
  useOrganizationStore,
} from "@/stores/organization-store";
import {
  PlatformPermissions,
  useOrgPermission,
  usePlatformRbacStore,
} from "@/stores/platform-rbac-store";
import { BillingBanner } from "./billing-banner";
import { BillingActions } from "./billing-actions";
import { DepositHistory } from "./deposit-history";
import {
  billingCopy,
  isPersonalOrganization,
} from "./billing-account-presenters";
import {
  checkoutLanding,
  explainRefusal,
  landingMessage,
  walletState,
} from "./billing-presenters";

const ADD_CREDIT_ID = "add-credit";

export function BillingTab() {
  const activeOrgId = useOrganizationStore((s) => s.activeOrganizationId);
  const billingGeneration = useBillingStore((s) => s.generation);
  const organizations = useOrganizationStore((s) => s.organizations);
  const organizationsLoaded = useOrganizationStore(
    (s) => s.organizationsLoaded,
  );
  const copy = billingCopy(
    isPersonalOrganization(
      resolveActiveOrganization(organizations, activeOrgId),
    ),
  );
  const fetchOrganizations = useOrganizationStore((s) => s.fetchOrganizations);
  const isSwitching = useOrganizationStore((s) => s.isSwitching);

  const orgId = useBillingStore((s) => s.orgId);
  const credits = useBillingStore((s) => s.credits);
  const creditsLoaded = useBillingStore((s) => s.creditsLoaded);
  const creditsFresh = useBillingStore((s) => s.creditsFresh);
  const lastError = useBillingStore((s) => s.lastError);
  const fetchCredits = useBillingStore((s) => s.fetchCredits);
  const depositsById = useBillingStore((s) => s.deposits);
  const depositOrder = useBillingStore((s) => s.depositOrder);
  const rememberedIds = useBillingStore((s) => s.rememberedDepositIds);
  const depositsListError = useBillingStore((s) => s.depositsListError);
  const depositsCursor = useBillingStore((s) => s.depositsCursor);
  const depositsPaging = useBillingStore((s) => s.depositsPaging);
  const depositsPagingError = useBillingStore((s) => s.depositsPagingError);
  const depositsLoading = useBillingStore((s) => s.depositsLoading);
  const depositsLoaded = useBillingStore((s) => s.depositsLoaded);
  const unreadableDepositIds = useBillingStore((s) => s.unreadableDepositIds);
  const loadDeposits = useBillingStore((s) => s.loadDeposits);
  const loadMoreDeposits = useBillingStore((s) => s.loadMoreDeposits);
  const adoptDeposit = useBillingStore((s) => s.adoptDeposit);

  const config = useBillingAccountStore((s) => s.config);
  const configLoaded = useBillingAccountStore((s) => s.configLoaded);
  const configError = useBillingAccountStore((s) => s.configError);
  const fetchConfig = useBillingAccountStore((s) => s.fetchConfig);
  const adapters = useMemo<PaymentAdapterRegistry>(
    () => createPaymentAdapterRegistry(config?.providers ?? {}),
    [config],
  );
  const [readyFor, setReadyFor] = useState<PaymentAdapterRegistry | null>(null);
  const [loadFailure, setLoadFailure] = useState<{
    registry: PaymentAdapterRegistry;
    message: string;
  } | null>(null);
  const adapterReady = readyFor === adapters;
  const noDefaultProvider =
    config?.card_entry === "elements" &&
    !isPaymentProvider(config.default_provider);
  const adapterError = noDefaultProvider
    ? "The billing service named no default payment provider."
    : loadFailure?.registry === adapters
      ? loadFailure.message
      : null;

  const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  const rbacAnswered = usePlatformRbacStore((s) => s.lastCheckedAt !== null);
  const rbacError = usePlatformRbacStore((s) => s.lastError);
  const rbacLoading = usePlatformRbacStore((s) => s.isLoading);
  const loadPlatformAccessForce = usePlatformRbacStore(
    (s) => s.loadPlatformAccess,
  );
  const canView = useOrgPermission(
    PlatformPermissions.OrgBillingView,
    activeOrgId,
  );
  const canManage = useOrgPermission(
    PlatformPermissions.OrgBillingManage,
    activeOrgId,
  );

  const [landing] = useState(() =>
    typeof window === "undefined"
      ? null
      : checkoutLanding(new URLSearchParams(window.location.search)),
  );
  const [returnedFromSetup] = useState(() =>
    typeof window === "undefined"
      ? false
      : new URLSearchParams(window.location.search).has("setup"),
  );
  const [dismissed, setDismissed] = useState(false);
  const [paymentRefresh, setPaymentRefresh] = useState(0);

  const [adoption, setAdoption] = useState<{
    key: string;
    ok: boolean;
    deposit?: BillingDeposit;
    settled: boolean;
    balanceFresh: boolean;
  } | null>(null);
  const landingKey =
    activeOrgId !== null && landing?.depositId
      ? `${activeOrgId}|${billingGeneration}|${landing.depositId}`
      : null;
  const currentAdoption =
    adoption && landingKey && adoption.key === landingKey ? adoption : null;

  useEffect(() => {
    void fetchOrganizations();
    void loadPlatformAccess();
  }, [fetchOrganizations, loadPlatformAccess]);

  useEffect(() => {
    if (activeOrgId === null || !canView || isSwitching) return;
    void fetchCredits(activeOrgId);
    void fetchConfig(activeOrgId);
  }, [activeOrgId, canView, isSwitching, fetchCredits, fetchConfig]);

  useEffect(() => {
    if (
      config?.card_entry !== "elements" ||
      !isPaymentProvider(config.default_provider)
    )
      return;
    let cancelled = false;
    const registry = adapters;
    registry
      .get(config.default_provider)
      .then(() => {
        if (!cancelled) setReadyFor(registry);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadFailure({
            registry,
            message:
              err instanceof Error
                ? err.message
                : "The payment form could not be loaded.",
          });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [adapters, config]);

  useEffect(() => {
    const depositId = landing?.depositId;
    if (activeOrgId === null || !depositId || !canView || !landingKey) return;
    if (isSwitching) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let attempts = 0;
    const refreshPayment = async () => {
      const adopted = await adoptDeposit(activeOrgId, depositId);
      if (cancelled) return;
      const fresh = await fetchCredits(activeOrgId, true);
      if (cancelled) return;
      setAdoption({
        key: landingKey,
        ok: Boolean(adopted),
        deposit: adopted ?? undefined,
        settled: true,
        balanceFresh: fresh,
      });
      if (
        adopted &&
        !adopted.needs_attention &&
        (adopted.status === "pending" ||
          adopted.status === "paid_pending_credit") &&
        ++attempts < 24
      ) {
        timer = setTimeout(() => {
          void refreshPayment();
        }, 5000);
      } else if (adopted) {
        await loadDeposits(activeOrgId, { force: true });
      }
    };
    void refreshPayment();
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [
    activeOrgId,
    billingGeneration,
    canView,
    isSwitching,
    landing?.depositId,
    landingKey,
    adoptDeposit,
    fetchCredits,
    loadDeposits,
    paymentRefresh,
  ]);

  const paymentsOff = configLoaded && configError == null && config?.takes_payments === false;
  useEffect(() => {
    if (activeOrgId === null || !canView || isSwitching) return;
    if (orgId !== null && orgId !== activeOrgId) return;
    if (!configLoaded || paymentsOff) return;
    void loadDeposits(activeOrgId);
  }, [activeOrgId, orgId, canView, isSwitching, loadDeposits, configLoaded, paymentsOff]);

  const fromLocalRecord = depositsListError != null;
  const renderedIds = fromLocalRecord ? rememberedIds : depositOrder;
  const deposits = useMemo(
    () =>
      renderedIds
        .map((id) => depositsById[id])
        .filter((d): d is BillingDeposit => Boolean(d)),
    [renderedIds, depositsById],
  );
  const unreadableHere = useMemo(
    () => unreadableDepositIds.filter((id) => renderedIds.includes(id)),
    [unreadableDepositIds, renderedIds],
  );

  const ready = activeOrgId !== null && orgId === activeOrgId;
  const staleBalance = ready && credits !== null && !creditsFresh;
  const wallet = ready ? walletState(credits, staleBalance) : null;
  const readRefusal = ready ? explainRefusal(lastError) : null;
  const landingBanner = (() => {
    if (dismissed || !landing) return null;
    if (landing.kind === "cancelled") return landingMessage(landing, undefined);
    if (!currentAdoption?.settled) return landingMessage(landing, undefined);
    const landedId = landing.depositId;
    const landedStale = landedId
      ? unreadableDepositIds.includes(landedId)
      : false;
    const newest =
      landedId && !landedStale ? depositsById[landedId] : undefined;

    if (!currentAdoption.ok && !newest) {
      return {
        kind: "unknown" as const,
        tone: "warning" as const,
        title: "That purchase is not visible here",
        detail:
          "This organization has no purchase with that id, or it could not be " +
          "read. If you made it in another organization, switch to it to see " +
          "the outcome." +
          (currentAdoption.balanceFresh
            ? " The balance below is this organization's, freshly read."
            : " The balance below could not be refreshed just now either."),
      };
    }
    const message = landingMessage(landing, newest ?? currentAdoption.deposit);
    if (!message) return null;
    if (landedStale) {
      return {
        ...message,
        tone: message.tone === "ok" ? ("warning" as const) : message.tone,
        detail:
          message.detail +
          " This purchase could not be re-read just now, so its state may have " +
          "changed since.",
      };
    }
    if (currentAdoption.balanceFresh) return message;
    return {
      ...message,
      tone: message.tone === "ok" ? ("warning" as const) : message.tone,
      detail:
        message.detail +
        " The balance below could not be refreshed just now, so it may not yet " +
        "include this purchase.",
    };
  })();

  if (
    !organizationsLoaded ||
    activeOrgId === null ||
    !rbacAnswered ||
    (!canView && rbacLoading)
  ) {
    return (
      <div className="flex justify-center py-8">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    );
  }

  if (!canView && rbacError) {
    return (
      <BillingBanner
        tone="warning"
        title="Your permissions could not be checked"
        detail={
          "This screen could not confirm whether you may view billing for this " +
          `organization (${rbacError}). That is not the same as being refused — ` +
          "try again in a moment."
        }
      >
        <button
          type="button"
          onClick={() => void loadPlatformAccessForce(true)}
          className="text-xs underline underline-offset-2"
        >
          Try again
        </button>
      </BillingBanner>
    );
  }

  if (!canView) {
    return (
      <BillingBanner
        tone="blocked"
        title={copy.cannotViewTitle}
        detail={
          "Viewing credit and purchases needs the org.billing.view permission " +
          `in ${copy.thisOwner}. An organization owner or admin can grant it.`
        }
      />
    );
  }

  if (!ready || !creditsLoaded) {
    return (
      <div className="flex justify-center py-8">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {landingBanner && (
        <BillingBanner
          tone={landingBanner.tone}
          title={landingBanner.title}
          detail={landingBanner.detail}
        >
          <button
            type="button"
            onClick={() => setPaymentRefresh((n) => n + 1)}
            className="mr-4 text-xs underline underline-offset-2"
          >
            Refresh payment status
          </button>
          <button
            type="button"
            onClick={() => setDismissed(true)}
            className="text-xs underline underline-offset-2"
          >
            Dismiss
          </button>
        </BillingBanner>
      )}

      {readRefusal ? (
        <BillingBanner
          tone={readRefusal.retryable ? "warning" : "blocked"}
          title={readRefusal.title}
          detail={readRefusal.detail}
        >
          {readRefusal.action === "top_up" && !paymentsOff && (
            <a
              className="text-xs underline underline-offset-2"
              href={`#${ADD_CREDIT_ID}`}
            >
              {readRefusal.actionLabel}
            </a>
          )}
        </BillingBanner>
      ) : (
        lastError != null && (
          <BillingBanner
            tone="warning"
            title="Could not read your balance"
            detail={
              lastError instanceof Error
                ? lastError.message
                : "The billing service could not be reached. The figures below may be out of date."
            }
          >
            <button
              type="button"
              className="text-xs underline underline-offset-2"
              onClick={() => {
                if (orgId) {
                  void fetchCredits(orgId, true);
                }
              }}
            >
              Try again
            </button>
          </BillingBanner>
        )
      )}

      {wallet && wallet.kind !== "ok" && (
        <BillingBanner
          tone={wallet.tone}
          title={wallet.title}
          detail={wallet.detail}
        />
      )}

      {configLoaded && configError != null && (
        <BillingBanner
          tone="warning"
          title="Card settings could not be read"
          detail={
            (configError instanceof Error
              ? configError.message
              : "The billing service could not be reached.") +
            " Purchases still work; saved cards and auto top-up are hidden until it can be read."
          }
        >
          <button
            type="button"
            className="text-xs underline underline-offset-2"
            onClick={() => void fetchConfig(activeOrgId, true)}
          >
            Try again
          </button>
        </BillingBanner>
      )}
      {adapterError && (
        <BillingBanner
          tone="warning"
          title="The payment form could not be loaded"
          detail={`${adapterError} Reload the page to try again.`}
        />
      )}

      <BillingActions
        key={`actions:${activeOrgId}:${billingGeneration}`}
        orgId={activeOrgId}
        credits={credits}
        stale={staleBalance}
        active={wallet?.kind === "ok"}
        canManage={canManage}
        paymentsOff={paymentsOff}
        elements={config?.card_entry === "elements"}
        adapters={adapters}
        adapterReady={adapterReady}
        returnedFromSetup={returnedFromSetup}
        copy={copy}
      />

      {paymentsOff ? (
        <section className="space-y-1" data-testid="billing-history-not-offered">
          <h3 className="text-lg font-medium">Recent payments</h3>
          <p className="text-sm text-muted-foreground">
            Card payments are not enabled on this deployment, so there is no
            purchase history to show.
          </p>
        </section>
      ) : (
      <DepositHistory
        key={`history:${activeOrgId}:${billingGeneration}`}
        orgId={activeOrgId}
        deposits={deposits}
        isLoading={depositsLoading || !depositsLoaded}
        listError={depositsListError}
        fromLocalRecord={fromLocalRecord}
        unreadableIds={unreadableHere}
        hasMore={!fromLocalRecord && depositsCursor !== null}
        isLoadingMore={depositsPaging}
        loadMoreError={depositsPagingError}
        onLoadMore={() => void loadMoreDeposits(activeOrgId)}
        onRetry={() => void loadDeposits(activeOrgId, { force: true })}
        copy={copy}
      />
      )}
    </div>
  );
}
