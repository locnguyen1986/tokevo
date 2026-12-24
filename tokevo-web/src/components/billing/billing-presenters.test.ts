import { describe, expect, it } from "vitest";

import {
  CANNOT_QUOTE,
  checkoutLanding,
  depositRow,
  explainRefusal,
  feeNote,
  formatAmount,
  isPositiveAmount,
  isZeroOrBelow,
  landingMessage,
  purchaseBounds,
  reservedNote,
  validateAmount,
  waitingLabel,
  walletState,
  type PurchaseBounds,
} from "./billing-presenters";

function credits(over: Partial<BillingCredits> = {}): BillingCredits {
  return {
    ledger_balance: "100.000000000000",
    available: "90.000000000000",
    reserved: "10.000000000000",
    outstanding_debt: "0.000000000000",
    purchased_principal: "150.000000000000",
    lifetime_settled_spend: "50.000000000000",
    version: 7,
    as_of: "2026-08-29T10:00:00Z",
    activation_state: "ENFORCED",
    frozen: false,
    currency: "USD",
    ...over,
  };
}

function purchase(
  over: Partial<BillingPurchaseBounds> = {},
): BillingPurchaseBounds {
  return {
    fee_schedule_id: "fs_1",
    fee_schedule_version: 3,
    currency: "USD",
    min_amount: "5.000000000000",
    max_amount: "25000.000000000000",
    min_fee: "0.800000000000",
    min_amount_minor: 500,
    max_amount_minor: 2500000,
    min_fee_minor: 80,
    minor_unit_scale: 2,
    fee_rate_numerator: 55000,
    fee_rate_denominator: 1000000,
    rounding_mode: "half_up",
    collects_tax: false,
    ...over,
  };
}

function bounds(over: Partial<BillingPurchaseBounds> = {}): PurchaseBounds {
  const parsed = purchaseBounds(credits({ purchase: purchase(over) }));
  if (!parsed) throw new Error("fixture produced no usable bounds");
  return parsed;
}

describe("formatAmount", () => {
  it("renders the backend's digits exactly, without a float and without rounding", () => {
    expect(formatAmount("12.500000000001", "USD")).toBe("$12.500000000001");
    expect(formatAmount("1234567.891", "USD")).toBe("$1,234,567.891");
    expect(formatAmount("0.001234567891", "USD")).toBe("$0.001234567891");
  });

  it("NEVER rounds a ledger figure", () => {
    expect(formatAmount("10.004", "USD")).toBe("$10.004");
    expect(formatAmount("10.006", "USD")).toBe("$10.006");
    expect(formatAmount("0.005", "USD")).toBe("$0.005");
    expect(formatAmount("0.000012", "USD")).toBe("$0.000012");
  });

  it("drops trailing zeros but keeps two fraction digits", () => {
    expect(formatAmount("140.000000000000", "USD")).toBe("$140.00");
    expect(formatAmount("12.5", "USD")).toBe("$12.50");
    expect(formatAmount("0", "USD")).toBe("$0.00");
    expect(formatAmount("0.000000000000", "USD")).toBe("$0.00");
    expect(formatAmount("25", "USD", 0)).toBe("$25");
  });

  it("groups thousands on a value wider than a double can hold", () => {
    expect(formatAmount("9999999999999999.999", "USD")).toBe(
      "$9,999,999,999,999,999.999",
    );
  });

  it("names an unknown currency rather than inventing a symbol", () => {
    expect(formatAmount("5", "JPY")).toBe("JPY 5.00");
    expect(formatAmount("5", "eur")).toBe("€5.00");
  });

  it("renders digits UNLABELLED when nothing named the unit", () => {
    expect(formatAmount("12.5", undefined)).toBe("12.50");
    expect(formatAmount("12.5", null)).toBe("12.50");
    expect(formatAmount("12.5", "")).toBe("12.50");
  });

  it("renders an unreadable amount as a dash, never as zero", () => {
    expect(formatAmount(null, "USD")).toBe("—");
    expect(formatAmount(undefined, "USD")).toBe("—");
    expect(formatAmount("", "USD")).toBe("—");
    expect(formatAmount("not a number", "USD")).toBe("—");
    expect(formatAmount("1e5", "USD")).toBe("—");
  });

  it("keeps the sign on a negative", () => {
    expect(formatAmount("-12.5", "USD")).toBe("-$12.50");
  });
});

