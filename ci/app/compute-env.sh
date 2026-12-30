#!/usr/bin/env bash

export APPS="ui api ui-and-mobile"
export APP_PREFIX="cwclock"
export VERSION="$(grep -oE "^[0-9\.]+$" VERSION)"
export UI_VERSION="${VERSION}-mobile"
export VERSION_SHA="${VERSION}-${CI_COMMIT_SHORT_SHA}"
export CWCLOCK_API_URL="https://api.cwclock.me"
export CWCLOCK_UI_URL="https://www.cwclock.me"
export CWCLOCK_CORS_ENABLED="off"
export CWCLOCK_MAX_IMAGE_SIZE="2097152"
# CWCloud console behind the UI's "Create a CWCloud account" link (<url>/signup);
# a CI/CD variable of the same name overrides it.
export CWCLOCK_CWCLOUD_CONSOLE_URL="${CWCLOCK_CWCLOUD_CONSOLE_URL:-https://console.cwcloud.tech}"
export CWCLOCK_OTEL_PROTO="otlp/grpc"
export CWCLOCK_MAX_REPORT_SIZE=5000
export CWCLOCK_ACTIVATION_MODE="email"
export CWCLOCK_LIMIT_MAIL=100

# Discord notifications (sign-in/out, bans, creations, cron, errors). Reuses the
# runner secret DISCORD_TOKEN_PUBLIC under the non-prefixed name the api reads
# (DISCORD_TOKEN, matching ~/strong-fish and ~/uprodit). deploy.sh writes it into
# .env.cwclock.api explicitly, since it is neither CWCLOCK_- nor CWCLOUD_-prefixed.
export DISCORD_TOKEN="${DISCORD_TOKEN_PUBLIC:-}"
# The same for Slack (optional): with both, each notice goes to both.
export SLACK_TOKEN="${SLACK_TOKEN_PUBLIC:-}"

echo "VERSION=${VERSION}" > .env.ci
echo "VERSION_SHA=${VERSION_SHA}" >> .env.ci

# Mobile release-signing key (ai-instruct-128). MOBILE_KEYSTORE_BASE64 /
# MOBILE_KEYSTORE_PASSWORD / MOBILE_KEY_ALIAS / MOBILE_KEY_PASSWORD are
# GitLab CI/CD variables (masked, protected on main). Decoded to a file here
# because docker-compose-build.yml's build secret needs a path on disk;
# MOBILE_KEYSTORE_PASSWORD/MOBILE_KEY_ALIAS/MOBILE_KEY_PASSWORD are already
# plain env vars, so compose reads them directly. When the variable isn't
# set (e.g. a fork or local run), MOBILE_KEYSTORE_FILE stays unset and
# docker-compose-build.yml's default (/dev/null) keeps the build working
# with the debug-signing fallback.
if [[ -n "${MOBILE_KEYSTORE_BASE64:-}" ]]; then
  export MOBILE_KEYSTORE_FILE="$(pwd)/mobile-release.keystore"
  echo "${MOBILE_KEYSTORE_BASE64}" | base64 -d > "${MOBILE_KEYSTORE_FILE}"
fi
# docker-compose-build.yml sources these three straight from the
# environment (no `:-default` fallback available for compose secrets), so
# they must always be at least an empty string for local/fork bake runs
# where the real CI/CD variables aren't set.
export MOBILE_KEYSTORE_PASSWORD="${MOBILE_KEYSTORE_PASSWORD:-}"
export MOBILE_KEY_ALIAS="${MOBILE_KEY_ALIAS:-}"
export MOBILE_KEY_PASSWORD="${MOBILE_KEYSTORE_PASSWORD}"
