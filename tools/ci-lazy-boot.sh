#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# ci-lazy-boot.sh - one command for the lazy-boot CI loop (.github/workflows/lazy-boot.yml).
# SCRIPTLOOKUP_OK: wraps the gh run list/watch/view/download calls used by hand all through 2026-12-21
#
#   tools/ci-lazy-boot.sh            push the current branch, wait for the lazy-boot run of HEAD, download it, summarize
#   tools/ci-lazy-boot.sh --dispatch start the workflow by hand (workflow_dispatch) instead of relying on the push
#   tools/ci-lazy-boot.sh --run ID   skip push/find: just wait for / download / summarize run ID
#
# Waits with `gh run watch --interval 300` (one poll every 5 minutes, so the GitHub API limit is not burned).
# Artifacts go to $OUT_BASE/lazy-boot-<run> (default /mnt/HC_Volume_105518598/tmp, never the root disk).
# Prints, per boot: the timeline, the summary (pieces filled, MiB, filler totals, errors) and the screenshot paths.
# Exit status: 0 when the run succeeded, 1 otherwise.
set -euo pipefail

REPO=IvanChanPing/just-safari
WF=lazy-boot.yml
OUT_BASE=${OUT_BASE:-/mnt/HC_Volume_105518598/tmp}
cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"

run="" dispatch=0
while [ $# -gt 0 ]; do
  case "$1" in
    --run) run=$2; shift 2 ;;
    --dispatch) dispatch=1; shift ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [ -z "$run" ]; then
  branch=$(git branch --show-current)
  sha=$(git rev-parse HEAD)
  git push -q origin "$sha:refs/heads/$branch"  # this commit, not one made while this runs
  echo "pushed $branch at ${sha:0:7}"
  if [ $dispatch = 1 ]; then
    gh workflow run "$WF" -R "$REPO" --ref "$branch"
    echo "dispatched $WF on $branch"
  fi
  # The run appears a few seconds after the push; look for one of HEAD for up to 2 minutes.
  for _ in $(seq 1 24); do
    run=$(gh run list -R "$REPO" --workflow "$WF" -L 10 --json databaseId,headSha \
      -q ".[] | select(.headSha == \"$sha\") | .databaseId" | head -1)
    [ -n "$run" ] && break
    sleep 5
  done
  if [ -z "$run" ]; then
    echo "no $WF run for ${sha:0:7}: the push touched none of the workflow's paths? try --dispatch" >&2
    exit 1
  fi
fi

out="$OUT_BASE/lazy-boot-$run"
mkdir -p "$out"
echo "run $run: https://github.com/$REPO/actions/runs/$run (artifacts -> $out)"
gh run watch -R "$REPO" "$run" --interval 300 > "$out/watch.log" 2>&1 || true
gh run view -R "$REPO" "$run" --json headSha,conclusion,jobs \
  -q '.headSha[0:7] + " " + .conclusion, (.jobs[] | "  " + .name + ": " + .conclusion)' | tee "$out/result.txt"
gh run download -R "$REPO" "$run" -D "$out" > /dev/null 2>&1 || echo "(no artifacts downloaded)"

for d in "$out"/lazy-boot-*; do
  [ -d "$d" ] || continue
  echo
  echo "=== $(basename "$d")"
  [ -f "$d/timeline.txt" ] && sed 's/^/  /' "$d/timeline.txt"
  [ -f "$d/summary.txt" ] && grep -vE '^ +[0-9]+ \./' "$d/summary.txt" | sed 's/^/  /'
  if [ -d "$d/shots" ]; then
    echo "  screenshots:"
    ls "$d/shots" | sed "s|^|    $d/shots/|"
  fi
done

grep -q ' success$' <(head -1 "$out/result.txt")
