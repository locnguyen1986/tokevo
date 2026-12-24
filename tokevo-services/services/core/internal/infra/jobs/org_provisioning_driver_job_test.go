package jobs

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/people/orgprovisioning"
)

func testJobLogger() zerolog.Logger { return zerolog.New(io.Discard) }

type panickingIntentClient struct{ calls atomic.Int64 }

func (p *panickingIntentClient) EnsureIntentForUser(context.Context, uint) (orgprovisioning.Intent, error) {
	return orgprovisioning.Intent{}, nil
}

func (p *panickingIntentClient) List(context.Context, billingcontract.ProvisioningState, int) ([]orgprovisioning.Intent, error) {
	p.calls.Add(1)
	panic("malformed intent: nil map write")
}

func (p *panickingIntentClient) Transition(context.Context, string, orgprovisioning.TransitionRequest) (orgprovisioning.Intent, error) {
	return orgprovisioning.Intent{}, nil
}

type stubProvisioner struct{}

func (stubProvisioner) EnsurePersonalOrg(context.Context, string, uint, uint) (orgprovisioning.OrgView, error) {
	return orgprovisioning.OrgView{}, nil
}

func (stubProvisioner) OrgByID(context.Context, uint) (orgprovisioning.OrgView, bool, error) {
	return orgprovisioning.OrgView{}, false, nil
}

type syncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestDriveRecoversLogsAndCountsAPanic(t *testing.T) {
	out := &syncWriter{}
	client := &panickingIntentClient{}
	driver := orgprovisioning.NewDriver(client, stubProvisioner{}, nil, nil, 0, zerolog.New(out))
	job := NewOrgProvisioningDriverJob(driver, true, time.Hour, zerolog.New(out))

	job.drive()

	if got := client.calls.Load(); got != 1 {
		t.Fatalf("driver called %d times, want 1 — the panic must have been raised inside the cycle", got)
	}
	if got := job.PanicCount(); got != 1 {
		t.Errorf("PanicCount() = %d, want 1 — a recovered panic that is not counted is a silent outage", got)
	}

	logged := out.String()
	if !strings.Contains(logged, `"level":"error"`) {
		t.Errorf("panic was not logged at error level; log was:\n%s", logged)
	}
	if !strings.Contains(logged, "malformed intent") {
		t.Errorf("the panic VALUE was not logged, so an operator cannot tell what failed; log was:\n%s", logged)
	}
	if !strings.Contains(logged, "org_provisioning_driver_job.go") {
		t.Errorf("the logged stack does not reach this job, so the panic cannot be located; log was:\n%s", logged)
	}
	if !strings.Contains(logged, `"panics_total":1`) {
		t.Errorf("the running panic count was not logged; log was:\n%s", logged)
	}
}

func TestTheLoopSurvivesRepeatedPanics(t *testing.T) {
	client := &panickingIntentClient{}
	driver := orgprovisioning.NewDriver(client, stubProvisioner{}, nil, nil, 0, testJobLogger())
	job := NewOrgProvisioningDriverJob(driver, true, time.Millisecond, testJobLogger())

	job.Start()
	defer job.Stop()

	deadline := time.Now().Add(5 * time.Second)
	for job.PanicCount() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the loop stopped after %d panics; a cycle panic must skip the cycle, not end the loop", job.PanicCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDisabledJobNeverStartsAndStopsCleanly(t *testing.T) {
	job := NewOrgProvisioningDriverJob(nil, false, 0, testJobLogger())
	job.Start()
	job.Stop()
	job.Stop()
}

func TestEnabledButUnconfiguredJobDoesNotStart(t *testing.T) {
	driver := orgprovisioning.NewDriver(nil, nil, nil, nil, 0, testJobLogger())
	job := NewOrgProvisioningDriverJob(driver, true, time.Millisecond, testJobLogger())
	job.Start()
	job.Stop()
}

func TestJobIntervalFallsBackToADefault(t *testing.T) {
	job := NewOrgProvisioningDriverJob(nil, true, 0, testJobLogger())
	if job.interval <= 0 {
		t.Fatalf("interval = %s, want a positive default", job.interval)
	}
	if job.interval >= 15*time.Minute {
		t.Errorf("interval = %s, too coarse for a 15-minute provisioning deadline", job.interval)
	}
}

type listCounter struct{ cycles chan struct{} }

func (l listCounter) EnsureIntentForUser(context.Context, uint) (orgprovisioning.Intent, error) {
	return orgprovisioning.Intent{}, nil
}

func (l listCounter) List(_ context.Context, state billingcontract.ProvisioningState, _ int) ([]orgprovisioning.Intent, error) {
	if state == billingcontract.ProvisioningRequested {
		l.cycles <- struct{}{}
	}
	return nil, nil
}

func (l listCounter) Transition(context.Context, string, orgprovisioning.TransitionRequest) (orgprovisioning.Intent, error) {
	return orgprovisioning.Intent{}, nil
}

func TestOrgProvisioningDriverJobRunsWhenSomeoneWaits(t *testing.T) {
	client := listCounter{cycles: make(chan struct{}, 8)}
	wake := make(chan struct{}, 1)
	job := NewOrgProvisioningDriverJob(orgprovisioning.NewDriver(client, stubProvisioner{}, nil, nil, 1, testJobLogger()), true, time.Hour, testJobLogger()).WithWake(wake)
	job.Start()
	defer job.Stop()

	for _, when := range []string{"at startup", "after the wake"} {
		select {
		case <-client.cycles:
		case <-time.After(30 * time.Second):
			t.Fatalf("no cycle %s within 30s", when)
		}
		if when == "at startup" {
			wake <- struct{}{}
		}
	}
}
