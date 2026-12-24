package clienttelemetry

type Kind string

const (
	KindUserPrompt        Kind = "user_prompt"
	KindAPIRequest        Kind = "api_request"
	KindAPIError          Kind = "api_error"
	KindToolResult        Kind = "tool_result"
	KindToolDecision      Kind = "tool_decision"
	KindAssistantResponse Kind = "assistant_response"
	KindSessionStart      Kind = "session_start"
	KindSessionEnd        Kind = "session_end"
	KindTurn              Kind = "turn"
	KindStreamEvent       Kind = "stream_event"
	KindRetriesExhausted  Kind = "api_retries_exhausted"
	KindRefusal           Kind = "api_refusal"
	KindCompaction        Kind = "compaction"
	KindSubagent          Kind = "subagent_completed"
	KindSkill             Kind = "skill_activated"
	KindSpan              Kind = "span"

	KindTokenUsage  Kind = "token_usage"
	KindTokenTotals Kind = "token_totals"
	KindCost        Kind = "cost"
	KindLinesOfCode Kind = "lines_of_code"
	KindCommit      Kind = "commit"
	KindPullRequest Kind = "pull_request"
	KindActiveTime  Kind = "active_time"
	KindLatency     Kind = "latency"

	KindUnknown Kind = "unknown"
)

const (
	TypeInput         = "input"
	TypeOutput        = "output"
	TypeCacheRead     = "cache_read"
	TypeCacheCreation = "cache_creation"
	TypeReasoning     = "reasoning"
	TypeTotal         = "total"
	TypeAdded         = "added"
	TypeRemoved       = "removed"
)

const (
	MaxLaunchIDLength   = 64
	MaxPromptIDLength   = 128
	MaxRequestRefLength = 128
)
