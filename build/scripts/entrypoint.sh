#!/bin/sh
#
# Starts the che-webapp server. In a workspace this runs inside the user's dev
# container (postStart event), from the volume the init container populated.
# It therefore has to work in any image: plain POSIX sh, no dependencies.

set -eu

DIR="$(cd "$(dirname "$0")" && pwd)"

# The Che gateway is part of the workspace pod and reaches the server through
# the loopback interface. Not listening on anything else keeps other pods from
# talking to the (unauthenticated) server directly.
export CODE_HOST="${CODE_HOST:-127.0.0.1}"
export WEBAPP_PORT="${WEBAPP_PORT:-3100}"

exec "$DIR/che-webapp"
