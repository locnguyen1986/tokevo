import { createFileRoute } from "@tanstack/react-router";
import { PromptsPage } from "@/components/prompts/prompts-page";

export const Route = createFileRoute("/prompts/")({ component: PromptsPage });