describe("amount predicates", () => {
  it("isPositiveAmount is strict", () => {
    expect(isPositiveAmount("0.000000000001")).toBe(true);
    expect(isPositiveAmount("0")).toBe(false);
    expect(isPositiveAmount("0.000000000000")).toBe(false);
    expect(isPositiveAmount("-1")).toBe(false);
    expect(isPositiveAmount(undefined)).toBe(false);
  });

  it("isZeroOrBelow treats an unreadable figure as not spendable", () => {
    expect(isZeroOrBelow("0")).toBe(true);
    expect(isZeroOrBelow("-0.5")).toBe(true);
    expect(isZeroOrBelow("0.01")).toBe(false);
    expect(isZeroOrBelow("garbage")).toBe(true);
  });
});

describe("walletState", () => {
  it("reports a healthy enforced wallet", () => {
    const state = walletState(credits());
    expect(state?.kind).toBe("ok");
    expect(state?.tone).toBe("ok");
    expect(state?.detail).toContain("$90.00");
  });

  it("puts FROZEN above everything, including a healthy balance", () => {
    const state = walletState(
      credits({ frozen: true, frozen_reason: "Chargeback under review." }),
    );
    expect(state?.kind).toBe("frozen");
    expect(state?.tone).toBe("blocked");
    expect(state?.detail).toBe("Chargeback under review.");
    expect(state?.canDeposit).toBe(true);
  });

  it("explains a freeze even when no reason was given", () => {
    const state = walletState(credits({ frozen: true }));
    expect(state?.kind).toBe("frozen");
    expect(state?.detail).toContain("deposits are still accepted");
  });

  it("puts DEBT above an empty balance, because the remedy differs in kind", () => {
    const state = walletState(
      credits({ outstanding_debt: "12.500000000000", available: "0" }),
    );
    expect(state?.kind).toBe("in_debt");
    expect(state?.tone).toBe("blocked");
    expect(state?.detail).toContain("$12.50");
    expect(state?.detail).toContain("free models");
  });

  it("reports an empty ENFORCED wallet as a warning with the 402 explanation", () => {
    const state = walletState(credits({ available: "0.000000000000" }));
    expect(state?.kind).toBe("empty");
    expect(state?.tone).toBe("warning");
    expect(state?.detail).toContain("402");
  });

  it("does not alarm an org billing is not enforced for", () => {
    for (const activation_state of ["DISABLED", "SHADOW", "shadow"]) {
      const state = walletState(credits({ activation_state, available: "0" }));
      expect(state?.kind).toBe("unenrolled");
      expect(state?.tone).toBe("ok");
    }
  });

  it("makes NO enforcement claim about a state it does not recognise", () => {
    for (const activation_state of ["SOMETHING_NEW", "", undefined]) {
      const state = walletState(credits({ activation_state, available: "0" }));
      expect(state?.kind).toBe("unknown");
      expect(state?.detail).not.toContain("402");
      expect(state?.canDeposit).toBe(true);
    }
  });

  it("names the unrecognised state so support can act on it", () => {
    const state = walletState(
      credits({ activation_state: "SOMETHING_NEW", available: "0" }),
    );
    expect(state?.detail).toContain("SOMETHING_NEW");
  });

  it("does not promise that buying credit is SAFE in a state it cannot read", () => {
    const state = walletState(credits({ activation_state: "SOMETHING_NEW" }));
    expect(state?.detail).not.toMatch(/safe/i);
    expect(state?.canDeposit).toBe(true);
  });

  it("makes NO present-tense claim about a balance nobody could re-read", () => {
    const state = walletState(credits(), true);
    expect(state?.kind).toBe("stale");
    expect(state?.tone).toBe("warning");
    expect(state?.detail).toContain("2026-08-29T10:00:00Z");
    expect(state?.detail).not.toContain("402");
    expect(state?.canDeposit).toBe(true);
  });

  it("does not report an UNREADABLE balance as no credit", () => {
    for (const available of ["garbage", "", null, undefined, "1e5"]) {
      const state = walletState(
        credits({ available: available as unknown as string }),
      );
      expect(state?.kind).toBe("unreadable");
      expect(state?.detail).not.toContain("402");
      expect(state?.canDeposit).toBe(true);
    }
  });

  it("does not report an UNREADABLE debt as no debt", () => {
    for (const outstanding_debt of ["garbage", null, undefined]) {
      const state = walletState(
        credits({ outstanding_debt: outstanding_debt as unknown as string }),
      );
      expect(state?.kind).toBe("unreadable");
      expect(state?.detail).not.toContain("free models");
    }
  });

  it("has nothing to say without a wallet", () => {
    expect(walletState(null)).toBeNull();
  });
});

