import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/models/catalogs")({
  beforeLoad: () => {
    throw redirect({ to: "/models", replace: true });
  },
});
