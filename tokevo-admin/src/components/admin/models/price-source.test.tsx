// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { fakeBackend, installDomShims, jsonResponse } from "@/test/dom";
import { CostHistoryDialog } from "./cost-history";
import { OfferingOrderDialog } from "./offering-order-dialog";

const offering = (id: number, micro: number) =>
  ({
    id,
    provider_name: "Acme",
    upstream_model_id: `up-${id}`,
    eligible: true,
    sell: { price: { lines: [{ unit: "per_1k_prompt_tokens", amount_micro_usd: micro, currency: "USD" }] }, source: "override" },
    cost: { price: { lines: [] }, source: "manual" },
  }) as unknown as CatalogOffering;

let source: () => unknown;
const priced = (value: string) => () => ({ data: [{ config_key: "PRICE_SOURCE", config_value: value, applied_value: value }] });
beforeEach(() => {
  installDomShims();
  fakeBackend(({ path }) => (path.includes("/admin/config") ? source() : { data: [] }));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const refused = () => jsonResponse({ message: "no" }, 403);

it.each([
  ["offerings", priced("offerings"), /callers pay its sell price/],
  ["legacy", priced("legacy"), /Routing does not follow this order/],
  ["shadow", priced("shadow"), /Routing does not follow this order/],
  ["unreadable", refused, /If this deployment prices from offerings/],
])("the order dialog says what the order does when prices are %s", async (_name, answer, text) => {
  source = answer;
  render(<OfferingOrderDialog modelId={1} offerings={[offering(1, 100), offering(2, 200)]} onOpenChange={() => {}} onSaved={() => {}} />);
  expect(await screen.findByText(text)).toBeTruthy();
});

it.each([
  ["offerings", priced("offerings"), true],
  ["legacy", priced("legacy"), false],
  ["unreadable", refused, true],
])("a manual cost can be reverted only where the server takes it (%s)", async (_name, answer, allowed) => {
  source = answer;
  render(<CostHistoryDialog offering={offering(1, 100)} onOpenChange={() => {}} onChanged={() => {}} />);
  await screen.findByText("No cost recorded.");
  await new Promise((r) => setTimeout(r, 20));
  fireEvent.change(document.getElementById("cost-reason")!, { target: { value: "sync is right again" } });
  const button = screen.getByRole("button", { name: "Go back to the synced cost" }) as HTMLButtonElement;
  expect(button.disabled).toBe(!allowed);
});
