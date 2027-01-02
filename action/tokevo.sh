#!/usr/bin/env bash
set -euo pipefail

MARK='<!-- tokevo:cost -->'
REPO=$GITHUB_REPOSITORY

notice() { echo "::notice title=Tokevo::$1"; }
warn() { echo "::warning title=Tokevo::$1"; }
fail() { echo "::error title=Tokevo::$1"; exit 1; }
output() { echo "$1=$2" >>"$GITHUB_OUTPUT"; }
api() { GH_TOKEN=$INPUT_GITHUB_TOKEN gh api "$@"; }
event() { jq -r "$1 // empty" "$GITHUB_EVENT_PATH"; }

install_cli() {
  command -v tokevo >/dev/null 2>&1 && return
  local releases=https://github.com/locnguyen1986/tokevo/releases
  case "$INPUT_VERSION" in
    latest) export TOKEVO_RELEASES_URL=$releases/latest/download ;;
    *[!0-9.]* | "") fail "version must be latest or a number such as 3.9.0" ;;
    *) export TOKEVO_RELEASES_URL=$releases/download/v$INPUT_VERSION ;;
  esac
  TOKEVO_SKIP_AUTH=1 bash "$GITHUB_ACTION_PATH/../tokevo-web/public/install.sh" >&2
  export PATH="$HOME/.local/bin:$PATH"
}

run_command() {
  install_cli
  local report started code=0
  report=$(mktemp)
  started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  local options=(--name "$INPUT_NAME" --report "$report")
  options+=(--id "github:$REPO:$GITHUB_RUN_ID:$GITHUB_RUN_ATTEMPT:$GITHUB_JOB:$GITHUB_ACTION")
  [ -z "$INPUT_BUDGET" ] || options+=(--budget "$INPUT_BUDGET")
  [ -z "$INPUT_MODEL" ] || options+=(--model "$INPUT_MODEL")
  env -u INPUT_GITHUB_TOKEN tokevo run "${options[@]}" -- bash -c "$INPUT_RUN" || code=$?
  [ -s "$report" ] || exit "$([ "$code" -eq 0 ] && echo 1 || echo "$code")"

  output run-id "$(jq -r .run_id "$report")"
  output cost "$(jq -r .cost_usd "$report")"
  output budget-reached "$(jq -r .budget_reached "$report")"
  if [ "$(jq -r .requests "$report")" = 0 ]; then
    warn "Tokevo served no request. The agents made none, used a login of their own, or asked for a model that is not in your catalog."
    exit "$code"
  fi
  [ "$(jq -r .budget_reached "$report")" != true ] || warn "The run reached its budget, so Tokevo refused further requests."

  local pr
  pr=$(find_pull_request "$started") || pr=
  if [ -n "$pr" ]; then
    output pull-request "$pr"
    [ "$INPUT_COMMENT" = false ] || comment "$pr" "$report" || warn "The comment on pull request $pr could not be written. The job needs the permission pull-requests: write."
  fi
  exit "$code"
}

find_pull_request() {
  if [ -n "$INPUT_PULL_REQUEST" ]; then
    case "$INPUT_PULL_REQUEST" in *[!0-9]*) warn "pull-request is not a number" >&2; return 1 ;; esac
    echo "$INPUT_PULL_REQUEST"
    return
  fi
  local number branch found
  number=$(event .pull_request.number)
  if [ -n "$number" ]; then echo "$number"; return; fi
  branch=$(git rev-parse --abbrev-ref HEAD 2>/dev/null || true)
  found=$(api "repos/$REPO/pulls?state=open&sort=created&direction=desc&per_page=50")
  number=$(jq -r --arg b "$branch" --arg r "$REPO" 'map(select(.head.ref == $b and .head.repo.full_name == $r)) | .[0].number // empty' <<<"$found")
  if [ -n "$number" ]; then echo "$number"; return; fi
  number=$(jq -r --arg since "$1" 'map(select(.created_at >= $since) | .number) | join(" ")' <<<"$found")
  case "$number" in
    "") notice "The run opened no pull request, so its cost is only in Insights." >&2; return 1 ;;
    *" "*) warn "Pull requests $number were opened during the run. Set pull-request to say which one gets the cost." >&2; return 1 ;;
    *) echo "$number" ;;
  esac
}

own_comment() {
  local me
  me=$(api user --jq .login 2>/dev/null) || me='github-actions[bot]'
  local page=1 found
  while [ "$page" -le 10 ]; do
    found=$(api "repos/$REPO/issues/$1/comments?per_page=100&page=$page")
    jq -ce --arg me "$me" --arg mark "$MARK" 'map(select(.user.login == $me and (.body | startswith($mark)))) | .[0] | select(. != null) | {id, body}' <<<"$found" && return
    [ "$(jq length <<<"$found")" -eq 100 ] || return 0
    page=$((page + 1))
  done
}

