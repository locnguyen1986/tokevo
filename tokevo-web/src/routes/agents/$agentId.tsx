import { createFileRoute, useParams } from "@tanstack/react-router";
import { AgentDetailPage } from "@/components/agents/agent-detail";
import { ManagedAgentDetailPage } from "@/components/agents/managed-agent-detail";
import { isManagedAgentId } from "@/components/agents/managed-agents-model";
import { validateSearchRecord } from "@/lib/search-record";

function AgentRoute() {
  const { agentId } = useParams({ from: "/agents/$agentId" });
  return isManagedAgentId(agentId) ? <ManagedAgentDetailPage /> : <AgentDetailPage />;
}

export const Route = createFileRoute("/agents/$agentId")({
  validateSearch: validateSearchRecord,
  component: AgentRoute,
});
