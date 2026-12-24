package platformstatus

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/domain/platform/adminconfig"
)

type Status string

const (
	StatusOperational   Status = "operational"
	StatusDegraded      Status = "degraded"
	StatusUnknown       Status = "unknown"
	StatusMisconfigured Status = "misconfigured"
	StatusFailing       Status = "failing"
	StatusDisabled      Status = "disabled"
)

var severity = map[Status]int{
	StatusDisabled: 0, StatusOperational: 1, StatusUnknown: 2,
	StatusDegraded: 3, StatusMisconfigured: 4, StatusFailing: 5,
}

func Worst(statuses ...Status) Status {
	worst := StatusOperational
	for _, status := range statuses {
		if status != StatusDisabled && severity[status] > severity[worst] {
			worst = status
		}
	}
	return worst
}

type Tri string

const (
	Yes     Tri = "yes"
	No      Tri = "no"
	Unknown Tri = "unknown"
)

type Level string

const (
	LevelOK      Level = "ok"
	LevelInfo    Level = "info"
	LevelWarn    Level = "warn"
	LevelUnknown Level = "unknown"
	LevelFail    Level = "fail"
)

type CheckKind string

const (
	KindConfig CheckKind = "config"
	KindLive   CheckKind = "live"
)

type Check struct {
	Name   string    `json:"name"`
	Kind   CheckKind `json:"kind"`
	Level  Level     `json:"level"`
	Detail string    `json:"detail,omitempty"`
}

type Feature struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Description string   `json:"description"`
	Services    []string `json:"services"`
	Enabled     Tri      `json:"enabled"`
	Configured  Tri      `json:"configured"`
	Correct     Tri      `json:"correct"`
	Status      Status   `json:"status"`
	Summary     string   `json:"summary"`
	Checks      []Check  `json:"checks"`
	Settings    []string `json:"settings"`
}

type Probe struct {
	Skipped   bool   `json:"skipped"`
	OK        bool   `json:"ok"`
	Detail    string `json:"detail,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
}

const (
	ProbeCoreDatabase = "core.database"
	ProbeAuthReady    = "auth.readyz"
	ProbeBillingReady = "billing.readyz"
	ProbeGatewayJWKS  = "gateway.jwks"
	ProbeOIDCJWKS     = "oidc.jwks"
)

type CatalogCounts struct {
	ActiveProviders      int64 `json:"active_providers"`
	Providers            int64 `json:"providers"`
	ActiveProviderModels int64 `json:"active_provider_models"`
}

type SignIn struct {
	Effective     map[string]bool
	Capable       map[string]bool
	NotConfigured map[string]string
}

type Inputs struct {
	Environment  string
	Now          time.Time
	Reports      []adminconfig.ObservedReport
	Pairs        map[string]string
	Probes       map[string]Probe
	ReportsError string
	Catalog      *CatalogCounts
	SignIn       *SignIn
	OpenBreakers *int64
}

type ServiceStatus struct {
	Service       string     `json:"service"`
	Status        Status     `json:"status"`
	Pods          int        `json:"pods"`
	StalePods     int        `json:"stale_pods"`
	ImageVersions []string   `json:"image_versions"`
	Profile       string     `json:"profile"`
	LastReportAt  *time.Time `json:"last_report_at,omitempty"`
	Probe         *Probe     `json:"probe,omitempty"`
	Detail        string     `json:"detail"`
}

type Snapshot struct {
	Environment string          `json:"environment"`
	GeneratedAt time.Time       `json:"generated_at"`
	Status      Status          `json:"status"`
	Counts      map[Status]int  `json:"counts"`
	Services    []ServiceStatus `json:"services"`
	Features    []Feature       `json:"features"`
	Coverage    string          `json:"coverage"`
	Notices     []string        `json:"notices"`
}

const reportFreshness = 3 * time.Minute

var Services = []string{"gateway", "core", "auth", "billing"}

type row struct {
	state     string
	value     string
	hasValue  bool
	sensitive bool
}

type serviceView struct {
	name     string
	pods     int
	stale    int
	live     int
	versions []string
	profile  string
	last     *time.Time
	rows     map[string]row
	mixed    []string
}

func buildViews(in *Inputs) map[string]*serviceView {
	views := map[string]*serviceView{}
	reports := append([]adminconfig.ObservedReport(nil), in.Reports...)
	sort.SliceStable(reports, func(i, j int) bool { return reports[i].ObservedAt.After(reports[j].ObservedAt) })
	for _, observed := range reports {
		report := observed.Report
		view := views[report.Service]
		if view == nil {
			view = &serviceView{name: report.Service, rows: map[string]row{}}
			views[report.Service] = view
		}
		if observed.Stale {
			view.stale++
			continue
		}
		view.pods++
		live := in.Now.Sub(observed.ObservedAt) <= reportFreshness
		if live {
			view.live++
		}
		first := view.pods == 1
		evidence := live || first
		if view.last == nil {
			at := observed.ObservedAt
			view.last = &at
			view.profile = report.Profile
		}
		if version := strings.TrimSpace(report.ImageVersion); evidence && version != "" && !contains(view.versions, version) {
			view.versions = append(view.versions, version)
		}
		if !evidence {
			continue
		}
		for _, reported := range report.Rows {
			next := row{state: reported.State, sensitive: reported.Sensitive}
			if reported.Value != nil {
				next.value, next.hasValue = *reported.Value, true
			}
			if first {
				view.rows[reported.Name] = next
				continue
			}
			if previous, ok := view.rows[reported.Name]; ok && (previous.value != next.value || previous.state != next.state) &&
				!contains(view.mixed, reported.Name) {
				view.mixed = append(view.mixed, reported.Name)
			}
		}
	}
	for _, view := range views {
		sort.Strings(view.versions)
		sort.Strings(view.mixed)
	}
	return views
}

func (r row) isSet() bool {
	switch r.state {
	case "set", "default", "old-name":
		return r.sensitive || strings.TrimSpace(r.value) != ""
	}
	return false
}

func parseBool(value string) (bool, bool) {
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	return parsed, err == nil
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