describe("reservedNote", () => {
  it("explains the gap between the ledger and what is spendable", () => {
    expect(reservedNote(credits())).toContain("$10.00");
  });

  it("says nothing when there is no gap", () => {
    expect(reservedNote(credits({ reserved: "0" }))).toBeNull();
    expect(reservedNote(null)).toBeNull();
  });
});

describe("explainRefusal", () => {
  it("surfaces the backend's own message and its top-up pointer", () => {
    const out = explainRefusal({
      status: 402,
      message:
        "Insufficient credit for this request. Add funds and retry; see " +
        "/v1/billing/credits for the current balance.",
      billing: {
        code: "insufficient_credit",
        retryable: false,
        balance_url: "/v1/billing/credits",
        top_up_url: "/v1/billing/deposits",
      },
    });
    expect(out?.code).toBe("insufficient_credit");
    expect(out?.title).toBe("Not enough credit");
    expect(out?.detail).toContain("Add funds and retry");
    expect(out?.action).toBe("top_up");
    expect(out?.actionLabel).toBe("Add credit");
    expect(out).not.toHaveProperty("actionHref");
    expect(out?.retryable).toBe(false);
  });

  it("never invents a top-up link for an outage", () => {
    const out = explainRefusal({
      status: 503,
      message: "billing admission could not be completed",
      billing: { code: "billing_unavailable", retryable: true, retry_after_seconds: 5 },
    });
    expect(out?.title).toBe("Billing is temporarily unavailable");
    expect(out?.action).toBeUndefined();
    expect(out?.retryable).toBe(true);
    expect(out?.retryAfterSeconds).toBe(5);
  });

  it("explains a freeze as a freeze", () => {
    const out = explainRefusal({
      status: 403,
      message: "This organization's billing is frozen pending review.",
      billing: { code: "billing_frozen", retryable: false },
    });
    expect(out?.title).toBe("Billing is frozen");
  });

  it("does not guess that an unknown code is about the balance", () => {
    const out = explainRefusal({ status: 402, message: "something new", billing: undefined });
    expect(out?.title).toBe("Payment required");
    expect(out?.action).toBeUndefined();
  });

  it("ignores anything that is not a refusal", () => {
    expect(explainRefusal(null)).toBeNull();
    expect(explainRefusal(new Error("boom"))).toBeNull();
    expect(explainRefusal({ message: "no status" })).toBeNull();
  });
});

