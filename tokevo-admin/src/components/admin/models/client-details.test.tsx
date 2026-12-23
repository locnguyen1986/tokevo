// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeBackend, installDomShims, jsonResponse } from "@/test/dom";
import { ClientDetailsCard } from "./client-details";
import { clientDetailsDraft, clientDetailsPatch } from "./client-details-model";

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const catalog = {
  id: "cat_1",
  public_id: "vendor/model",
  tags: ["fast"],
  notes: "",
  architecture: { tokenizer: "GPT", input_modalities: ["text"], vendor_note: "kept" },
  supported_parameters: { names: ["temperature"], default: { temperature: 0.7, min_p: 0.1 } },
} as unknown as ModelCatalog;

it("sends only what changed and keeps fields it does not know", () => {
  const draft = clientDetailsDraft(catalog);
  expect(clientDetailsPatch(catalog, draft)).toEqual({ patch: {}, errors: [] });
  expect(clientDetailsPatch(catalog, { ...draft, tokenizer: "Claude" }).patch).toEqual({
    architecture: { tokenizer: "Claude", input_modalities: ["text"], vendor_note: "kept" },
  });
  expect(clientDetailsPatch(catalog, { ...draft, defaults: { ...draft.defaults, temperature: "" } }).patch).toEqual({
    supported_parameters: { names: ["temperature"], default: { min_p: 0.1 } },
  });
  expect(clientDetailsPatch(catalog, { ...draft, tags: "a, ,b" }).patch).toEqual({ tags: ["a", "b"] });
});

it("refuses a default that is not a number", () => {
  const draft = clientDetailsDraft(catalog);
  const { errors } = clientDetailsPatch(catalog, { ...draft, defaults: { temperature: "0.7x", top_k: "1.5" } });
  expect(errors).toEqual(["temperature must be a number", "top_k must be a whole number"]);
});

it("shows the details, saves an edit and shows the answer", async () => {
  const sent = fakeBackend(({ method }) => (method === "GET" ? catalog : { ...catalog, notes: "from the server" }));
  render(<ClientDetailsCard publicId="vendor/model" />);
  expect(await screen.findByText("GPT")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Edit details" }));
  const save = screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
  expect(save.disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("Notes"), { target: { value: "hello" } });
  fireEvent.click(save);
  expect(await screen.findByText("from the server")).toBeTruthy();
  expect(sent.at(-1)).toMatchObject({ method: "PATCH", path: "/v1/admin/models/catalogs/vendor/model", body: { notes: "hello" } });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("offers a retry and no edit when the details cannot be read", async () => {
  fakeBackend(() => jsonResponse({ message: "down" }, 500));
  render(<ClientDetailsCard publicId="vendor/model" />);
  expect(await screen.findByRole("button", { name: "Retry" })).toBeTruthy();
  expect((screen.getByRole("button", { name: "Edit details" }) as HTMLButtonElement).disabled).toBe(true);
});
