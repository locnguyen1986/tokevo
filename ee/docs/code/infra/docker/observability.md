# ee/infra/docker/observability

## prometheus.yml

- `- job_name: tokevo-billing`: Billing's source listener and Compose default both use port 9094.
