import { useState } from "react";
import { billingService } from "@/services/billing-service";
import { useOrganizationStore } from "@/stores/organization-store";
import { useBillingStore } from "@/stores/billing-store";
import { Loader2 } from "lucide-react";

import { ExternalLink } from "lucide-react";

import {
  cardLabel,
  receiptLink,
  type BillingCopy,
} from "./billing-account-presenters";
import {
  depositRow,
  explainRefusal,
  formatAmount,
  type WalletTone,
} from "./billing-presenters";

interface DepositHistoryProps {
  orgId: number;
  deposits: BillingDeposit[];
  isLoading: boolean;
  listError?: unknown;
  fromLocalRecord?: boolean;
  unreadableIds?: string[];
  hasMore?: boolean;
  isLoadingMore?: boolean;
  loadMoreError?: unknown;
  onLoadMore?: () => void;
  onRetry?: () => void;
  copy: BillingCopy;
}

const toneBadge: Record<WalletTone, string> = {
  ok: "bg-success/10 text-success",
  warning:
    "bg-warning/10 text-warning",
  blocked: "bg-destructive/10 text-destructive",
};

export function DepositHistory({
  orgId,
  deposits,
  isLoading,
  listError = null,
  fromLocalRecord = false,
  unreadableIds = [],
  hasMore = false,
  isLoadingMore = false,
  loadMoreError = null,
  onLoadMore,
  onRetry,
  copy,
}: DepositHistoryProps) {
  const [expanded, setExpanded] = useState(false);
  const unreadable = new Set(unreadableIds);
  const rows = deposits.map((d) => ({
    ...depositRow(d, unreadable.has(d.deposit_id)),
    receipt: receiptLink(d),
    quote: d.quote,
    paymentLabel: d.payment_status === "SUCCEEDED" ? "Payment" : "Quoted total",
    stale: unreadable.has(d.deposit_id),
    paymentMethod: d.payment_method
      ? `Card: ${cardLabel(d.payment_method)}`
      : null,
  }));
  const visibleRows = expanded ? rows : rows.slice(0, 5);
  const hiddenAttention =
    !expanded && rows.slice(5).some((row) => row.needsAttention);
  const unreadableCount = unreadableIds.length;
  const listFailed = listError != null;
  const incomplete = unreadableCount > 0;
  const refusal = explainRefusal(listError);

  return (
    <section className="space-y-3">
      <div className="space-y-1">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h3 className="text-lg font-medium">
            {expanded ? "Payment history" : "Recent payments"}
          </h3>
          {(rows.length > 5 || hasMore) && (
            <button
              type="button"
              className="text-sm underline underline-offset-2"
              aria-expanded={expanded}
              onClick={() => setExpanded(!expanded)}
            >
              {expanded ? "Show recent payments" : "View all payments"}
            </button>
          )}
        </div>
        {hiddenAttention && (
          <p role="status" className="text-sm">
            An earlier payment needs attention.{" "}
            <button
              type="button"
              className="underline"
              onClick={() => setExpanded(true)}
            >
              Review payment history
            </button>
          </p>
        )}
        <p className="text-sm text-muted-foreground">
          {fromLocalRecord
            ? "Only what this browser recorded — the full list for " +
              `${copy.thisOwner} could not be read just now.`
            : hasMore
              ? `${copy.historyHint} Earlier ones can be loaded below.`
              : copy.historyHint}
        </p>
      </div>

      {isLoading && (
        <p className="text-xs text-muted-foreground">
          Still loading — this list is incomplete.
        </p>
      )}

      {!isLoading && listFailed && (
        <div className="flex flex-wrap items-center gap-3 rounded-md border border-warning/30 bg-warning/10 p-3 text-xs text-foreground">
          <span className="flex-1">
            {`${copy.ownerPossessive} purchase list could not be read` +
              (refusal?.detail ? ` (${refusal.detail})` : "") +
              ". Purchases made on another device, or by anyone else, are not " +
              "shown below — that is a limit of this screen right now, not a " +
              "statement about your payments."}
          </span>
          {onRetry && (
            <button
              type="button"
              onClick={onRetry}
              className="underline underline-offset-2"
            >
              Try again
            </button>
          )}
        </div>
      )}

      {!isLoading && incomplete && (
        <div className="flex flex-wrap items-center gap-3 rounded-md border border-warning/30 bg-warning/10 p-3 text-xs text-foreground">
          <span className="flex-1">
            {unreadableCount === 1
              ? "One purchase could not be read, so this list is incomplete."
              : `${unreadableCount} purchases could not be read, so this list is incomplete.`}
          </span>
          {onRetry && (
            <button
              type="button"
              onClick={onRetry}
              className="underline underline-offset-2"
            >
              Try again
            </button>
          )}
        </div>
      )}

      <div className="rounded-md border">
        <div className="hidden md:grid grid-cols-12 gap-4 border-b bg-muted/50 p-4 text-xs font-medium uppercase tracking-wider text-muted-foreground">
          <div className="col-span-2">Date</div>
          <div className="col-span-2">Payment</div>
          <div className="col-span-2">Credit added</div>
          <div className="col-span-4">Status</div>
          <div className="col-span-2 text-right">Receipt</div>
        </div>

        {isLoading && rows.length === 0 ? (
          <div className="p-8 text-center text-sm text-muted-foreground">
            Loading purchases…
          </div>
        ) : rows.length === 0 ? (
          <div className="p-8 text-center text-sm text-muted-foreground">
            {listFailed
              ? `${copy.ownerPossessive} purchases could not be read.`
              : incomplete
                ? "No purchases could be read."
                : `No purchases yet for ${copy.thisOwner}.`}
          </div>
        ) : (
          <div className="divide-y">
            {visibleRows.map((row) => (
              <div
                key={row.id}
                className="grid grid-cols-1 gap-3 p-4 text-sm items-start md:grid-cols-12 md:gap-4"
                data-testid="deposit-row"
                data-deposit-id={row.id}
              >
                <div className="min-w-0 md:col-span-2 text-muted-foreground">
                  <span className="md:hidden">Date: </span>
                  {formatDate(row.createdAt)}
                </div>
                <div className="min-w-0 break-words md:col-span-2 tabular-nums">
                  <span className="block text-xs text-muted-foreground">
                    {row.stale ? "Last known " : ""}
                    {row.paymentLabel}
                  </span>
                  {formatAmount(row.quote?.gross, row.quote?.currency)}
                </div>
                <div className="min-w-0 break-words md:col-span-2 tabular-nums">
                  <span className="md:hidden">Credit added: </span>
                  {row.creditedLabel}
                </div>
                <div className="min-w-0 break-words md:col-span-4">
                  <span className="md:hidden">Status: </span>
                  <span
                    className={`inline-flex items-center rounded-full px-2 py-1 text-xs font-medium ${toneBadge[row.tone]}`}
                  >
                    {row.status}
                  </span>
                  {row.needsAttention ? (
                    <span
                      data-testid="deposit-needs-attention"
                      className={`mt-1 inline-flex items-center rounded-full px-2 py-1 text-xs font-medium ${toneBadge.blocked}`}
                    >
                      needs attention
                    </span>
                  ) : null}
                  <div className="mt-2 text-xs text-muted-foreground">
                    {row.reductionNote}
                    <details className="mt-1">
                      <summary className="cursor-pointer">
                        Purchase details
                      </summary>
                      {row.paymentMethod && (
                        <p className="mt-2">{row.paymentMethod}</p>
                      )}
                      <dl className="mt-2 grid grid-cols-2 gap-2">
                        <dt>Original credit</dt>
                        <dd>
                          {formatAmount(
                            row.quote?.principal,
                            row.quote?.currency,
                          )}
                        </dd>
                        <dt>Processing fee</dt>
                        <dd>
                          {formatAmount(row.quote?.fee, row.quote?.currency)}
                        </dd>
                        <dt>Tax</dt>
                        <dd>
                          {formatAmount(row.quote?.tax, row.quote?.currency)}
                        </dd>
                        <dt>{row.paymentLabel}</dt>
                        <dd>
                          {formatAmount(row.quote?.gross, row.quote?.currency)}
                        </dd>
                      </dl>
                      <p className="mt-2 break-all">
                        Support reference: {row.id}
                      </p>
                    </details>
                  </div>
                </div>
                <div className="min-w-0 md:col-span-2 md:text-right text-xs">
                  {row.receipt?.source === "tokevo" ? (
                    <ReceiptDownload orgId={orgId} depositId={row.id} />
                  ) : row.receipt ? (
                    <a
                      href={row.receipt.href}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 underline underline-offset-2"
                      data-testid="deposit-receipt"
                    >
                      {row.receipt.label}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {expanded && hasMore && onLoadMore && (
        <div className="space-y-2">
          <button
            type="button"
            onClick={onLoadMore}
            disabled={isLoadingMore}
            className="inline-flex items-center rounded-md border px-3 py-2 text-sm hover:bg-muted disabled:opacity-60"
          >
            {isLoadingMore && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            Show earlier purchases
          </button>
          {loadMoreError != null && !isLoadingMore && (
            <p className="text-xs text-warning">
              Earlier purchases could not be loaded just now. The ones above
              were read successfully.
            </p>
          )}
        </div>
      )}
    </section>
  );
}

function formatDate(raw: string): string {
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) {
    return raw;
  }
  return date.toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

function ReceiptDownload({
  orgId,
  depositId,
}: {
  orgId: number;
  depositId: string;
}) {
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function download() {
    const generation = useBillingStore.getState().generation;
    const owns = () =>
      useOrganizationStore.getState().activeOrganizationId === orgId &&
      !useOrganizationStore.getState().isSwitching &&
      useBillingStore.getState().generation === generation;
    if (!owns() || loading) return;
    setLoading(true);
    setError(null);
    try {
      const blob = await billingService.getReceipt(orgId, depositId);
      if (!owns()) return;
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = `tokevo-receipt-${depositId}.html`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 10000);
    } catch (err) {
      if (owns())
        setError(
          err instanceof Error
            ? err.message
            : "Receipt could not be downloaded. Try again.",
        );
    } finally {
      setLoading(false);
    }
  }
  return (
    <div className="space-y-1">
      <button
        type="button"
        disabled={loading}
        onClick={() => void download()}
        className="underline underline-offset-2"
        data-testid="deposit-receipt"
      >
        {loading ? "Loading receipt..." : "Download receipt"}
      </button>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