function deposit(over: Partial<BillingDeposit> = {}): BillingDeposit {
  return {
    deposit_id: "dep_1",
    status: "credited",
    payment_status: "paid",
    credited_principal: "100.000000000000",
    debt_repaid_amount: "0.000000000000",
    refunded_total: "0.000000000000",
    reversed_total: "0.000000000000",
    reversal_compensated_total: "0.000000000000",
    reversible_exposure: "0.000000000000",
    quote: {
      fee_schedule_id: "fs_1",
      currency: "USD",
      principal: "100.000000000000",
      fee: "5.50",
      tax: "0",
      gross: "105.50",
      principal_minor: 10000,
      fee_minor: 550,
      tax_minor: 0,
      gross_minor: 10550,
    },
    livemode: true,
    credited_at: "2026-08-29T10:00:00Z",
    created_at: "2026-08-29T09:59:00Z",
    updated_at: "2026-08-29T10:00:00Z",
    ...over,
  };
}

describe("depositRow", () => {
  it("names every reduction instead of netting them off", () => {
    const row = depositRow(
      deposit({
        debt_repaid_amount: "60.000000000000",
        refunded_total: "10.000000000000",
      }),
    );
    expect(row.creditedLabel).toBe("$100.00");
    expect(row.reductionNote).toContain("$60.00 repaid outstanding debt");
    expect(row.reductionNote).toContain("$10.00 refunded");
  });

  it("marks a chargeback as blocked, and names it as a chargeback", () => {
    const row = depositRow(
      deposit({ status: "charged_back", reversed_total: "100.000000000000" }),
    );
    expect(row.tone).toBe("blocked");
    expect(row.reductionNote).toContain("reversed by a chargeback");
  });

  it("takes its severity from the STATUS, not from the aggregates", () => {
    expect(depositRow(deposit({ status: "refunded" })).tone).toBe("warning");
    expect(depositRow(deposit({ status: "partially_refunded" })).tone).toBe("warning");
    expect(
      depositRow(deposit({ status: "failed", credited_at: undefined })).tone,
    ).toBe("blocked");
    expect(
      depositRow(deposit({ status: "closed", credited_at: undefined })).tone,
    ).toBe("blocked");
    expect(depositRow(deposit({ status: "credited" })).tone).toBe("ok");
    expect(
      depositRow(deposit({ status: "brand_new" as BillingDeposit["status"] })).tone,
    ).toBe("warning");
  });

  it("renders ONE currency per row", () => {
    const base = deposit();
    const row = depositRow(
      deposit({
        status: "partially_refunded",
        refunded_total: "10.000000000000",
        debt_repaid_amount: "5.000000000000",
        quote: { ...base.quote!, currency: "EUR" },
      }),
    );
    expect(row.creditedLabel).toBe("€100.00");
    expect(row.reductionNote).toContain("€10.00");
    expect(row.reductionNote).toContain("€5.00");
    expect(row.reductionNote).not.toContain("$");
  });

  it("marks a row nobody could re-read, and takes its green away", () => {
    const fresh = depositRow(deposit({ status: "credited" }));
    expect(fresh.tone).toBe("ok");
    expect(fresh.stale).toBe(false);

    const stale = depositRow(deposit({ status: "credited" }), true);
    expect(stale.tone).toBe("warning");
    expect(stale.stale).toBe(true);
    expect(stale.reductionNote).toContain("could not be re-read");
  });

  it("treats an uncredited purchase as pending, not failed", () => {
    const row = depositRow(deposit({ credited_at: undefined, status: "pending" }));
    expect(row.tone).toBe("warning");
    expect(row.reductionNote).toBeNull();
  });

  it("surfaces a failure and a support close", () => {
    const row = depositRow(
      deposit({
        status: "failed",
        credited_at: undefined,
        failure_code: "card_declined",
        failure_message: "Your card was declined.",
        manual_close_reason: "duplicate",
        manually_closed_at: "2026-08-29T11:00:00Z",
      }),
    );
    expect(row.tone).toBe("blocked");
    expect(row.reductionNote).toContain("Your card was declined.");
    expect(row.reductionNote).toContain("closed by support: duplicate");
  });
});

