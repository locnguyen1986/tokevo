package jobmetrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	InsightsSummary = "insights_summary"
	InsightsLink    = "insights_link"
	UsageReport     = "usage_report"
	Other           = "other"
)

var jobs = map[string]bool{InsightsSummary: true, InsightsLink: true, UsageReport: true}

var (
	lastRunTimestamp = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_core_job_last_run_timestamp_seconds",
		Help: "Unix time the background job's last run finished, success or not; 0 until its first run in this process.",
	}, []string{"job"})

	lastSuccessTimestamp = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_core_job_last_success_timestamp_seconds",
		Help: "Unix time the background job's last successful run finished; 0 until its first success in this process.",
	}, []string{"job"})

	lastRunDuration = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_core_job_last_run_duration_seconds",
		Help: "Wall time of the background job's last run, success or not.",
	}, []string{"job"})
)

func init() {
	for job := range jobs {
		lastRunTimestamp.WithLabelValues(job)
		lastSuccessTimestamp.WithLabelValues(job)
		lastRunDuration.WithLabelValues(job)
	}
}

func PrometheusCollectors() []prometheus.Collector {
	return []prometheus.Collector{lastRunTimestamp, lastSuccessTimestamp, lastRunDuration}
}

func Job(name string) string {
	if jobs[name] {
		return name
	}
	return Other
}

func ObserveRun(job string, start time.Time, err error) {
	job = Job(job)
	now := time.Now()
	lastRunDuration.WithLabelValues(job).Set(now.Sub(start).Seconds())
	lastRunTimestamp.WithLabelValues(job).Set(float64(now.UnixNano()) / 1e9)
	if err == nil {
		lastSuccessTimestamp.WithLabelValues(job).Set(float64(now.UnixNano()) / 1e9)
	}
}
