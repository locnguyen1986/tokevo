ARG BASE_IMAGE=tokevo-lite:local
FROM ${BASE_IMAGE}
COPY --chmod=0644 install.sh install.ps1 /app/web/
COPY --chmod=0644 cli/ /app/web/cli/
USER appuser