describe("checkoutLanding", () => {
  it("reads WHICH LEG the browser returned on, and nothing else", () => {
    const out = checkoutLanding(new URLSearchParams("deposit=dep_1&status=credited"));
    expect(out).toEqual({ kind: "returned", depositId: "dep_1" });
  });

  it("ignores a forged status entirely", () => {
    const out = checkoutLanding(new URLSearchParams("deposit=dep_1&status=anything"));
    expect(out).toEqual({ kind: "returned", depositId: "dep_1" });
  });

  it("reports the cancel leg without an id", () => {
    expect(checkoutLanding(new URLSearchParams("checkout=cancelled"))).toEqual({
      kind: "cancelled",
    });
  });

  it("says nothing on an ordinary visit", () => {
    expect(checkoutLanding(new URLSearchParams(""))).toBeNull();
    expect(checkoutLanding(new URLSearchParams("tab=usage"))).toBeNull();
  });
});

describe("landingMessage", () => {
  it("says it is CHECKING until the deposit has been read", () => {
    const out = landingMessage({ kind: "returned", depositId: "dep_1" }, undefined);
    expect(out?.kind).toBe("checking");
  });

  it("reports a credit only when the DEPOSIT says so", () => {
    const out = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ credited_at: "2026-08-29T10:00:00Z", credited_principal: "100" }),
    );
    expect(out?.kind).toBe("credited");
    expect(out?.detail).toContain("$100.00");
  });

  it("does not call a DEBT REPAYMENT spendable credit", () => {
    const out = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ status: "credited", debt_repaid_amount: "60.000000000000" }),
    );
    expect(out?.kind).toBe("credited");
    expect(out?.detail).toContain("$60.00");
    expect(out?.detail).not.toContain("credited to this organization's balance");
  });

  it("reports an uncredited purchase as pending, not credited", () => {
    const out = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ credited_at: undefined, credited_principal: "0", status: "pending" }),
    );
    expect(out?.kind).toBe("pending");
  });

  it("reports a failure the deposit reports", () => {
    const out = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({
        status: "failed",
        credited_at: undefined,
        credited_principal: "0",
        failure_code: "card_declined",
        failure_message: "Your card was declined.",
      }),
    );
    expect(out?.kind).toBe("failed");
    expect(out?.detail).toContain("Your card was declined.");
  });

  it("classifies on the BACKEND'S status, not on optional fields", () => {
    const bare = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ status: "failed", credited_at: undefined, credited_principal: "0" }),
    );
    expect(bare?.kind).toBe("failed");

    for (const status of ["cancelled", "closed"] as const) {
      expect(
        landingMessage({ kind: "returned", depositId: "dep_1" }, deposit({ status }))?.kind,
      ).toBe("failed");
    }

    expect(
      landingMessage(
        { kind: "returned", depositId: "dep_1" },
        deposit({ status: "credited" }),
      )?.kind,
    ).toBe("credited");

    for (const status of ["partially_refunded", "refunded"] as const) {
      const out = landingMessage(
        { kind: "returned", depositId: "dep_1" },
        deposit({ status, refunded_total: "40.000000000000" }),
      );
      expect(out?.kind).toBe("reduced");
      expect(out?.tone).not.toBe("ok");
      expect(out?.detail).toContain("$40.00");
    }

    for (const status of ["charged_back", "partially_charged_back"] as const) {
      const out = landingMessage(
        { kind: "returned", depositId: "dep_1" },
        deposit({ status, reversed_total: "100.000000000000" }),
      );
      expect(out?.kind).toBe("reversed");
      expect(out?.tone).toBe("blocked");
      expect(out?.detail).toContain("$100.00");
    }

    expect(
      landingMessage(
        { kind: "returned", depositId: "dep_1" },
        deposit({ status: "paid_pending_credit", credited_at: undefined }),
      )?.kind,
    ).toBe("pending");
  });

  it("asserts NOTHING about the money on a status it does not know", () => {
    const out = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ status: "some_future_state" as BillingDeposit["status"] }),
    );
    expect(out?.kind).toBe("unknown");
    expect(out?.detail).not.toContain("has been credited");
  });

  it("makes NO claim about money on the cancel leg", () => {
    const out = landingMessage({ kind: "cancelled" }, undefined);
    expect(out?.kind).toBe("cancelled");
    expect(out?.detail).not.toContain("Nothing has been charged");
  });

  it("says nothing without a landing", () => {
    expect(landingMessage(null, undefined)).toBeNull();
  });
});

