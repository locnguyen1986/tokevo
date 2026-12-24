package jobs

import "github.com/rs/zerolog"

func reportUncertainBacklogSeen(log zerolog.Logger, uncertain int64) {
	log.Warn().Int64("uncertain", uncertain).
		Msg("billing attempts are UNCERTAIN and holding customer credit; the settlement " +
			"finalizer resolves each one when evidence arrives or the AT-34 window closes " +
			"(ADR-0002 AT-11/AT-34) and raises the standing alert")
}

func reportUncertainBacklogAlert(log zerolog.Logger, uncertain int64, deferred int) {
	log.Error().Int64("uncertain", uncertain).Int("deferred", deferred).
		Msg("billing attempts are UNCERTAIN and holding customer credit; the finalizer " +
			"resolves them once evidence arrives or the AT-34 window closes (AT-11)")
}
