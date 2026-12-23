package platformstatus

import (
	"fmt"
	"strings"
	"time"
)

type definition struct {
	id, name, group, description string
	services                     []string
	eval                         func(c *evalCtx) Tri
}

type evalCtx struct {
	in       *Inputs
	views    map[string]*serviceView
	checks   []Check
	settings []string
	summary  string
}

func (c *evalCtx) view(service string) *serviceView {
	if view := c.views[service]; view != nil && view.pods > 0 {
		return view
	}
	return nil
}

func (c *evalCtx) lookup(service, name string) (row, bool) {
	if !contains(c.settings, name) {
		c.settings = append(c.settings, name)
	}
	view := c.view(service)
	if view == nil {
		return row{}, false
	}
	return view.rows[name], true
}

func (c *evalCtx) value(service, name string) (string, bool) {
	r, known := c.lookup(service, name)
	return strings.TrimSpace(r.value), known
}

func (c *evalCtx) lower(service, name string) (string, bool) {
	value, known := c.value(service, name)
	return strings.ToLower(value), known
}

func (c *evalCtx) flag(service, name string) (bool, bool) {
	value, known := c.value(service, name)
	on, _ := parseBool(value)
	return on, known
}

func (c *evalCtx) set(service, name string) (bool, bool) {
	r, known := c.lookup(service, name)
	return r.isSet(), known
}

func (c *evalCtx) add(kind CheckKind, level Level, name, detail string) {
	c.checks = append(c.checks, Check{Name: name, Kind: kind, Level: level, Detail: detail})
}

func (c *evalCtx) require(service, name, label, why string) bool {
	return c.expect(service, name, label, why, LevelFail)
}

func (c *evalCtx) want(service, name, label, why string) bool {
	return c.expect(service, name, label, why, LevelWarn)
}

func (c *evalCtx) expect(service, name, label, why string, missing Level) bool {
	present, known := c.set(service, name)
	switch {
	case !known:
		c.add(KindConfig, LevelUnknown, label, c.unobserved(service))
	case present:
		c.add(KindConfig, LevelOK, label, name+" is set ("+service+")")
	default:
		c.add(KindConfig, missing, label, name+" is not set ("+service+"): "+why)
	}
	return present
}

func (c *evalCtx) probe(name, label string) {
	probe, ok := c.in.Probes[name]
	switch {
	case !ok || probe.Skipped:
		detail := "not probed"
		if probe.Detail != "" {
			detail = probe.Detail
		}
		c.add(KindLive, LevelUnknown, label, detail)
	case probe.OK:
		c.add(KindLive, LevelOK, label, fmt.Sprintf("answered in %d ms", probe.LatencyMS))
	default:
		c.add(KindLive, LevelFail, label, probe.Detail)
	}
}

func (c *evalCtx) pair(name, label, mismatch string) {
	switch c.in.Pairs[name] {
	case "matches-observed-pods":
		c.add(KindLive, LevelOK, label, "fingerprints agree across observed pods")
	case "mismatch":
		c.add(KindLive, LevelFail, label, mismatch)
	default:
		c.add(KindLive, LevelUnknown, label, "not comparable: a side has not reported a fingerprint")
	}
}

func (c *evalCtx) reporting(service string) bool {
	view := c.view(service)
	switch {
	case view == nil:
		c.add(KindLive, LevelUnknown, service+" reporting", c.unobserved(service))
		return false
	case view.live == 0:
		c.add(KindLive, LevelWarn, service+" reporting", fmt.Sprintf("last report %s ago", c.in.Now.Sub(*view.last).Round(time.Second)))
	default:
		c.add(KindLive, LevelOK, service+" reporting", fmt.Sprintf("%d pod(s) reported recently", view.live))
	}
	return true
}

func (c *evalCtx) unobserved(service string) string {
	if c.in.ReportsError != "" {
		return "environment reports could not be read: " + c.in.ReportsError
	}
	return "no " + service + " pod reported in the last hour"
}

func (c *evalCtx) strict() bool { return c.in.Environment == "stag" || c.in.Environment == "prod" }

func (c *evalCtx) prod() bool { return c.in.Environment == "prod" }

