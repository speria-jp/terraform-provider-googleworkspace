#!/usr/bin/env bash
set -euo pipefail

case ${1:-} in
  version)
    awk '
      /^## .* \(Unreleased\)$/ { next }
      /^## / && !seen {
        seen = 1
        if ($0 ~ /^## [0-9]+\.[0-9]+\.[0-9]+ \((January|February|March|April|May|June|July|August|September|October|November|December) ([1-9]|[12][0-9]|3[01]), [0-9]{4}\)$/)
          version = $2
      }
      END {
        if (!version) exit 1
        print version
      }
    '
    ;;
  notes)
    awk -v version="${2:?missing version}" '
      /^## / {
        if (in_section) exit
        in_section = index($0, "## " version " (") == 1
        next
      }
      in_section {
        if (/^[[:space:]]*$/) {
          if (printed) blanks = blanks $0 "\n"
          next
        }
        print blanks $0
        blanks = ""
        printed = 1
      }
      END { if (!printed) exit 1 }
    '
    ;;
  *)
    echo "Usage: $0 version | notes X.Y.Z" >&2
    exit 1
    ;;
esac
