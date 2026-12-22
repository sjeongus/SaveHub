#!/usr/bin/env bash
# Decides which parts of SaveHub to release. For each part it reads the
# version file, and releases it when <part>/v<version> isn't tagged yet (or
# when REBUILD names it). Writes <part>, <part>_version and <part>_prev to
# $GITHUB_OUTPUT and a table to the run summary.
set -euo pipefail

declare -A FILE=(
  [server]=VERSION
  [android]=android/VERSION
  [windows]=packaging/windows/VERSION
)
# What each part is built from. The Windows installer bundles the server, so
# server changes count as Windows changes too.
declare -A PATHS=(
  [server]="cmd/savehub internal web go.mod go.sum Dockerfile VERSION"
  [android]="android"
  [windows]="packaging/windows cmd/savehub-tray cmd/savehub internal web go.mod go.sum"
)

out=${GITHUB_OUTPUT:-/dev/stdout}
summary=${GITHUB_STEP_SUMMARY:-/dev/stderr}
semver='^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'
rebuild=",${REBUILD:-},"

{
  echo "| Part | Version | Last release | Action |"
  echo "| --- | --- | --- | --- |"
} >> "$summary"

for part in server android windows; do
  v=$(tr -d ' \r\n' < "${FILE[$part]}")
  v=${v#v}
  if ! [[ $v =~ $semver ]]; then
    echo "::error file=${FILE[$part]}::'$v' is not a semver version (like 1.2.3 or 1.2.3-beta.1)"
    exit 1
  fi
  tag="$part/v$v"
  # The newest earlier release of this part; before per-part tags, plain v* tags.
  prev=$(git tag -l "$part/v*" --sort=-v:refname | grep -vx "$tag" | head -n1 || true)
  [ -z "$prev" ] && prev=$(git tag -l 'v*' --sort=-v:refname | head -n1 || true)

  action="up to date"
  release=false
  if ! git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
    if [ -n "$prev" ]; then
      newest=$(printf '%s\n%s\n' "${prev##*v}" "$v" | sort -V | tail -n1)
      if [ "$newest" != "$v" ]; then
        echo "::error file=${FILE[$part]}::$part $v is older than the last release $prev"
        exit 1
      fi
    fi
    release=true
    action="**release $v**"
  elif [[ $rebuild == *",$part,"* ]]; then
    release=true
    action="**rebuild $v**"
  elif [ -n "$prev" ] && ! git diff --quiet "$tag" HEAD -- ${PATHS[$part]}; then
    echo "::warning file=${FILE[$part]}::$part changed since $tag but ${FILE[$part]} is still $v; bump it to release the changes."
    action="changed, not bumped"
  fi

  {
    echo "$part=$release"
    echo "${part}_version=$v"
    echo "${part}_prev=$prev"
  } >> "$out"
  echo "| $part | $v | ${prev:-none} | $action |" >> "$summary"
done
