# tokevo-services/services/core/internal/infra/langfuse: tests

## client_test.go

Every server is on loopback, so the tests that must reach it allow private addresses, and the refusal tests do not.
