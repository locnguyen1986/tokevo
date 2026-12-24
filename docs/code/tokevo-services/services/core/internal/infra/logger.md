# tokevo-services/services/core/internal/infra/logger

## logger.go

### `GetLogger`

GetLogger returns the global logger instance

- `consoleWriter := zerolog.ConsoleWriter{`: Default to console output with info level

### `New`

New constructs a zerolog logger based on level and format configuration.
