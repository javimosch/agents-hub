#!/usr/bin/env bash
# A scheduled job with no model: forecast in, page out, checked. Needs a
# configured, logged-in ahub, jq, curl and python3. No AHUB_MODEL, no tokens,
# no network. Uses port 8767 (PORT to change).
HERE="$(cd "$(dirname "$0")" && pwd)"
. "$HERE/../lib.sh"
case "$HERE" in *" "*) die "a permitted command cannot hold a path with spaces";; esac

PORT="${PORT:-8767}"
URL="http://127.0.0.1:$PORT"
RENDER="$HERE/render.py"
if "$AHUB" flow show example-weather >/dev/null 2>&1; then die "a flow named example-weather already exists"; fi
if ! listed allow_hosts "127.0.0.1:$PORT"; then
  "$AHUB" config set --allow-host "127.0.0.1:$PORT" >/dev/null
  UNDO+=("$(printf '%q config set --deny-host %q' "$AHUB" "127.0.0.1:$PORT")")
fi
if ! listed allow_cmds "python3 -B $RENDER"; then
  "$AHUB" config set --allow-cmd "python3 -B $RENDER" >/dev/null
  UNDO+=("$(printf '%q config set --deny-cmd %q' "$AHUB" "python3 -B $RENDER")")
fi
# Under names of its own, so that real keys are never overwritten. ahub cannot
# remove a secret yet: these two stay in the profile, holding the demo values.
"$AHUB" config set --secret EXAMPLE_ONLY_WRITE=example-write --secret EXAMPLE_ONLY_READ=example-read >/dev/null
sed 's/secret\.PAGE_WRITE_KEY/secret.EXAMPLE_ONLY_WRITE/; s/secret\.PAGE_READ_KEY/secret.EXAMPLE_ONLY_READ/' \
  "$HERE/flow.json" >"$WORK/flow.json"

(cd "$HERE" && exec python3 -B stand-in.py "$PORT" example-write example-read) 2>"$WORK/stand-in.log" &
SERVER=$!
UNDO+=("kill $SERVER")
for _ in $(seq 50); do
  kill -0 "$SERVER" 2>/dev/null || die "the stand-in did not start: $(tail -1 "$WORK/stand-in.log")"
  curl -s -m 2 "$URL/forecast" >/dev/null && break
  sleep 0.1
done

"$AHUB" flow create --file "$WORK/flow.json" >/dev/null
UNDO+=("$(printf '%q flow rm example-weather' "$AHUB")")

job() { # job <forecast url> -> sets CODE and OUT; errors are in $WORK/err
  CODE=0
  OUT="$("$AHUB" flow run example-weather --input forecast_url="$1" \
    --input update_url="$URL/page/data" --input served_url="$URL/page/data.json" \
    --input render="$RENDER" --input place="Example Town" 2>"$WORK/err")" || CODE=$?
}
served() { curl -s -m 5 -H 'x-hart-read-key: example-read' "$URL/page/data.json"; }

say "one run: fetch, format, publish, read back"
job "$URL/forecast"
[ "$CODE" = 0 ] || die "the run failed: $(tail -1 "$WORK/err" | jq -r .error.message)"
jq -c '{status, steps, llm_calls, tokens}' <<<"$OUT"
[ "$(jq -r .llm_calls <<<"$OUT")" = 0 ] || die "a model was called"
[ "$(served | jq -r .place)" = "Example Town" ] || die "the page does not hold the data: $(served)"
pass "the page holds the new data, and no model was called"

say "what the run kept"
RUN_ID="$(jq -r .run <<<"$OUT")"
if "$AHUB" flow runs --run "$RUN_ID" | grep -qE 'example-(write|read)'; then die "a key is in the stored run"; fi
pass "neither key is in the stored run"

say "a forecast that is not what was expected"
BEFORE="$(served)"
job "$URL/forecast?days=2"
[ "$CODE" = 105 ] || die "expected exit 105, got $CODE"
tail -1 "$WORK/err" | jq -r '.error.message[0:90]'
[ "$(served)" = "$BEFORE" ] || die "the page changed"
pass "the run failed and the page kept the last good data"