describe("purchaseBounds", () => {
  it("reads the schedule off the credits response", () => {
    const parsed = purchaseBounds(credits({ purchase: purchase() }));
    expect(parsed).toMatchObject({
      currency: "USD",
      minAmount: "5.000000000000",
      maxAmount: "25000.000000000000",
      minFee: "0.800000000000",
      feeRateNumerator: 55000,
      feeRateDenominator: 1000000,
      roundingMode: "half_up",
      feeScheduleId: "fs_1",
      feeScheduleVersion: 3,
    });
  });

  it("answers NULL when the service published no schedule", () => {
    expect(purchaseBounds(credits())).toBeNull();
    expect(purchaseBounds(null)).toBeNull();
    expect(purchaseBounds(undefined)).toBeNull();
  });

  it("answers NULL for a schedule it cannot use", () => {
    expect(
      purchaseBounds(credits({ purchase: purchase({ min_amount: "five" }) })),
    ).toBeNull();
    expect(
      purchaseBounds(credits({ purchase: purchase({ max_amount: "1e5" }) })),
    ).toBeNull();
    expect(
      purchaseBounds(
        credits({ purchase: purchase({ min_amount: "500", max_amount: "5" }) }),
      ),
    ).toBeNull();
    expect(
      purchaseBounds(credits({ purchase: purchase({ currency: "DOLLARS" }) })),
    ).toBeNull();
    for (const scale of [-1, 13, 2.5, Number.NaN]) {
      expect(
        purchaseBounds(
          credits({ purchase: purchase({ minor_unit_scale: scale }) }),
        ),
      ).toBeNull();
    }
  });

  it("refuses an amount that arrived as a NUMBER", () => {
    expect(
      purchaseBounds(
        credits({
          purchase: purchase({
            min_amount: 5 as unknown as string,
          }),
        }),
      ),
    ).toBeNull();
    expect(
      purchaseBounds(
        credits({
          purchase: purchase({
            max_amount: 25000.5 as unknown as string,
          }),
        }),
      ),
    ).toBeNull();
  });

  it("keeps the BOUNDS when only the rate is unusable", () => {
    const parsed = purchaseBounds(
      credits({ purchase: purchase({ fee_rate_denominator: 0 }) }),
    );
    expect(parsed?.minAmount).toBe("5.000000000000");
    expect(parsed?.feeRateDenominator).toBe(0);
    expect(feeNote(parsed)).toContain("minimum $0.80");
  });
});

describe("feeNote", () => {
  it("reconstructs the percentage from the RATIONAL, exactly", () => {
    expect(feeNote(bounds())).toBe(
      "A processing fee of 5.5% (minimum $0.80) is added to the payment.",
    );
  });

  it("renders a whole-number rate without a spurious decimal", () => {
    expect(
      feeNote(bounds({ fee_rate_numerator: 30000, fee_rate_denominator: 1000000 })),
    ).toContain("3%");
  });

  it("says nothing about a rate it cannot state exactly", () => {
    const third = bounds({
      fee_rate_numerator: 1,
      fee_rate_denominator: 3,
      min_fee: "0.000000000000",
    });
    expect(feeNote(third)).toBeNull();
  });

  it("mentions tax only when the schedule collects it", () => {
    expect(feeNote(bounds({ collects_tax: true }))).toContain("plus tax");
    expect(feeNote(bounds())).not.toContain("tax");
  });

  it("says nothing at all without a schedule", () => {
    expect(feeNote(null)).toBeNull();
  });
});

