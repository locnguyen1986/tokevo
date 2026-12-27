import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { AnalyticsQuery, AnalyticsSource, Waste } from "../types";
import { WastePanel } from "./waste-panel";

const waste = (over: Partial<Waste> = {}): Waste => ({
  period: { start_date: "2026-12-01", end_date: "2026-12-08" }, spend_usd: "20", requests: 100, waste_usd: "5", waste_requests: 4, share: 0.25,
  reasons: [{ key: "failed", requests: 1, cost_usd: "1" }, { key: "cancelled", requests: 0, cost_usd: "0" }, { key: "repeated", requests: 3, cost_usd: "4" }, { key: "cut_short", requests: 0, cost_usd: "0" }],
  by_model: [{ key: "large", requests: 4, cost_usd: "5" }], by_client: [{ key: "", requests: 4, cost_usd: "5" }],
  sessions_available: true,
  sessions: [{ client_session_id: "abcdef123456789", client_name: "claude-code", user_id: "7", waste_requests: 3, main_reason: "repeated", waste_usd: "4", spend_usd: "9", last_at: "2026-12-02T00:00:00Z" }],
  ...over,
});
const query = (start = "2026-12-01"): AnalyticsQuery => ({ window: { start, end: "2026-12-08" }, filters: {} }) as AnalyticsQuery;
const source = (read: AnalyticsSource["waste"], key: string) => ({ key, waste: read }) as unknown as AnalyticsSource;

describe("WastePanel", () => {
  it("shows the total, the four reasons and who is behind a session", async () => {
    render(<WastePanel source={source(vi.fn().mockResolvedValue(waste()), "a")} query={query()} members={[{ id: 7, name: "Mia" }]} />);
    expect((await screen.findByTestId("waste-total")).textContent).toBe("$5.00");
    for (const text of ["Failed", "Stopped", "Cut short"]) expect(screen.getByText(text)).toBeTruthy();
    const sessions = screen.getByTestId("waste-sessions").textContent;
    expect(sessions).toContain("Mia");
    expect(sessions).toContain("Sent again");
  });

  it("says when nothing stands out, when it failed, and when the window is too long", async () => {
    const { unmount } = render(<WastePanel source={source(vi.fn().mockResolvedValue(waste({ waste_requests: 0, waste_usd: "0" })), "b")} query={query()} />);
    expect((await screen.findByTestId("waste-none")).textContent).toContain("100 requests");
    unmount();
    const failed = render(<WastePanel source={source(vi.fn().mockRejectedValue(new Error("down")), "c")} query={query()} />);
    expect(await screen.findByText("Spend worth a look could not be loaded.")).toBeTruthy();
    failed.unmount();
    const read = vi.fn();
    render(<WastePanel source={source(read, "d")} query={query("2026-01-01")} />);
    expect(screen.getByText(/92 days or fewer/)).toBeTruthy();
    expect(read).not.toHaveBeenCalled();
  });
});
