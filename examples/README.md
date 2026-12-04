# Examples

Each script checks what it claims and exits non-zero if that does not hold.
All need a configured, logged-in `ahub` and `jq`. All but the flows
(`signup-flow`, `weather-page` and `jailed-command`) also need a model that supports tool calls,
and cost tokens.

```sh
export AHUB_MODEL=<model-id>     # AHUB=<path> to use a particular binary
bash examples/eval-from-thread.sh
bash examples/command-limits.sh  # also needs git
bash examples/crash-resume.sh    # Linux
bash examples/unattended-check/run.sh
bash examples/weather-page/run.sh  # no AHUB_MODEL, no tokens
bash examples/jailed-command/run.sh  # needs cell and curl, and a runner name; no tokens
bash examples/signup-flow.sh     # also needs python3; no AHUB_MODEL, no tokens
```

| Example | What it shows |
|---|---|
| [eval-from-thread.sh](eval-from-thread.sh) | a bad answer becomes a test: red before the fix, green after |
| [command-limits.sh](command-limits.sh) | only listed arguments run; commands see only allowed variables |
| [crash-resume.sh](crash-resume.sh) | a turn killed mid tool call resumes; a second turn is refused |
| [signup-flow.sh](signup-flow.sh) with [its flow](signup-flow.json) | a sign-up that pauses for an email, then a password it never keeps |
| [unattended-check/](unattended-check/README.md) | run an agent on a timer and check its work from outside |
| [jailed-command/](jailed-command/run.sh) | a scheduled command and a background job inside a [cell](https://github.com/javimosch/cell) jail: they work, and cannot read your files or reach local services |
| [weather-page/](weather-page/README.md) | a daily job with no model: fetch, format, publish, check it arrived |
| [log-budget.json](log-budget.json) | a flow that keeps the system journal under a budget, with no model call |

## Answer it yourself

With `-i` (`ahub` 0.17.0 or later, Linux) the sign-up flow asks you, and hides
the password as you type. In one terminal, from the repo:

```sh
python3 -B examples/signup-api.py 8765 /tmp/signup-seen
```

The stand-in writes the last request it got, password and all, to that file: use
a made-up password. In another terminal:

```sh
ahub config set --allow-host 127.0.0.1:8765
ahub flow create --file examples/signup-flow.json
ahub flow run example-signup -i
```

Afterwards, `ahub flow rm example-signup` and
`ahub config set --deny-host 127.0.0.1:8765`.

**What they touch.** Each removes the agent, schedule, flow, threads and eval it
created when it ends. The scores of the eval runs stay as history, and tokens
spent count toward your daily budget. `command-limits.sh` and `crash-resume.sh` add command
rules to the profile and take back what they added; they stop if a rule they
need is already there. `unattended-check` does the same, and its finished runs
stay as history. A script killed with `kill -9` cannot clean up. To keep
your own profile out of it, point `AHUB_PROFILE` at a spare one.

**A model is not deterministic.** A script can fail because the model did not do
what was asked. The message says which of the two happened where it can tell.
These were last checked on 2026-11-28; those that call a model used
`z-ai/glm-5.3-flash`. `signup-flow.sh` needs `ahub` 0.15.0 or later, listens
on port 8765, allows host `127.0.0.1` while it runs, and removes its flow. Its
finished runs stay as history.