describe("validateAmount", () => {
  it("accepts a plain, cent-aligned amount inside the schedule's bounds", () => {
    for (const ok of ["5", "25", "25.00", "25.5", "25.55", "25000"]) {
      expect(validateAmount(ok, bounds())).toBeNull();
    }
  });

  it("REFUSES TO QUOTE when the service published no schedule", () => {
    for (const anything of ["25", "5", "0", "", "abc"]) {
      expect(validateAmount(anything, null)).toBe(CANNOT_QUOTE);
    }
  });

  it("takes its bounds from the RESPONSE, not from this build", () => {
    const euros = bounds({
      currency: "EUR",
      min_amount: "50.000000000000",
      max_amount: "100.000000000000",
    });
    expect(validateAmount("25", euros)).toContain("minimum");
    expect(validateAmount("25", euros)).toContain("€50");
    expect(validateAmount("500", euros)).toContain("maximum");
    expect(validateAmount("75", euros)).toBeNull();
  });

  it("does not name the unit as dollars", () => {
    const message = validateAmount("abc", bounds({ currency: "EUR" }));
    expect(message).not.toMatch(/dollar|cent/i);
    expect(message).toContain("€25");
  });

  it("refuses anything that is not a plain decimal", () => {
    for (const bad of ["", " ", "abc", "25.555", "1e3", "-5", "$25", "25,00"]) {
      expect(validateAmount(bad, bounds())).not.toBeNull();
    }
  });

  it("takes the PRECISION from the schedule's minor-unit scale, not from two", () => {
    const zeroDecimal = bounds({ minor_unit_scale: 0, min_amount: "500" });
    expect(validateAmount("1000", zeroDecimal)).toBeNull();
    expect(validateAmount("1000.50", zeroDecimal)).toContain("no decimal");

    const threeDecimal = bounds({ minor_unit_scale: 3, min_amount: "1" });
    expect(validateAmount("1.005", threeDecimal)).toBeNull();
    expect(validateAmount("1.0005", threeDecimal)).toContain("3 decimal");
  });

  it("refuses amounts outside the fee schedule", () => {
    expect(validateAmount("4.99", bounds())).toContain("minimum");
    expect(validateAmount("0", bounds())).toContain("minimum");
    expect(validateAmount("25000.01", bounds())).toContain("maximum");
    expect(validateAmount("99999", bounds())).toContain("maximum");
  });

  it("accepts the bounds themselves, however they are spelled", () => {
    const b = bounds();
    for (const ok of ["5", "5.00", "25000", "25000.00"]) {
      expect(validateAmount(ok, b)).toBeNull();
    }
  });

  it("compares WITHOUT parsing, so no bound is decided on a rounded value", () => {
    const b = bounds();
    for (const ok of ["25.55", "0025.00", "8.20", "1000.10"]) {
      expect(validateAmount(ok, b)).toBeNull();
    }
    expect(validateAmount("9", b)).toBeNull();
    expect(validateAmount("100", b)).toBeNull();
    expect(validateAmount("5.1", b)).toBeNull();
    expect(validateAmount("4.9", b)).toContain("minimum");
  });
});

