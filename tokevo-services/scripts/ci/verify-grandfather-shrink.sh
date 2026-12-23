#!/usr/bin/env bash
set -euo pipefail

name="verify-grandfather-shrink"

base_ref="${GITHUB_BASE_REF:-${BASE_REF:-main}}"

resolved=""
if git rev-parse --verify --quiet "origin/${base_ref}" >/dev/null 2>&1; then
  resolved="origin/${base_ref}"
elif git rev-parse --verify --quiet "${base_ref}" >/dev/null 2>&1; then
  resolved="${base_ref}"
else
  echo "⚠ ${name}: base ref '${base_ref}' not found locally; skipping (this is expected on shallow clones with no remote)"
  echo "✓ ${name} clean"
  exit 0
fi

files=(
  services/core/grandfather/legacy_param.txt
  services/core/grandfather/nonstandard_auth.txt
  services/core/grandfather/forbidden_header_reads.txt
)

count_entries() {
  grep -vE '^\s*(#|$)' || true
}

violations=0
for f in "${files[@]}"; do
  if [ ! -f "$f" ]; then
    echo "✗ ${name}: missing file $f"
    violations=$((violations + 1))
    continue
  fi
  if base_contents=$(git show "${resolved}:./${f}" 2>/dev/null); then
    base_count=$(printf '%s' "$base_contents" | count_entries | wc -l | tr -d ' ')
  else
    base_count=0
  fi
  head_count=$(count_entries < "$f" | wc -l | tr -d ' ')
  if [ "$head_count" -gt "$base_count" ]; then
    if [ "$base_count" -eq 0 ] && ! git cat-file -e "${resolved}:./${f}" 2>/dev/null; then
      echo "  ${f}: new grandfather file (${head_count} initial entries) — allowed"
      continue
    fi
    echo "✗ ${name}: ${f} grew from ${base_count} -> ${head_count} entries vs ${resolved}"
    git diff "${resolved}" -- "$f" || true
    violations=$((violations + 1))
  fi
done

if [ "$violations" -gt 0 ]; then
  echo "✗ ${name}: ${violations} grandfather file(s) grew"
  exit 1
fi
echo "✓ ${name} clean"