func (c *evalCtx) unsafe(service, name, label string) {
	on, known := c.flag(service, name)
	switch {
	case !known:
		c.add(KindConfig, LevelUnknown, label, service+" has not reported its configuration")
	case !on:
		c.add(KindConfig, LevelOK, label, "off")
	case c.strict():
		c.add(KindConfig, LevelFail, label, name+" is on in "+c.in.Environment)
	default:
		c.add(KindConfig, LevelWarn, label, name+" is on (acceptable only in dev)")
	}
}

func Evaluate(in Inputs) Snapshot {
	if in.Now.IsZero() {
		in.Now = time.Now().UTC()
	}
	views := buildViews(&in)
	snapshot := Snapshot{
		Environment: in.Environment, GeneratedAt: in.Now,
		Counts: map[Status]int{}, Features: make([]Feature, 0, len(definitions)),
		Coverage: "observed-pods-only", Notices: []string{},
	}
	if in.ReportsError != "" {
		snapshot.Notices = append(snapshot.Notices, "Environment reports could not be read ("+in.ReportsError+"); settings-based checks read as unknown.")
	}
	statuses := []Status{}
	for _, def := range definitions {
		c := &evalCtx{in: &in, views: views}
		feature := Feature{
			ID: def.id, Name: def.name, Group: def.group, Description: def.description,
			Services: def.services, Enabled: def.eval(c), Checks: c.checks, Settings: c.settings, Summary: c.summary,
		}
		if feature.Checks == nil {
			feature.Checks = []Check{}
		}
		if feature.Settings == nil {
			feature.Settings = []string{}
		}
		finish(&feature)
		snapshot.Counts[feature.Status]++
		statuses = append(statuses, feature.Status)
		snapshot.Features = append(snapshot.Features, feature)
	}
	for _, service := range Services {
		status := serviceStatus(&in, views, service)
		statuses = append(statuses, status.Status)
		snapshot.Services = append(snapshot.Services, status)
	}
	snapshot.Status = Worst(statuses...)
	return snapshot
}

func finish(feature *Feature) {
	configured, correct, warned := Yes, Yes, false
	for _, check := range feature.Checks {
		target := &correct
		if check.Kind == KindConfig {
			target = &configured
		}
		switch check.Level {
		case LevelFail:
			*target = No
		case LevelUnknown:
			if *target == Yes {
				*target = Unknown
			}
		case LevelWarn:
			warned = true
		default:
		}
	}
	if configured == No {
		correct = No
	}
	feature.Configured, feature.Correct = configured, correct
	switch {
	case feature.Enabled == Unknown:
		feature.Status = StatusUnknown
	case feature.Enabled == No:
		feature.Status = StatusDisabled
	case configured == No:
		feature.Status = StatusMisconfigured
	case correct == No:
		feature.Status = StatusFailing
	case warned:
		feature.Status = StatusDegraded
	case configured == Unknown || correct == Unknown:
		feature.Status = StatusUnknown
	default:
		feature.Status = StatusOperational
	}
	for _, level := range []Level{LevelFail, LevelWarn, LevelUnknown} {
		for _, check := range feature.Checks {
			if check.Level == level && feature.Enabled == Yes {
				feature.Summary = check.Name + ": " + check.Detail
				return
			}
		}
	}
	if feature.Summary != "" {
		return
	}
	switch feature.Status {
	case StatusOperational:
		feature.Summary = "Enabled and every check passes"
	case StatusDisabled:
		feature.Summary = "Switched off in this deployment"
	default:
		feature.Summary = "Not enough evidence to judge"
	}
}

var serviceProbes = map[string]string{
	"core": ProbeCoreDatabase, "auth": ProbeAuthReady,
	"billing": ProbeBillingReady, "gateway": ProbeGatewayJWKS,
}

