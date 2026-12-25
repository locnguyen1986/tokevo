import { createFileRoute } from "@tanstack/react-router";
import { WeekPage } from "@/components/projects/week-page";

export const Route = createFileRoute("/projects/week")({ component: WeekPage });
