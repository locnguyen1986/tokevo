package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

var errDraining = errors.New("gateway is draining")

func readinessCheck(cfg Config) (func(context.Context) error, error) {
	peers := map[string]string{
		"core":    cfg.CoreURL,
		"auth":    cfg.AuthURL,
		"billing": cfg.BillingURL,
	}
	selected := make(map[string]string, len(cfg.ReadyzPeers))
	for _, raw := range cfg.ReadyzPeers {
		name := strings.ToLower(strings.TrimSpace(raw))
		url, known := peers[name]
		if !known {
			return nil, fmt.Errorf("GATEWAY_READYZ_PEERS: unknown peer %q (valid: core, auth, billing)", raw)
		}
		if strings.TrimSpace(url) == "" {
			log.Warn().Str("peer", name).
				Msg("readiness peer requested but its URL is not configured; skipping")
			continue
		}
		selected[name] = strings.TrimSpace(url)
	}
	if len(selected) == 0 {
		log.Warn().Msg("readiness has no configured peers; /readyz reflects only this process")
	}

	timeout := cfg.ReadyzPeerTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	names := make([]string, 0, len(selected))
	for name := range selected {
		names = append(names, name)
	}
	sort.Strings(names)

	probe := func(ctx context.Context) error {
		errs := make([]error, len(names))
		var wg sync.WaitGroup
		for i, name := range names {
			wg.Add(1)
			go func(i int, url string) {
				defer wg.Done()
				peerCtx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				errs[i] = peerReady(peerCtx, url)
			}(i, selected[name])
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				return fmt.Errorf("peer %s not ready: %w", names[i], err)
			}
		}
		return nil
	}

	gate := &readinessGate{ttl: readyzCacheTTL, probe: probe, now: time.Now}
	return func(ctx context.Context) error {
		if draining.Load() {
			return errDraining
		}
		return gate.check(ctx)
	}, nil
}

const readyzCacheTTL = time.Second

type readinessGate struct {
	ttl   time.Duration
	probe func(context.Context) error
	now   func() time.Time

	mu       sync.Mutex
	at       time.Time
	err      error
	fresh    bool
	inflight *readinessProbe
}

type readinessProbe struct {
	done chan struct{}
	err  error
}

func (g *readinessGate) check(ctx context.Context) error {
	g.mu.Lock()
	if g.fresh && g.now().Sub(g.at) < g.ttl {
		err := g.err
		g.mu.Unlock()
		return err
	}
	if running := g.inflight; running != nil {
		g.mu.Unlock()
		select {
		case <-running.done:
			return running.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	running := &readinessProbe{done: make(chan struct{})}
	g.inflight = running
	g.mu.Unlock()

	running.err = g.probe(ctx)

	g.mu.Lock()
	if ctx.Err() == nil {
		g.err, g.at, g.fresh = running.err, g.now(), true
	}
	g.inflight = nil
	g.mu.Unlock()
	close(running.done)
	return running.err
}

func peerReady(ctx context.Context, baseURL string) error {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return errors.New("peer URL not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := readinessClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("peer returned status %d", resp.StatusCode)
	}
	return nil
}

var readinessClient = &http.Client{
	Transport: &http.Transport{
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	},
}