describe("a parked purchase", () => {
  const NOW = new Date("2026-08-29T10:00:00Z");

  it("says so on its row, and says how long", () => {
    const row = depositRow(
      deposit({
        status: "pending",
        credited_at: undefined,
        needs_attention: true,
        needs_attention_since: "2026-08-26T10:00:00Z",
      }),
      false,
      NOW,
    );
    expect(row.needsAttention).toBe(true);
    expect(row.reductionNote).toContain("not progressing automatically");
    expect(row.reductionNote).toContain("3 days");
  });

  it("still says so with no timestamp, rather than saying nothing", () => {
    const row = depositRow(
      deposit({ status: "pending", credited_at: undefined, needs_attention: true }),
      false,
      NOW,
    );
    expect(row.needsAttention).toBe(true);
    expect(row.reductionNote).toContain("not progressing automatically");
    expect(row.reductionNote).not.toContain("for ");
  });

  it("is not claimed for a purchase the service has not parked", () => {
    const absent = depositRow(deposit({ status: "pending", credited_at: undefined }));
    expect(absent.needsAttention).toBe(false);
    expect(absent.reductionNote ?? "").not.toContain("not progressing");
    const older = depositRow(
      deposit({ status: "pending", credited_at: undefined, needs_attention: undefined }),
    );
    expect(older.needsAttention).toBe(false);
  });

  it("replaces the return leg's promise that the balance updates by itself", () => {
    const message = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({
        status: "paid_pending_credit",
        credited_at: undefined,
        needs_attention: true,
        needs_attention_since: "2026-08-29T08:00:00Z",
      }),
      NOW,
    );
    expect(message?.kind).toBe("stalled");
    expect(message?.tone).toBe("blocked");
    expect(message?.detail).toContain("2 hours");
    expect(message?.detail).toContain("support");
    expect(message?.detail).not.toContain("in a moment");
    expect(message?.detail).not.toContain("within a minute");
  });

  it("does not override an outcome the purchase already reached", () => {
    const credited = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({ needs_attention: true }),
      NOW,
    );
    expect(credited?.kind).toBe("credited");

    const refunded = landingMessage(
      { kind: "returned", depositId: "dep_1" },
      deposit({
        status: "refunded",
        refunded_total: "100.000000000000",
        needs_attention: true,
      }),
      NOW,
    );
    expect(refunded?.kind).toBe("reduced");
  });
});

describe("waitingLabel", () => {
  const NOW = new Date("2026-08-29T10:00:00Z");

  it("is coarse, and singular when it should be", () => {
    expect(waitingLabel("2026-08-28T10:00:00Z", NOW)).toBe("1 day");
    expect(waitingLabel("2026-08-26T10:00:00Z", NOW)).toBe("3 days");
    expect(waitingLabel("2026-08-29T09:00:00Z", NOW)).toBe("1 hour");
    expect(waitingLabel("2026-08-29T07:00:00Z", NOW)).toBe("3 hours");
    expect(waitingLabel("2026-08-29T09:59:00Z", NOW)).toBe("1 minute");
    expect(waitingLabel("2026-08-29T09:59:59Z", NOW)).toBe("less than a minute");
  });

  it("reads an unusable timestamp as absent rather than as an age", () => {
    expect(waitingLabel(undefined, NOW)).toBeNull();
    expect(waitingLabel("", NOW)).toBeNull();
    expect(waitingLabel("not a date", NOW)).toBeNull();
    expect(waitingLabel("2026-08-29T14:00:00Z", NOW)).toBeNull();
  });
});

describe("a parked purchase that has since been resolved", () => {
  const NOW = new Date("2026-08-29T10:00:00Z");

  it("stops asking for attention once support has closed it", () => {
    const row = depositRow(
      deposit({
        status: "closed",
        credited_at: undefined,
        manual_close_reason: "confirmed with the customer: the card was never charged",
        needs_attention: true,
        needs_attention_since: "2026-08-26T10:00:00Z",
      }),
      false,
      NOW,
    );
    expect(row.needsAttention).toBe(false);
    expect(row.reductionNote).toContain("closed by support");
    expect(row.reductionNote).not.toContain("not progressing automatically");
  });

  it("stops asking once the money actually arrived", () => {
    const row = depositRow(deposit({ needs_attention: true }), false, NOW);
    expect(row.needsAttention).toBe(false);
    expect(row.reductionNote ?? "").not.toContain("not progressing");
  });

  it("stops asking once it was refunded or reversed", () => {
    for (const status of ["refunded", "partially_refunded", "charged_back", "failed"]) {
      const row = depositRow(
        deposit({ status, credited_at: undefined, needs_attention: true }),
        false,
        NOW,
      );
      expect(row.needsAttention, `status ${status}`).toBe(false);
    }
  });

  it("still asks while the purchase is genuinely unfinished", () => {
    for (const status of ["pending", "paid_pending_credit"]) {
      const row = depositRow(
        deposit({ status, credited_at: undefined, needs_attention: true }),
        false,
        NOW,
      );
      expect(row.needsAttention, `status ${status}`).toBe(true);
    }
  });
});
