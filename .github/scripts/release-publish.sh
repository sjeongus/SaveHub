#!/usr/bin/env bash
# Publishes one part's GitHub Release with notes built from the commits that
# touched it since its last release.
#   release-publish.sh <server|android|windows> <version> <prev-tag> [assets...]
# Needs GH_TOKEN, GITHUB_REPOSITORY, GITHUB_REPOSITORY_OWNER, GITHUB_SHA,
# and SERVER_VERSION / SYNCTHING_VERSION for the Windows notes.
set -euo pipefail

part=$1 v=$2 prev=$3
shift 3
tag="$part/v$v"
owner=${GITHUB_REPOSITORY_OWNER,,}
image="ghcr.io/$owner/savehub"

case $part in
  server)
    title="SaveHub Server $v"
    paths="cmd/savehub internal web go.mod go.sum Dockerfile VERSION"
    ;;
  android)
    title="SaveHub for Android $v"
    paths="android"
    ;;
  windows)
    title="SaveHub for Windows $v"
    paths="packaging/windows cmd/savehub-tray cmd/savehub internal web go.mod go.sum"
    ;;
  *)
    echo "unknown part $part" >&2
    exit 1
    ;;
esac

{
  case $part in
    server)
      echo "The SaveHub server as a Docker image, for a NAS or home server:"
      echo
      echo '```'
      echo "docker pull $image:$v"
      echo '```'
      echo
      echo "\`:stable\` always points at the newest server release; \`:latest\` follows ongoing development. On Windows, use the **SaveHub for Windows** installer instead, which bundles the server."
      ;;
    android)
      echo "**\`SaveHub-Android-$v.apk\`** is the SaveHub companion app for Android handhelds and phones. It connects the device to your SaveHub (on Windows or Docker) and syncs its saves, with or without Syncthing. It is not a server on its own."
      echo
      echo "To update, install it over the previous version; pairing and settings are kept."
      ;;
    windows)
      echo "**\`SaveHub-Windows-Setup-$v.exe\`** installs SaveHub on Windows: the SaveHub server ${SERVER_VERSION:+$SERVER_VERSION }and, unless you use your own, Syncthing ${SYNCTHING_VERSION:-}. No admin rights needed."
      echo
      echo "To update from 0.4.0 or newer, press **Update now** in SaveHub's web page. From older versions, run this over your current install: it closes SaveHub, keeps your settings, save library and devices, and starts SaveHub again."
      echo
      echo "Windows may show \"Windows protected your PC\" for a new download: choose **More info → Run anyway**."
      ;;
  esac
  echo
  echo "## Changes"
  echo
  log=$(git log --no-merges --pretty='- %s' ${prev:+"$prev..HEAD"} -- $paths)
  echo "${log:-- Maintenance release.}"
  if [ -n "$prev" ]; then
    echo
    echo "**Full changelog:** https://github.com/$GITHUB_REPOSITORY/compare/$prev...$tag"
  fi
} > notes.md
cat notes.md

flags=()
case $v in
  *-*) flags+=(--prerelease --latest=false) ;;
  *) if [ "$part" = windows ]; then flags+=(--latest); else flags+=(--latest=false); fi ;;
esac

if gh release view "$tag" >/dev/null 2>&1; then
  gh release edit "$tag" --title "$title" --notes-file notes.md
  if [ $# -gt 0 ]; then gh release upload "$tag" "$@" --clobber; fi
else
  gh release create "$tag" "$@" --target "$GITHUB_SHA" --title "$title" --notes-file notes.md "${flags[@]}"
fi
