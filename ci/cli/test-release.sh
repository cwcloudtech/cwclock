#!/usr/bin/env bash

set -e

source ./ci/cli/compute-env.sh

#? GitLab API token: the token part of GIT_CWCLOUD_CREDENTIALS ({username}:{token}), optional for a snapshot
export GITLAB_TOKEN="${GIT_CWCLOUD_CREDENTIALS#*:}"

echo "Starting test release process..."

#? Ensure clean state before testing
rm -rf "${CWCLOCK_CLI_DIR}/dist" || true
mkdir -p "${CWCLOCK_CLI_DIR}/dist"

docker login "${CI_REGISTRY}" --username "${CI_REGISTRY_USER}" --password "${CI_REGISTRY_PASSWORD}"

if ! docker run --rm --privileged \
  -v "$PWD:/go/src/gitlab.com/goreleaser/cwclock" \
  -w "/go/src/gitlab.com/goreleaser/cwclock/${CWCLOCK_CLI_DIR#./}" \
  -v "/var/run/docker.sock:/var/run/docker.sock" \
  -e DOCKER_USERNAME="${CI_REGISTRY_USER}" \
  -e DOCKER_PASSWORD="${CI_REGISTRY_PASSWORD}" \
  -e DOCKER_REGISTRY="${CI_REGISTRY}" \
  -e GITLAB_TOKEN \
  goreleaser/goreleaser release --snapshot --clean --verbose; then
  echo "❌ Test release failed"
  exit 1
fi

if [ ! -d "${CWCLOCK_CLI_DIR}/dist" ] || [ -z "$(ls -A "${CWCLOCK_CLI_DIR}/dist")" ]; then
  echo "❌ No artifacts were created in dist directory"
  exit 1
fi

echo "✅ Test release completed successfully"
echo "📦 Generated artifacts:"
ls -la "${CWCLOCK_CLI_DIR}/dist"
