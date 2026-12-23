// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, installDomShims } from "@/test/dom";
import { ProviderModelsManagement } from "./provider-models-management";

vi.mock("@tanstack/react-router", () => ({ Link: () => null }));

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const rows = Array.from({ length: 45 }, (_, i) => ({
  id: `pm_${i}`,
  provider_id: "prov_1",
  provider_vendor: "openai",
  model_public_id: `model-${i}`,
  provider_original_model_id: `model-${i}`,
  model_display_name: `Model ${i}`,
  category: "",
  pricing: { lines: [{ unit: "per_1k_cache_read_tokens", amount_micro_usd: 3, currency: "USD" }] },
  active: true,
  supports_images: true,
}));

function backend() {
  return fakeBackend(({ method, path }) => {
    if (method !== "GET") return {};
    const url = new URL(path, "http://x");
    if (!url.pathname.endsWith("/provider-models")) return { data: [] };
    const offset = Number(url.searchParams.get("offset") ?? 0);
    const limit = Number(url.searchParams.get("limit") ?? 20);
    return { data: rows.slice(offset, offset + limit), total: rows.length };
  });
}

it("finds a model of any page and shows its exact price", async () => {
  backend();
  render(<ProviderModelsManagement />);
  await screen.findByText("Model 0");
  expect(screen.queryByText("Model 44")).toBeNull();
  fireEvent.change(screen.getByPlaceholderText("Search models..."), { target: { value: "model-44" } });
  expect(await screen.findByText("Model 44")).toBeTruthy();
  expect(screen.getByText("Showing 1 of 1 models")).toBeTruthy();
  expect(screen.getByText(/\$0\.003 \/ 1M/)).toBeTruthy();
});

it("keeps an empty category empty and sends no capability", async () => {
  const sent = backend();
  render(<ProviderModelsManagement />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Actions for model-0" }));
  await user.click(await screen.findByText("Edit"));
  fireEvent.click(await screen.findByRole("button", { name: "Save Changes" }));
  await waitFor(() => expect(sent.some((r) => r.method === "PATCH")).toBe(true));
  expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({
    model_display_name: "Model 0",
    category: "",
    token_limits: {},
  });
});
