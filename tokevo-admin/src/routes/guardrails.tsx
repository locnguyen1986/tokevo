import { createFileRoute } from "@tanstack/react-router";
import { GuardrailsOverviewPage } from "@/components/admin/guardrails-overview";

export const Route = createFileRoute("/guardrails")({ component: GuardrailsOverviewPage });
