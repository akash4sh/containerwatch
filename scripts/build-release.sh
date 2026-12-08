#!/usr/bin/env bash
set -euo pipefail
version=${1:?Provide a release version such as v1.0.0}
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$ ]] || {
  echo 'Release version must be a version tag.' >&2
  exit 2
}
output=${2:-"$PWD/bin/release/$version"}
mkdir -p "$output"
output=$(cd "$output" && pwd)
revision=$(git rev-parse HEAD)
for arch in amd64 arm64; do
  (cd agent && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
    -ldflags="-X main.version=$version -X main.revision=$revision" \
    -o "$output/containerwatch-agent-linux-$arch" ./cmd/containerwatch-agent)
done
for service in backend frontend; do
  image="containerwatch-$service:$version"
  docker build --label "org.opencontainers.image.version=$version" \
    --label "org.opencontainers.image.revision=$revision" \
    --build-arg "CW_VERSION=$version" --build-arg "CW_REVISION=$revision" -t "$image" "$service"
  docker save "$image" | gzip -n >"$output/containerwatch-$service-$version.tar.gz"
done
(cd "$output" && sha256sum containerwatch-* > SHA256SUMS)
