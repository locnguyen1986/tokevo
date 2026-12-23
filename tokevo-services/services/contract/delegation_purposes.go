package contract

// Delegation purposes — kept here so handler packages reference shared
// constants instead of magic strings.
const (
	PurposeMCPConnectorOutbound = "mcp.connector.outbound"
	PurposeResponsesToolCall    = "responses.tool-call"
	PurposeChatOutbound         = "chat.outbound"
	PurposeTaskAgentOutbound    = "task-agent.outbound"

	// PurposeCoreAccess is the gateway→core envelope purpose.
	// Every request the gateway proxies to tokevo-core carries
	// `purpose=core-access` in its delegation JWT. AcceptGatewayJWT on
	// the core engine accepts only purpose ∈ { core-access,
	// mcp.connector.outbound, responses.tool-call } and rejects everything
	// else with 401.
	PurposeCoreAccess = "core-access"

	// PurposeBillingAccess is the gateway→billing envelope purpose. Every
	// request the gateway proxies to tokevo-billing carries
	// `purpose=billing-access`; billing's AcceptGatewayJWT accepts only
	// this purpose and rejects everything else with 401.
	PurposeBillingAccess = "billing-access"
)

// Delegation audiences.
const (
	AudienceMCP    = "tokevo-mcp"
	AudienceLLMAPI = "tokevo-llm-api"

	// AudienceCore is the cluster-private core service. The gateway
	// uses it on every proxied request; only tokens whose
	// aud claim equals this string are accepted by core's
	// AcceptGatewayJWT middleware.
	AudienceCore = "tokevo-core"

	// AudienceBilling is the cluster-private billing service. The gateway
	// mints it on every /v1/billing/* hop; only tokens whose aud claim
	// equals this string are accepted by billing's AcceptGatewayJWT.
	AudienceBilling = "tokevo-billing"
)
