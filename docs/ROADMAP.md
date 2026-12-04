# Roadmap

Ordered by what most threatens the [north star](NORTH-STAR.md). The order is a
proposal and there are no dates. Every item starts with a failing test.

**Reproduced** means it was observed. **From reading** means the code suggests it
and nobody has reproduced it yet: reproduce it first, and drop it if you can't.

## Now: close the known holes

| Item | Promise | Evidence |
|---|---|---|
| A permitted command with no jail rule runs as your user and can read the profile. Jails are opt-in, and a flow you run yourself ignores `--require-jail` | only what you allowed | reproduced |
| A jailed command can't be given a secret it never holds. cell can broker one and its egress rules now name ports; `ahub` still has to wire it, and remove a copy the service echoes back | only what you allowed | reproduced |

## Next: survive concurrency and crashes

| Item | Evidence |
|---|---|
| A run that dies on another machine, or in another container, holds its thread or schedule for up to 30 minutes, and `schedule tick` reports it `skipped` with exit 0 | from reading |
| A lease is renewed between model calls, so one step longer than 30 minutes loses it and ends the turn | from reading |
| A job whose machine is gone for good stays `running`: only the machine that ran it may settle it | from reading |
| A stopped job can leave behind a process that ignores `SIGTERM` after its parent command has exited | from reading |
| A scheduled run's inputs, answer and flow trace have no size limit or pruning | from reading |
| A permitted command that is given a secret can send it anywhere; bindings cover only `http` steps | from reading |
| A bound secret can go over plain `http` to a host that is not local | from reading |
| Output cut at the size cap can keep the start of a secret that redaction then misses | from reading |
| Runs side by side can each pass the token budget check before any is counted | from reading |
| A schedule that falls due after a tick has been busy for 30 minutes waits for it to end | from reading |
| Report a failure to record spend | from reading |
| `schedule show`, `run` and others still take the schedule's name through `--agent`, a leftover that reads as an agent filter | from reading |
| Flow and `cmd` output is capped only after it has all been captured in memory | from reading |
| There is no way to remove a flow secret from a profile | reproduced |
| A flag value that is not a number (`--limit abc`, `--daily-token-budget 5k`) is silently ignored; it should exit 85 | from reading |
| Updates are not signed, and an older build counts as an update | from reading |
| `IsLoopbackHost` is never called: wire it in or remove it | from reading |

## Then: make the tests carry the promises

- Unit tests for the CLI, `bkn`, `memory` and `update`, added as each is touched.
- Add live cases for long threads, the step limit and spend.
- Prove that the characterization tests for the budget and history fixes can
  fail, by breaking the code briefly.

## Later: pulled by real use

- A second provider implementation, when a vendor's shape demands it.
- Prompt improvement from failed eval runs, scored against the run it came from.
- OpenAPI import, only if allowlisted `curl` proves too little.

What we have decided not to build is in [VISION.md](VISION.md#not-the-goal).
