#!/usr/bin/env bash
# Use the same commitlint dependencies and repository rules locally and in CI.
set -euo pipefail

if [[ $# != 2 ]]; then
  echo "Usage: bash scripts/check-release-commits.sh BASE HEAD" >&2
  exit 2
fi

release_base=$(git rev-parse --verify --end-of-options "${1}^{commit}")
release_head=$(git rev-parse --verify --end-of-options "${2}^{commit}")
release_base=$(git merge-base "$release_base" "$release_head")
release_root=$(git rev-parse --show-toplevel)
release_linter='docker.io/commitlint/commitlint:21.3.0@sha256:62fd292ea9765218ae76b2db37d61d58b97ed11f1e15bc75d5419376e051ac5a'
checks_dir=/usr/local/lib/node_modules/stellwerk-checks

# No GitHub token or Git directory enters the container. The entire range is
# supplied as data, avoiding event-specific API pagination and empty dispatches.
git log -z --format='%H%x00%B' "$release_base..$release_head" |
  docker run --rm -i --network none --read-only \
    --cap-drop ALL --security-opt no-new-privileges \
    --mount "type=bind,source=$release_root/scripts/lint-release-commits.mjs,target=$checks_dir/lint-release-commits.mjs,readonly" \
    --mount "type=bind,source=$release_root/scripts/lint-release-commits.test.mjs,target=$checks_dir/lint-release-commits.test.mjs,readonly" \
    --mount "type=bind,source=$release_root/commitlint.config.mjs,target=/config/commitlint.config.mjs,readonly" \
    --entrypoint sh "$release_linter" -c \
    'node --test "$1/lint-release-commits.test.mjs" && node "$1/lint-release-commits.mjs"' sh "$checks_dir"
