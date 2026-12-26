#!/usr/bin/env bash
set -euo pipefail

# Expose T3 Software Factory privately over Tailscale HTTPS (Tailnet only, never public Funnel).
PORT="${T3_FACTORY_PORT:-4377}"
HTTPS_PORT="${T3_FACTORY_TAILSCALE_PORT:-4377}"

echo "Exposing http://127.0.0.1:${PORT} on Tailscale HTTPS port ${HTTPS_PORT}..."
tailscale serve --bg --https="${HTTPS_PORT}" "http://127.0.0.1:${PORT}"
tailscale serve status
