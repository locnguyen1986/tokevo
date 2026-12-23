// @vitest-environment jsdom
// What the Edit Provider dialog sends. A wrong address here sends the
// provider's key to the wrong host, so the whole request body is pinned.
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, installDomShims, type SentRequest } from "@/test/dom";
import { ProvidersManagement } from "./providers-management";

vi.mock("@tanstack/react-router", () => ({ Link: () => null }));

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const llm: Provider = {
  id: "prov_1",
  name: "Remote",
  vendor: "openai",
  category: "llm",
  active: true,
  base_url: "https://old.example.com/v1",
  endpoints: [{ url: "https://old.example.com/v1", weight: 1, healthy: true }],
  metadata: {
    description: "Main",
    manual_model_ids: "a,b",
    provider_tier: "priority",
    sync_exclude_pattern: "^test-",
  },
};

async function openEdit(provider: Provider): Promise<SentRequest[]> {
  const sent = fakeBackend(({ method }) => (method === "GET" ? { data: [provider] } : provider));
  render(<ProvidersManagement />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: `Actions for ${provider.name}` }));
  await user.click(await screen.findByText("Edit"));
  await screen.findByLabelText("Base URL");
  return sent;
}

async function save(sent: SentRequest[]) {
  fireEvent.click(screen.getByRole("button", { name: "Save Changes" }));
  await waitFor(() => expect(sent.some((r) => r.method === "PATCH")).toBe(true));
  return sent.find((r) => r.method === "PATCH")!;
}

describe("Edit Provider", () => {
  it("sends a changed Base URL and key without the old endpoint", async () => {
    const sent = await openEdit(llm);
    fireEvent.change(screen.getByLabelText("Base URL"), {
      target: { value: "https://new.example.com/v1" },
    });
    fireEvent.change(document.querySelector('input[type="password"]')!, { target: { value: "sk-new" } });
    expect(await save(sent)).toEqual({
      method: "PATCH",
      path: "/v1/admin/providers/prov_1",
      body: {
        name: "Remote",
        active: true,
        base_url: "https://new.example.com/v1",
        api_key: "sk-new",
        upstream_headers: {},
        metadata: { ...llm.metadata, sync_keep_unlisted_pattern: "" },
      },
    });
  });

  it("sends no address when none changed", async () => {
    const body = (await save(await openEdit(llm))).body;
    expect(body).not.toHaveProperty("base_url");
    expect(body).not.toHaveProperty("endpoints");
  });

  it("lets a web search provider change its Base URL", async () => {
    const sent = await openEdit({
      ...llm,
      vendor: "exa",
      category: "web_search",
      base_url: "https://api.exa.ai",
      endpoints: [{ url: "https://api.exa.ai" }],
      metadata: { web_search_price_per_1k_searches: "5", web_search_price_per_1k_fetches: "1" },
    });
    fireEvent.change(screen.getByLabelText("Base URL"), { target: { value: "https://proxy.example.com" } });
    const body = (await save(sent)).body;
    expect(body).toHaveProperty("base_url", "https://proxy.example.com");
    expect(body).not.toHaveProperty("endpoints");
  });

  it("clears a pattern and keeps metadata the form does not show", async () => {
    const sent = await openEdit({ ...llm, metadata: { sync_exclude_pattern: "^test-", manual_model_ids: "a,b" } });
    fireEvent.change(screen.getByDisplayValue("^test-"), { target: { value: "" } });
    expect((await save(sent)).body).toHaveProperty("metadata", {
      description: "",
      manual_model_ids: "a,b",
      sync_exclude_pattern: "",
      sync_keep_unlisted_pattern: "",
    });
  });

  it("does not offer the type and category for change", async () => {
    await openEdit(llm);
    expect((screen.getByLabelText(/^Vendor/) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("Category") as HTMLSelectElement).disabled).toBe(true);
  });
});
