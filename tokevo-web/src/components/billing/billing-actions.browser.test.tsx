// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { BillingActions } from "./billing-actions";
import { useBillingStore } from "@/stores/billing-store";

vi.mock("./deposit-form", () => ({ DepositForm: ({ open }: { open: boolean }) => (open ? <p>Purchase form</p> : null) }));

let root: Root;
let host: HTMLDivElement;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});

const render = (paymentsOff: boolean) =>
  act(async () => root.render(
    <BillingActions orgId={1} credits={null} stale={false} active canManage paymentsOff={paymentsOff} elements={false} adapters={{} as never} adapterReady={false} returnedFromSetup={false} copy={{ addCreditHint: "" } as never} />,
  ));

it("offers no purchase without a payment provider, not even through the anchor", async () => {
  location.hash = "#add-credit";
  await render(true);
  expect(host.querySelector("#add-credit")).toBeNull();
  expect(host.textContent).toContain("Card payments are not enabled");
  expect(host.textContent).not.toContain("Purchase form");
});

it("offers the purchase with a payment provider", async () => {
  await render(false);
  expect(host.querySelector("#add-credit")?.textContent).toBe("Add credit");
  expect(host.textContent).not.toContain("Card payments are not enabled");
});

it("still opens an unfinished purchase after the provider was switched off", async () => {
  useBillingStore.setState({ unverifiedPurchase: { depositId: "dep_1" } as never });
  await render(true);
  const review = [...host.querySelectorAll("button")].find((b) => b.textContent === "Review purchase status")!;
  await act(async () => review.click());
  expect(host.textContent).toContain("Purchase form");
  useBillingStore.setState({ unverifiedPurchase: null });
});
