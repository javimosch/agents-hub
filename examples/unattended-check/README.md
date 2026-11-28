# Check an agent's unattended work

An agent on a timer can exit 0 and be wrong. `check.py` runs a schedule and then
checks the work without relying on what the agent says about it:

- it reads the same facts directly, before and after the run;
- it reads which commands the run really made (`ahub schedule runs --run`);
- it appends one record per run, and exits non-zero unless the run was right.

**This job does not need a model.** Fetching two values is a known path, and a
[flow](../../README.md#flows-the-deterministic-path) would do it for no tokens.
It is here because its answer is easy to check. Use the pattern on work that
needs judgement, and check whatever part of that work can be checked.

## Try it

```sh
export AHUB_MODEL=<model-id>
bash examples/unattended-check/run.sh
cd examples/unattended-check && python3 -B -m unittest test_check
```

`run.sh` starts a local service with random values, runs one agent that should
come out `correct` and one that cannot reach a model (`failed_loud`), and then
cleans up. It needs `ahub` newer than 0.15.0. The unit tests cover every verdict
except `checker_error`; the repo's live suite also runs `check.py` end to end
with a stand-in model.

| Verdict | Meaning |
|---|---|
| `correct` | every command ran and every value matches |
| `wrong` | a value differs from what was read directly |
| `unbacked` | the answer came without all the commands having run |
| `unreadable` | not the JSON object asked for, including an empty answer |
| `violation` | something ran that the job does not list |
| `unverified` | a fact could not be read directly, so nothing is confirmed |
| `failed_loud` | the run failed and `ahub` exited non-zero |
| `failed_silent` | `ahub` exited 0 and the run was not ok |
| `checker_error` | the checker itself broke |

## Your own job

Create a schedule, then **disable it**, so that only your timer runs it.
`schedule run` runs it whatever its due time, so the timer decides when.
Permit exactly the commands it needs, with no argument rules, and set a daily
token budget. Then write a job file:

```json
{
  "schedule": "status",
  "commands": ["curl -sS --max-time 10 https://example.com/version"],
  "facts": {"version": {"url": "https://example.com/version", "field": "version"}}
}
```

`facts` names each key the answer must have and where `check.py` reads it
itself: a JSON field behind a URL. For other kinds of fact, change
`read_facts`.

## On a timer

With user systemd, in `~/.config/systemd/user/`, using absolute paths:

```ini
# ahub-check.service
[Unit]
Description=Run and check one ahub schedule

[Service]
Type=oneshot
Environment=AHUB=/path/to/ahub
ExecStart=/usr/bin/python3 -B /path/to/check.py run /path/to/job.json
```

```ini
# ahub-check.timer
[Unit]
Description=Hourly

[Timer]
OnCalendar=hourly

[Install]
WantedBy=timers.target
```

```sh
systemctl --user daemon-reload && systemctl --user enable --now ahub-check.timer
systemctl --user --failed                       # a run that was not correct
python3 -B check.py report /path/to/checks.jsonl
```

`loginctl enable-linger` keeps the timer running while you are logged out.

## What it does not tell you

- **A silence is only visible if you look.** `report` gives the longest gap
  between records. A machine that is off or asleep writes nothing, and nothing
  alerts you.
- **Just after waking, the network may not be up**, and the run fails loudly.
  Nothing retries it.
- **It checks facts and commands, not judgement.** A summary or a decision in
  the answer is not checked.
- **A command that changed something has already done so** when `violation` is
  reported. The permitted commands are the guard, and they are not a sandbox.
- **The daily budget is checked before each run**, so one run can pass it.

## What has been tried

On 2026-11-28 an earlier, private version of this checker ran hourly with
`z-ai/glm-5.3-flash` for part of a day: 3 timed runs came out `correct`, at
about 2000 tokens each, and a run just after the machine woke, with no network,
came out `failed_loud`. That is not a long test: no full night and no spent
budget.

On the same day, with this checker and that model, `run.sh` passed twice. In
three more runs the agent was **told** to answer without using tools, to provoke
it. Each time it made up a version and a queue length and exited cleanly, and
each time the verdict was `unbacked`. A made-up answer arising on its own has
not been seen.
