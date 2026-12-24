package runtime

import "testing"

func TestInferenceSeriesAreOnTheScrapedRegistry(t *testing.T) {
	families, err := promRegistry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	have := map[string]bool{}
	for _, fam := range families {
		have[fam.GetName()] = true
	}
	for _, name := range []string{
		"tokevo_inference_stream_end_total",
		"tokevo_inference_reject_total",
		"tokevo_upstream_conn_reused_total",
		"tokevo_inference_admission_stage_seconds",
		"tokevo_inference_upstream_headers_seconds",
		"tokevo_inference_upstream_first_byte_seconds",
		"tokevo_inference_upstream_first_content_seconds",
		"tokevo_core_job_last_run_timestamp_seconds",
		"tokevo_core_job_last_success_timestamp_seconds",
		"tokevo_core_job_last_run_duration_seconds",
	} {
		if !have[name] {
			t.Fatalf("%s is not exposed on core's /metrics registry", name)
		}
	}
}
