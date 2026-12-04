#!/usr/bin/env bash
# Assert the committed package index (docs/godoc) matches a fresh `make docs`.
#
# "Godoc drift" = the tracked index files (docs/godoc/**/index.txt) no longer
# reproduce from the current public API via `make godoc-static`. This is the
# docs analogue of check-codegen-drift.sh: it protects the committed index from
# silently falling behind the code.
#
#   exit 0 -> no drift (regeneration is a byte-for-byte no-op)
#   exit 1 -> drift detected (changed, untracked or leftover files listed, diff
#             printed), or `make godoc-static` itself failed (cause printed)
#   exit 2 -> refuses to run: docs/godoc already dirty before regen
#
# Unlike the codegen gate, this one compares with `git status --porcelain`, not
# `git diff --quiet`: a package added to PACKAGES without a committed index shows
# up as an untracked file, and an index left behind for a package dropped from
# PACKAGES shows up as deleted. `git diff` does not see untracked files at all,
# so it would miss the first case. The package list and the generator stay in the
# Makefile (single source): this script only calls `make godoc-static`.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Path that `make godoc-static` owns and this gate is allowed to judge.
DOCS_PATH=docs/godoc

# A pre-existing dirty index would make any post-regen status ambiguous (was it
# the regen, or uncommitted edits?). Refuse rather than report a misleading
# verdict — same fail-fast stance as check-codegen-drift.sh.
if [[ -n "$(git status --porcelain --untracked-files=all -- "$DOCS_PATH")" ]]; then
  echo "error: $DOCS_PATH is already modified before regeneration:" >&2
  git status --short --untracked-files=all -- "$DOCS_PATH" >&2
  echo "commit or discard those changes, then re-run the drift check." >&2
  exit 2
fi

echo "godoc drift check: regenerating package index..."
# Silence make's stdout only; its stderr (e.g. a `go doc` error) still reaches
# the user. A generator failure must not leak make's own exit 2, which this
# script reserves for "dirty before regen", so map it to exit 1 explicitly.
if ! make --no-print-directory godoc-static >/dev/null; then
  echo "error: 'make godoc-static' failed; $DOCS_PATH may be partially regenerated." >&2
  echo "Fix the generation error, restore with 'git checkout -- $DOCS_PATH' (and remove" >&2
  echo "untracked files there), then re-run the drift check." >&2
  exit 1
fi

STATUS="$(git status --porcelain --untracked-files=all -- "$DOCS_PATH")"

if [[ -z "$STATUS" ]]; then
  echo "✅ no godoc drift: committed $DOCS_PATH index reproduces from the code"
  exit 0
fi

echo "⚠️  GODOC DRIFT detected: committed $DOCS_PATH index does not match the code." >&2
echo "Changed (M), untracked (??) or leftover (D) index files:" >&2
echo "$STATUS" >&2
echo >&2
echo "Run 'make docs' and commit the result." >&2
git --no-pager diff -- "$DOCS_PATH" >&2
# `git diff` does not show untracked files: print each new index as a diff
# against /dev/null so its content is visible too. Paths are NUL-delimited so
# C-quoted names cannot break --no-index. `|| true` because --no-index exits 1
# whenever the files differ (always, here) and the verdict is already decided.
while IFS= read -r -d '' untracked; do
  git --no-pager diff --no-index -- /dev/null "$untracked" >&2 || true
done < <(git ls-files -z --others --exclude-standard -- "$DOCS_PATH")
exit 1
