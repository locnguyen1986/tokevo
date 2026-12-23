// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { installDomShims } from "@/test/dom";

const disputes = vi.hoisted(() => vi.fn());
const decideWriteOff = vi.hoisted(() => vi.fn());
vi.mock("@/services/billing-admin-service", () => ({
  billingAdminService: {
    disputes,
    decideWriteOff,
    refundOrders: vi.fn().mockResolvedValue({ refund_orders: [], count: 0 }),
  },
}));

import { BillingRefunds } from "./billing-refunds";

const dispute = (id: string, review: string) => ({
  dispute_id: id,
  deposit_id: "d1",
  billing_subject_id: "org_1",
  state: "LOST",
  provider_status: "lost",
  livemode: true,
  amount: "100",
  debited_amount: "0",
  platform_loss_amount: "0",
  opened_at: "2026-01-01T00:00:00Z",
  closed_at: "2026-01-02T00:00:00Z",
  age_seconds: 60,
  wallet_frozen: true,
  active_freeze_holds: 1,
  outstanding_debt: "0",
  write_off_review_amount: review,
});

beforeEach(() => {
  installDomShims();
  disputes.mockResolvedValue({ disputes: [dispute("du_waiting", "70"), dispute("du_plain", "0")], count: 2 });
  decideWriteOff.mockResolvedValue({});
});
afterEach(cleanup);

it("asks who bears expired credit only for the dispute that waits, and sends the reason", async () => {
  render(<BillingRefunds />);
  const tab = screen.getByRole("tab", { name: "Disputes" });
  fireEvent.mouseDown(tab);
  fireEvent.click(tab);
  await screen.findByText("du_waiting");
  expect(screen.getAllByRole("button", { name: "Decide" })).toHaveLength(1);

  fireEvent.click(screen.getByRole("button", { name: "Decide" }));
  expect((await screen.findByRole("dialog")).textContent).toContain("$70.00");
  expect(screen.getByRole("combobox", { name: "Decision" }).textContent).toBe("The platform bears it");

  fireEvent.click(screen.getByRole("button", { name: "Record decision" }));
  await screen.findByText(/A reason is required/);
  expect(decideWriteOff).not.toHaveBeenCalled();

  fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "goodwill" } });
  fireEvent.click(screen.getByRole("button", { name: "Record decision" }));
  await waitFor(() => expect(decideWriteOff).toHaveBeenCalledWith("du_waiting", { decision: "platform_loss", reason: "goodwill" }));
});
