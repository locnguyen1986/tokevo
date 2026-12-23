// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { installDomShims } from "@/test/dom";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";

const get = vi.hoisted(() => vi.fn());
const listProviderModels = vi.hoisted(() => vi.fn());
vi.mock("@/services/audio-settings-service", async (original) => ({
  ...(await original<object>()),
  audioSettingsService: { get, update: vi.fn(), reset: vi.fn() },
}));
vi.mock("@/services/admin-service", () => ({ providerModelService: { listProviderModels } }));

import { AudioSettingsPage } from "./audio-settings";

const settings = {
  speech_model: "acme/realtime",
  speech_default_voice: "alloy",
  speech_response_format: "mp3",
  speech_max_input_chars: 1000,
  speech_max_retries: 1,
  speech_concurrency: 2,
  speech_enabled: true,
  realtime_enabled: true,
  realtime_transcription_model: "",
};

beforeEach(() => {
  installDomShims();
  usePlatformRbacStore.setState({
    permissions: new Set(["admin.settings.manage"]),
    lastCheckedAt: Date.now(),
    lastError: null,
    loadPlatformAccess: async () => {},
  });
  get.mockResolvedValue({ settings, defaults: settings, sources: {}, bounds: {}, options: { voices: ["alloy"], formats: ["mp3"] }, hot: true });
});
afterEach(cleanup);

const warning = /Not an active, priced model/;

it("says the model list failed instead of calling every configured model missing", async () => {
  listProviderModels.mockRejectedValue(new Error("gateway timeout"));
  render(<AudioSettingsPage />);
  expect((await screen.findByRole("alert")).textContent).toContain("gateway timeout");
  expect(screen.queryByText(warning)).toBeNull();

  listProviderModels.mockResolvedValue({ data: [] });
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  expect(screen.getAllByText(warning).length).toBeGreaterThan(0);
});
