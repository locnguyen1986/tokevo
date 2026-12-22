import { createFileRoute } from "@tanstack/react-router";
import { VirtualModels } from "@/components/admin/virtual-models/virtual-models";

export const Route = createFileRoute("/models/virtual")({ component: VirtualModels });
