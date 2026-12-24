import { createFileRoute } from "@tanstack/react-router";
import { PromptDetailPage } from "@/components/prompts/prompt-detail";

export const Route = createFileRoute("/prompts/$name")({ component: PromptDetailPage });
