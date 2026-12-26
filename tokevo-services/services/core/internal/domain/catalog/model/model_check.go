package model

const (
	ModelReady   = "ready"
	ModelRefused = "refused"
	ModelUnknown = "unknown"
)

type ModelCheck struct {
	ModelID string `json:"model_id"`
	// Result is "ready" when the model answered, "refused" when the provider
	// turned the request down, and "unknown" when it was busy or unreachable.
	Result  string `json:"result" enums:"ready,refused,unknown"`
	Status  int    `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}