func serviceStatus(in *Inputs, views map[string]*serviceView, service string) ServiceStatus {
	status := ServiceStatus{Service: service, ImageVersions: []string{}}
	view := views[service]
	if view != nil {
		status.Pods, status.StalePods = view.live, view.stale+view.pods-view.live
		status.Profile, status.LastReportAt = view.profile, view.last
		status.ImageVersions = append(status.ImageVersions, view.versions...)
	}
	probe, probed := in.Probes[serviceProbes[service]]
	if probed {
		copied := probe
		status.Probe = &copied
	}
	switch {
	case probed && !probe.Skipped && !probe.OK:
		status.Status, status.Detail = StatusFailing, "probe failed: "+probe.Detail
	case view == nil || view.pods == 0:
		if service == "billing" && (!probed || probe.Skipped) {
			status.Status, status.Detail = StatusDisabled, "not wired to core (no billing URL or service token)"
		} else if probed && probe.OK {
			status.Status, status.Detail = StatusUnknown, "answers its probe but has sent no report (core needs its service token to collect one)"
		} else if in.ReportsError != "" {
			status.Status, status.Detail = StatusUnknown, "environment reports could not be read"
		} else {
			status.Status, status.Detail = StatusUnknown, "no report in the last hour"
		}
	case view.live == 0:
		status.Status, status.Detail = StatusDegraded, "no report in the last 3 minutes"
	case len(view.versions) > 1:
		status.Status, status.Detail = StatusDegraded, "pods run different images: "+strings.Join(view.versions, ", ")
	case len(view.mixed) > 0:
		status.Status, status.Detail = StatusDegraded, fmt.Sprintf("pods disagree on %d setting(s): %s", len(view.mixed), strings.Join(view.mixed, ", "))
	default:
		status.Status, status.Detail = StatusOperational, fmt.Sprintf("%d pod(s) reported in the last 3 minutes", view.live)
	}
	return status
}

type PublicStatus struct {
	Status      string            `json:"status"`
	Environment string            `json:"environment"`
	GeneratedAt time.Time         `json:"generated_at"`
	Components  []PublicComponent `json:"components"`
}

type PublicComponent struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

const (
	PublicOperational   = "operational"
	PublicDegraded      = "degraded"
	PublicPartialOutage = "partial_outage"
	PublicMajorOutage   = "major_outage"
	PublicUnknown       = "unknown"
)

var publicSeverity = map[string]int{
	PublicOperational: 0, PublicUnknown: 1, PublicDegraded: 2, PublicPartialOutage: 3, PublicMajorOutage: 4,
}

var publicComponents = []struct {
	id, name string
	gate     string
	services []string
	features []string
}{
	{"api", "Model API", "", []string{"gateway", "core"}, []string{"gateway", "core-api", "model-catalog"}},
	{"auth", "Sign-in and API keys", "", []string{"auth"}, []string{"auth-service", "oidc"}},
	{"billing", "Billing", "billing-ledger", []string{"billing"}, []string{"billing-ledger", "payments"}},
}

func Public(snapshot Snapshot) PublicStatus {
	result := PublicStatus{
		Status: PublicOperational, Environment: snapshot.Environment,
		GeneratedAt: snapshot.GeneratedAt, Components: []PublicComponent{},
	}
	services := map[string]Status{}
	for _, service := range snapshot.Services {
		services[service.Service] = service.Status
	}
	features := map[string]Status{}
	for _, feature := range snapshot.Features {
		features[feature.ID] = feature.Status
	}
	for _, component := range publicComponents {
		if status, ok := features[component.gate]; component.gate != "" && (!ok || status == StatusDisabled) {
			continue
		}
		statuses := []Status{}
		for _, id := range component.services {
			if status, ok := services[id]; ok && status != StatusDisabled {
				statuses = append(statuses, status)
			}
		}
		for _, id := range component.features {
			if status, ok := features[id]; ok && status != StatusDisabled {
				statuses = append(statuses, status)
			}
		}
		if len(statuses) == 0 {
			continue
		}
		public := publicStatus(Worst(statuses...))
		result.Components = append(result.Components, PublicComponent{ID: component.id, Name: component.name, Status: public})
		if publicSeverity[public] > publicSeverity[result.Status] {
			result.Status = public
		}
	}
	return result
}

func publicStatus(status Status) string {
	switch status {
	case StatusOperational:
		return PublicOperational
	case StatusDegraded:
		return PublicDegraded
	case StatusMisconfigured:
		return PublicPartialOutage
	case StatusFailing:
		return PublicMajorOutage
	default:
	}
	return PublicUnknown
}
