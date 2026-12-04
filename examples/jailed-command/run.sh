#!/usr/bin/env bash
# Scheduled commands and background jobs inside a jail: they work, and cannot
# read your files or reach services on this machine. Needs a configured, logged-in ahub with a
# runner name, cell (with --status-file), jq and curl. No model, no tokens.
# It changes this profile's command rules while it runs, so a spare profile is
# wise.
. "$(dirname "$0")/../lib.sh"

CELL="${AHUB_CELL:-cell}"
"$CELL" run -- true >/dev/null 2>&1 || die "cell cannot make a jail here (set AHUB_CELL to its path)"
shown() { "$AHUB" config show | jq -r ".config$1 // empty"; }
RUNNER="$(shown .runner)"
[ -n "$RUNNER" ] || die "name this machine first: ahub config set --runner <name>"
BKN="$(shown .bkn_url)"
[ -n "$BKN" ] || die "no bkn url in this profile"

# Grants for this run only. One already there stops the script, because taking
# it back would remove what you had permitted.
for c in cat curl; do
  listed allow_cmds "$c" && die "'$c' is already permitted for flows here; use another profile"
  "$AHUB" config set --allow-cmd "$c" >/dev/null
  UNDO+=("$(printf '%q config set --deny-cmd %q' "$AHUB" "$c")")
done
WAS_REQUIRED="$(shown .require_jail)"

echo "only-outside" >"$WORK/private"
# One cmd step that keeps a failure as data, so the run can show it.
make_flow() { # make_flow <name> <command> <args as JSON array>
  jq -n --arg n "$1" --arg c "$2" --argjson a "$3" '{name:$n,start:"c",steps:{
    c:{type:"cmd",command:$c,args:$a,var:"o",on_error:"m",next:"m"},
    m:{type:"message",text:"done"}, e:{type:"end"}}} | .steps.m.next="e"' >"$WORK/$1.json"
  "$AHUB" flow create --file "$WORK/$1.json" >/dev/null
  UNDO+=("$(printf '%q flow rm %q' "$AHUB" "$1")")
}
attended() { "$AHUB" flow run "$1" | jq -r ".data.$2"; }

make_flow "$RUN-read" cat "$(jq -cn --arg f "$WORK/private" '[$f]')"
make_flow "$RUN-reach" curl "$(jq -cn --arg u "$BKN/_health" '["-s","-m","5",$u]')"
make_flow "$RUN-ok" cat '["/usr/lib/os-release"]'

say "bare, a command reads your files and reaches local services"
[ "$(attended "$RUN-read" o)" = only-outside ] || die "the file was not read"
attended "$RUN-reach" o | grep -q '"ok":true' || die "bkn was not reached at $BKN"
pass "both"

say "jailed, it does neither"
"$AHUB" config set --jail cat --jail curl >/dev/null
UNDO+=("$(printf '%q config set --unjail cat --unjail curl' "$AHUB")")
[ "$(attended "$RUN-read" o_code)" = 1 ] || die "the file was still readable"
[ "$(attended "$RUN-reach" o_code)" = 7 ] || die "bkn was still reachable"
pass "cat exits 1 (no such file), curl exits 7 (cannot connect)"

# `schedule run` applies the scheduled rules without waiting for a timer.
scheduled() { # scheduled <flow> -> sets CODE and ERR from the step
  "$AHUB" schedule create --name "$1-s" --flow "$1" --runner "$RUNNER" --every 1h >/dev/null
  UNDO+=("$(printf '%q schedule rm %q' "$AHUB" "$1-s")")
  local run flow
  run="$("$AHUB" schedule run "$1-s" | jq -r .flow_run)"
  flow="$("$AHUB" flow runs --run "$run")"
  CODE="$(jq -r .run.data.o_code <<<"$flow")"; ERR="$(jq -r .run.data.o_err <<<"$flow")"
}

say "a scheduled command runs jailed"
"$AHUB" config set --require-jail >/dev/null
[ "$WAS_REQUIRED" = true ] || UNDO+=("$(printf '%q config set --require-jail=false' "$AHUB")")
"$AHUB" config set --allow-cmd-arg 'cat /usr/lib/os-release' >/dev/null
scheduled "$RUN-ok"
[ "$CODE" = 0 ] || die "it did not run: $CODE $ERR"
pass "exit 0 inside the jail"

say "and without a jail rule it is refused"
"$AHUB" config set --unjail cat >/dev/null
"$AHUB" schedule run "$RUN-ok-s" >"$WORK/again" 2>/dev/null || true
LAST="$("$AHUB" schedule runs --schedule "$RUN-ok-s" --limit 1 | jq -r '.runs[0].id')"
FR="$("$AHUB" schedule runs --run "$LAST" | jq -r .run.flow_run)"
"$AHUB" flow runs --run "$FR" | jq -r .run.data.o_err | grep -q 'must run jailed' || die "it was not refused"
pass "--require-jail"

say "a background job, and a model's cmd tool, follow the same rules"
listed allow_tool_cmds cat && die "'cat' is already permitted for models here; use another profile"
"$AHUB" config set --allow-tool-cmd cat --allow-tool-arg "cat $WORK/private" >/dev/null
UNDO+=("$(printf '%q config set --deny-tool-cmd cat' "$AHUB")")
if "$AHUB" job start --command cat --args "$WORK/private" >/dev/null 2>&1; then
  die "required, a job without a jail rule was started"
fi
"$AHUB" config set --jail cat >/dev/null
JOB="$("$AHUB" job start --command cat --args "$WORK/private" | jq -r .job.id)"
[ "$("$AHUB" job wait "$JOB" --timeout 30 | jq -r .exit_code)" = 1 ] || die "the job read the file"
pass "refused without a rule; jailed, the file is not there"

echo; echo "The jail shares the host's kernel: containment for semi-trusted commands, not hostile ones."
