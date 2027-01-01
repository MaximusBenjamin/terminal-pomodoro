#!/bin/sh
# Tests the rules for sessions on the Mac; no simulator is needed.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
swiftc -parse-as-library -o "$out/session_rules" "$here/../Shared/Models.swift" "$here/session_rules.swift"
TZ=UTC "$out/session_rules"
swiftc -parse-as-library -o "$out/every_session" "$here/../Shared/Models.swift" "$here/../Shared/WidgetAPIClient.swift" "$here/every_session.swift"
TZ=UTC "$out/every_session"
