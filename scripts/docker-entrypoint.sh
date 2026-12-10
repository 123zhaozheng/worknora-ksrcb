#!/bin/bash
set -e

# ─── Fix ownership of bind-mounted directories ───
# When users bind-mount host directories (e.g. ./data/files),
# the mount inherits the host UID/GID which may differ from the
# container's appuser. This entrypoint runs as root, fixes ownership,
# then drops privileges to appuser via gosu — the same pattern used
# by official postgres/redis images.

# Directories that may be bind-mounted and need appuser access
MOUNT_DIRS=(
    /data/files
)

main() {
    local dir
    for dir in "${MOUNT_DIRS[@]}"; do
        if [ -d "$dir" ]; then
            chown -R appuser:appuser "$dir" 2>/dev/null || true
        fi
    done

    # ─── Drop privileges and exec the main process ───
    exec gosu appuser "$@"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
