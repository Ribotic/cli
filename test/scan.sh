#!/bin/sh
# Fails when an image has a known vulnerability, high or critical, that has a fix. The
# scanner gets the image as a file, and no login.
#
# Usage: scan.sh TRIVY_IMAGE FILE.tar
set -eu
docker run --rm -v "$(cd "$(dirname "$2")" && pwd):/scan:ro" "$1" image --quiet --no-progress \
  --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 --input "/scan/$(basename "$2")"