runs_in() {
  sed -n 's/^<!-- tokevo-run: \([0-9a-f-]\{36\}\) \({.*}\) -->$/\1 \2/p'
}

comment() {
  local pr=$1 report=$2 old body
  old=$(own_comment "$pr")
  body=$({
    [ -z "$old" ] || jq -r .body <<<"$old" | tr -d '\r' | runs_in
    jq -r --arg name "$INPUT_NAME" --arg url "$GITHUB_SERVER_URL/$REPO/actions/runs/$GITHUB_RUN_ID" \
      '"\(.run_id) \({name: $name, cost: .cost_usd, budget: .budget_usd, requests: .requests, state: .state, stopped: .budget_reached, url: $url} | tojson)"' "$report"
  } | render)
  if [ -n "$old" ]; then
    jq -n --arg body "$body" '{body: $body}' | api -X PATCH "repos/$REPO/issues/comments/$(jq -r .id <<<"$old")" --input - >/dev/null
  else
    jq -n --arg body "$body" '{body: $body}' | api -X POST "repos/$REPO/issues/$pr/comments" --input - >/dev/null
  fi
}

render() {
  jq -Rrs --arg mark "$MARK" '
    def money: tonumber as $n | if $n > 0 and $n < 0.01 then "less than $0.01" else ($n * 100 | round | tostring | if length < 3 then ("000" + .)[-3:] else . end | "$" + .[:-2] + "." + .[-2:]) end;
    [split("\n")[] | select(length > 0) | {id: .[:36], run: (.[37:] | fromjson)}] as $runs
    | ($runs | map(.run.cost | tonumber) | add) as $total
    | [ $mark,
        "**The work of agents on this pull request cost \($total | money)**, in \($runs | length) \(if ($runs | length) == 1 then "run" else "runs" end).",
        "",
        "| Run | Result | Cost | Budget | Requests |",
        "|---|---|---:|---:|---:|",
        ($runs[] | "| [\(.run.name)](\(.run.url)) | \(if .run.stopped then "stopped at its budget" elif .run.state == "completed" then "completed" else "failed" end) | \(.run.cost | money) | \(if .run.budget then (.run.budget | money) else "none" end) | \(.run.requests) |"),
        "",
        "<sub>Metered by Tokevo. When this pull request is merged, the cost counts for it.</sub>",
        ($runs[] | "<!-- tokevo-run: \(.id) \(.run | tojson) -->")
      ] | join("\n")'
}

report_merge() {
  local pr old runs status body
  pr=$(event .pull_request.number)
  if [ "$(event .pull_request.merged)" != true ]; then
    notice "The pull request was closed without a merge, so there is nothing to report."
    return
  fi
  [ -n "$TOKEVO_API_KEY" ] || { notice "No api-key is available here. Workflows for forks get no secrets."; return; }
  old=$(own_comment "$pr")
  runs=$([ -z "$old" ] || jq -r .body <<<"$old" | tr -d '\r' | runs_in | cut -d' ' -f1 | jq -Rsc 'split("\n") | map(select(length > 0)) | unique')
  if [ -z "$runs" ] || [ "$runs" = "[]" ]; then
    notice "No Tokevo run worked on this pull request."
    return
  fi
  body=$(jq -c --argjson runs "$runs" --arg repo "$REPO" '.pull_request | {
    kind: "pr_merged", source: "github_action", external_id: "github:\($repo)#\(.number)", repo: $repo, ref: .merge_commit_sha,
    title: .title[:512], url: .html_url, occurred_at: .merged_at, run_ids: $runs,
    metrics: {loc_added: .additions, loc_deleted: .deletions, files_changed: .changed_files}}' "$GITHUB_EVENT_PATH")
  local answer
  answer=$(mktemp)
  status=$(printf 'header = "Authorization: Bearer %s"\n' "$TOKEVO_API_KEY" | curl -sS -K - -o "$answer" -w '%{http_code}' -H 'Content-Type: application/json' --data-binary "$body" "${TOKEVO_BASE_URL%/}/v1/outcomes")
  output pull-request "$pr"
  case "$status" in
    200 | 201) notice "Pull request $pr now has the cost of its $(jq length <<<"$runs") runs in Insights." ;;
    *) fail "Tokevo answered $status: $(head -c 300 "$answer")" ;;
  esac
}

if [ -n "$INPUT_RUN" ]; then
  [ -n "$TOKEVO_API_KEY" ] || fail "api-key is empty. Is the secret set, and is this not a workflow from a fork?"
  run_command
elif [ "$(event .action)" = closed ] && [ -n "$(event .pull_request.number)" ]; then
  report_merge
else
  fail "Set run to a command, or use the action on pull_request: closed to report a merge."
fi
