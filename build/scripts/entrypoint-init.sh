#!/bin/sh
#
# Runs in the init container of a workspace (component "che-webapp-injector"):
# copies the che-webapp binary and its launcher to the volume shared with the
# dev container.

set -eu

SOURCE_DIR="${CHE_WEBAPP_SOURCE_DIR:-/opt/che-webapp}"
TARGET_DIR="${CHE_WEBAPP_TARGET_DIR:-/chewebapp}"

mkdir -p "$TARGET_DIR"

# Copy to a temporary name first and rename, so a file left behind by an
# earlier run of the workspace is replaced in one step.
for file in che-webapp entrypoint.sh; do
    cp "$SOURCE_DIR/$file" "$TARGET_DIR/.$file.tmp"
    chmod 755 "$TARGET_DIR/.$file.tmp"
    mv -f "$TARGET_DIR/.$file.tmp" "$TARGET_DIR/$file"
done

echo "che-webapp: installed into $TARGET_DIR"
