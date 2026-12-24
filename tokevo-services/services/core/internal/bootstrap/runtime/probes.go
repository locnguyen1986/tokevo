package runtime

import (
	"context"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
)

func coreLivenessHandler(dbPing func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
		defer cancel()
		if err := dbPing(ctx); err != nil {
			log.Warn().Err(err).Msg("/healthz: db ping failed")
			http.Error(w, `{"status":"unhealthy","reason":"db unreachable"}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}

func coreReadinessHandler(dbPing func(context.Context) error, migrationsReady func(context.Context) (bool, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 200*time.Millisecond)
		defer cancel()
		if err := dbPing(ctx); err != nil {
			http.Error(w, `{"status":"not_ready","reason":"db unreachable"}`, http.StatusServiceUnavailable)
			return
		}
		if migrationsReady != nil {
			ok, reason := migrationsReady(ctx)
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"status":"not_ready","reason":"` + reason + `"}`))
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	}
}
