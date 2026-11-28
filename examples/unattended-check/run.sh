#!/usr/bin/env bash
# One unattended run, checked from outside. Needs a configured, logged-in ahub
# (newer than 0.15.0), jq, curl, python3 and AHUB_MODEL. Costs tokens. It uses
# port 8766 and permits two curl commands on this profile while it runs.
HERE="$(cd "$(dirname "$0")" && pwd)"
. "$HERE/../lib.sh"

URL=http://127.0.0.1:8766
python3 -B "$HERE/status-api.py" 8766 2>"$WORK/api.log" &
API=$!
UNDO+=("kill $API")
for _ in $(seq 50); do
  kill -0 "$API" 2>/dev/null || die "the stand-in service did not start: $(tail -1 "$WORK/api.log")"
  curl -s -m 2 "$URL/version" >/dev/null && break
  sleep 0.1
done

FIRST="curl -sS --max-time 10 $URL/version"
SECOND="curl -sS --max-time 10 $URL/queue"
permit_cmd "$FIRST"
permit_cmd "$SECOND"
new_agent "$RUN" "You report facts you have checked. You never guess."
"$AHUB" schedule create --name "$RUN" --agent "$RUN" --every 24h --tools cmd --max-steps 6 --prompt \
  "Run each of these once with the cmd tool, copied exactly, with no extra arguments:
1. $FIRST
2. $SECOND
Then reply with only this JSON object: {\"version\": <\"version\" from 1, a string>, \"queue\": <\"queue\" from 2, a number>}. Use null for a value you could not read." >/dev/null
UNDO+=("$(printf '%q schedule rm %q' "$AHUB" "$RUN")")
# Only this script (or your timer) runs it, never `schedule tick`.
"$AHUB" schedule disable "$RUN" >/dev/null

jq -n --arg s "$RUN" --arg a "$FIRST" --arg b "$SECOND" --arg url "$URL" '{
  schedule: $s, commands: [$a, $b],
  facts: {version: {url: ($url+"/version"), field: "version"},
          queue:   {url: ($url+"/queue"),   field: "queue"}}}' >"$WORK/job.json"

checked() { # checked -> sets RECORD and CODE, and remembers the run's thread
  CODE=0
  RECORD="$(AHUB="$AHUB" CHECK_LOG="$WORK/checks.jsonl" python3 -B "$HERE/check.py" run "$WORK/job.json")" || CODE=$?
  local ref thread
  ref="$(jq -r '.run // empty' <<<"$RECORD")"
  [ -n "$ref" ] || return 0
  thread="$("$AHUB" schedule runs --run "$ref" | jq -r '.run.thread // empty')"
  [ -z "$thread" ] || UNDO+=("$(printf '%q thread rm %q' "$AHUB" "$thread")")
}

say "a run whose work checks out"
checked
jq -c '{verdict, notes, tokens}' <<<"$RECORD"
[ "$CODE" = 0 ] && [ "$(jq -r .verdict <<<"$RECORD")" = correct ] || die "expected correct: $RECORD"
pass "both commands ran and both values match what the service says"

say "a run that cannot reach a model"
"$AHUB" agent update "$RUN" --model example/no-such-model >/dev/null
checked
jq -c '{verdict, exit, error: .error[0:100]}' <<<"$RECORD"
[ "$CODE" != 0 ] && [ "$(jq -r .verdict <<<"$RECORD")" = failed_loud ] || die "expected failed_loud: $RECORD"
pass "it failed loudly, with a record that says why"

say "the record of both"
REPORT="$(python3 -B "$HERE/check.py" report "$WORK/checks.jsonl")"
jq -c . <<<"$REPORT"
[ "$(jq .checks <<<"$REPORT")" = 2 ] || die "expected two records"
pass "one record for each run"
