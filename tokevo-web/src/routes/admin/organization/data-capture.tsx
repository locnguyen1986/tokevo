import { createFileRoute } from "@tanstack/react-router";
import { CaptureSettingsPage } from "@/components/capture/capture-settings-page";

export const Route = createFileRoute("/admin/organization/data-capture")({
  component: CaptureSettingsPage,
});
