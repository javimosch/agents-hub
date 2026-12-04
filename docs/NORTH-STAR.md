# North star: agent runs you can leave unattended

The bet: you can put `ahub` on a timer, walk away, and trust what happens. Every
run either does its job or **fails loudly**, leaves a record you can **resume or
read**, stays **inside its budget**, and **cannot do more than you allowed**.

A feature that weakens one of these four is not progress. Same rule as
[machin's](https://github.com/javimosch/machin) domains: **grown by building real
things.** A capability is added when a real flow, schedule or agent needs it, and
it is believed after being run against a real model.

## The four promises

✅ holds as far as we know · 🟡 holds with known holes · ❌ gap

| Promise | Status | What holds | Known holes |
|---|---|---|---|
| **Fails loudly** | 🟡 | typed exit codes; `schedule tick` exits 105 if any run failed; flows never prompt unless `-i` asks them to; command timeouts hold for the whole process group | a flag value that is not a number is silently ignored |
| **Resumable record** | ✅ | question stored before the model call; full history is paged; replay answers any call a crash left open; one turn per thread; compaction keeps a call with its results; a failed scheduled run names its thread | none known |
| **Inside budget** | 🟡 | checked before a turn; spend recorded however the turn ends, including compaction and eval judges | a failure to record spend is ignored |
| **Only what you allowed** | 🟡 | allowlists live in the profile; argv, never a shell line; a model may only add arguments the operator listed; writes need `--allow-writes`; commands get a minimal environment plus the names you allow; a host rule covers one port, URL values are encoded, secrets can be bound to hosts, and flow, model and job commands can be jailed | a command with no jail rule can read what your user can |

## Capability matrix

| Capability | Status | Notes |
|---|---|---|
| Agents, threads, messages | ✅ | owner-scoped in bkn |
| OpenAI-compatible providers, streaming | ✅ | one interface, one implementation |
| Memory and skills (memgraph) | ✅ | budgeted; degrade unless marked required |
| Tool loop | ✅ | bounded by `--max-steps`; resumable after a crash |
| `cmd` tool | 🟡 | prefix and argument allowlists; see "Only what you allowed" |
| Background jobs | 🟡 | survive the turn; see the ownership item in the roadmap |
| Flows | ✅ | validate, run, pause, resume; only `ask` calls a model |
| Schedules | 🟡 | agents (scratchpad) or flows (named runner, at most once per slot), under a lease; a holder that dies on another machine is waited out |
| Evals | ✅ | run, compare, and build a case from a thread |
| Compaction | ✅ | keeps a tool call with its results |
| Install and self-update | 🟡 | content hash, verified before swapping; unsigned, can downgrade |
| cli-output-spec, cli-guide-spec | 🟡 | commands and flags in `help-json`, the guide, the README and error suggestions are tested against the code; wording is not |
| cli-update-spec, cli-feedback-spec | ✅ | held by unit tests; updates are unsigned (see above) |
| cli-telemetry-spec | not adopted | `ahub` holds credentials and sends no usage data |

✅ in a capability row means shipped with no hole that we know of. It does not
mean proven free of bugs.

## How we know

| Signal | 2026-12-03 |
|---|---|
| Live suite (`test/t-hub.sh`) | 530 passed, 0 failed |
| Unit coverage: `eval` / `provider` / `flow` / `hub` | 79% / 54% / 80% / 54% |
| No unit tests | `bkn`, `out`; `update` and the CLI are tested for their spec behaviour, not every command |
| TDD | mandatory from 2026-11-27; older code is not yet covered |

**The north star is reached** when all four promises are ✅, and each is held by
a test that has been seen to fail.

## Milestones

| Date | What it added or surfaced |
|---|---|
| 2026-09-09 | Chat over bkn, memory and skills, tool loop, flows, schedules, evals, jobs, compaction, self-update |
| 2026-09-10 | Fixes for unattended runs; flow working directory and run read-back |
| 2026-11-27 | Review found and fixed three bugs: history cut at 50 rows, `max_steps` leaving threads unresumable, failed turns not counted. TDD became mandatory. Fixed guide and `help-json` drift, and a `thread list --agent` filter that was silently ignored, now held by tests. Added argument rules for `cmd` and jobs. Aligned to the output, guide, update and feedback specs; `--help` no longer runs commands. Fixed timeouts that children could outlast, including a memgraph call that could hang for good |
| 2026-11-28 | `chat --stream` reports the thread and tool activity. The first dry run of an unattended job showed that a schedule which could not start left no record and kept its lease, so later ticks exited 0. Crash tests (a real `kill -9`, two turns at once) led to leases on threads and schedules, and replay that repairs cut-off tool exchanges. Commands now get a minimal environment; a thread can be turned into an eval case. A sign-up spike showed that values could change the shape of a JSON body; they are now escaped, and flows gained secret inputs. One scheduled run can be read back, and an example checks unattended work from outside. A scheduled run stopped at its step limit now fails instead of being recorded ok. `job stop` stopped signalling PIDs read from shared records. Schedules can run flows on a named runner, with narrower command rules; this showed that flow `ask` steps had skipped the token budget. `flow run -i` lets a person answer a flow; nothing prompts without it |
| 2026-11-29 | Three one-minute spikes attacked the scheduled runner. Crashes never repeated an action. But profile secrets, documented as redacted, were saved through messages, variables and echoes; URL values could add parameters; an allowed host meant every port; and one slow flow held back the rest. All fixed: secrets are refused where kept and bound to hosts, URL values are encoded, ports are named, ticks run in parallel and count missed slots |
| 2026-12-03 | Flow commands can run inside cell. Trying it through `ahub` showed that exit codes alone could not tell a tool from a failed jail; cell gained a status file, which `ahub` reads |
| 2026-12-04 | Jail rules now cover the agent `cmd` tool and background jobs, and `--require-jail` refuses their uncovered commands |
