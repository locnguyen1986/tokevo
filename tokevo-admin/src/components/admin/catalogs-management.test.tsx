// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, installDomShims } from "@/test/dom";
import { CatalogsManagement } from "./catalogs-management";

vi.mock("@tanstack/react-router", () => ({ Link: () => null }));

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const rows = Array.from({ length: 45 }, (_, i) => ({
  id: `cat_${i}`,
  public_id: `vendor/model-${i}`,
  model_display_name: `Model ${i}`,
  active: true,
  requires_feature_flag: "beta",
  context_length: 1000,
}));

function backend() {
  return fakeBackend(({ method, path }) => {
    if (method !== "GET") return {};
    const params = new URL(path, "http://x").searchParams;
    const offset = Number(params.get("offset") ?? 0);
    return { data: rows.slice(offset, offset + Number(params.get("limit") ?? 20)), total: rows.length };
  });
}

async function openEdit() {
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Actions for Model 0" }));
  await user.click(await screen.findByText("Edit Catalog"));
  await screen.findByLabelText("Required Feature Flag");
}

async function save(sent: ReturnType<typeof backend>) {
  fireEvent.click(screen.getByRole("button", { name: /Save/ }));
  await waitFor(() => expect(sent.some((r) => r.method === "PATCH")).toBe(true));
  return sent.find((r) => r.method === "PATCH")?.body;
}

it("finds a catalog of any page", async () => {
  backend();
  render(<CatalogsManagement />);
  await screen.findByText("Model 0");
  fireEvent.change(screen.getByPlaceholderText("Search catalogs..."), { target: { value: "model-44" } });
  expect(await screen.findByText("Model 44")).toBeTruthy();
});

it("clears the feature flag and the context length", async () => {
  const sent = backend();
  render(<CatalogsManagement />);
  await openEdit();
  fireEvent.change(screen.getByLabelText("Required Feature Flag"), { target: { value: "" } });
  fireEvent.change(screen.getByLabelText("Context Length (tokens)"), { target: { value: "" } });
  const body = await save(sent);
  expect(body).toMatchObject({ requires_feature_flag: "", context_length: 0 });
  expect(body).not.toHaveProperty("status");
});

it("leaves an unchanged flag out", async () => {
  const sent = backend();
  render(<CatalogsManagement />);
  await openEdit();
  const body = await save(sent);
  expect(body).not.toHaveProperty("requires_feature_flag");
  expect(body).toMatchObject({ context_length: 1000 });
});
