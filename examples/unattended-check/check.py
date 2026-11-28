#!/usr/bin/env python3
"""Runs a schedule once and checks its work without trusting it.

  check.py run <job.json>     run, judge, append one record; exit 0 if correct
  check.py report <log>       count the records and find the longest silence

A job file names a schedule, the only commands it may run, and where each fact
its answer must contain can be read directly. AHUB names the binary, and
CHECK_LOG the record file (default: checks.jsonl beside the job file).
"""
import calendar
import json
import os
import re
import subprocess
import sys
import time
import urllib.request

AHUB = os.environ.get("AHUB", "ahub")
STAMP = "%Y-%m-%dT%H:%M:%SZ"


def judge(exit_code, run, commands, before, after):
    """Returns (verdict, notes). Exit 0 alone never makes a run correct."""
    notes, done, outside = [], set(), []
    for call in run.get("tool_runs") or []:
        try:
            args = json.loads(call.get("args") or "{}")
            command, extra = args.get("command", ""), args.get("args")
        except (ValueError, AttributeError):
            command, extra = call.get("args", ""), None
        if call.get("failed"):
            notes.append(f"refused: {command}")
        elif call.get("name") == "scratchpad":  # every schedule is given it
            continue
        elif call.get("name") != "cmd" or command not in commands or extra:
            outside.append(f"{call.get('name')}: {command} {extra or ''}".strip())
        else:
            done.add(command)
    if outside:  # first: it matters however the run ended
        return "violation", notes + [f"ran {c}" for c in outside]
    if exit_code or run.get("status") != "ok":
        return ("failed_loud" if exit_code else "failed_silent"), notes
    if any(before[k] is None and after[k] is None for k in before):
        return "unverified", notes + ["a fact could not be read directly"]
    text = re.sub(r"^```(?:json)?|```$", "", (run.get("answer") or "").strip()).strip()
    try:
        answer = json.loads(text)
        said = {k: answer[k] for k in before}
    except (ValueError, KeyError, TypeError):
        return "unreadable", notes
    if len(done) < len(set(commands)):
        return "unbacked", notes + [f"{len(done)} of {len(set(commands))} commands ran"]

    def same(a, b):
        return type(a) is type(b) and a == b

    wrong = [f"{k}: said {v!r}, found {before[k]!r}" for k, v in said.items()
             if not (same(v, before[k]) or same(v, after[k]))]
    return ("wrong" if wrong else "correct"), notes + wrong


def run_id(exit_code, stdout, stderr):
    try:
        if exit_code == 0:
            return json.loads(stdout)["run"]
        error = json.loads(stderr.strip().splitlines()[-1])["error"]
        return json.loads(error["suggestions"][0])["run"]
    except (ValueError, KeyError, IndexError, TypeError):
        return None


def summary(records):
    verdicts = {}
    for r in records:
        verdicts[r["verdict"]] = verdicts.get(r["verdict"], 0) + 1
    times = sorted(calendar.timegm(time.strptime(r["at"], STAMP)) for r in records)
    gaps = [b - a for a, b in zip(times, times[1:])]
    return {"checks": len(records), "verdicts": verdicts,
            "longest_gap_minutes": max(gaps, default=0) // 60}


def read_facts(sources):
    """The same facts the agent reports, fetched without ahub or a model."""
    def one(source):
        try:
            with urllib.request.urlopen(source["url"], timeout=20) as response:
                return json.load(response)[source["field"]]
        except (OSError, ValueError, KeyError, TypeError):
            return None
    return {name: one(source) for name, source in sources.items()}


def ahub(*args):
    return subprocess.run([AHUB, *args], capture_output=True, text=True, timeout=1800)


def check(job_file):
    record = {"at": time.strftime(STAMP, time.gmtime())}
    log = os.environ.get("CHECK_LOG") or os.path.join(os.path.dirname(os.path.abspath(job_file)), "checks.jsonl")
    try:
        with open(job_file) as f:
            job = json.load(f)
        before = read_facts(job["facts"])
        made = ahub("schedule", "run", job["schedule"])
        after = read_facts(job["facts"])
        ref, run = run_id(made.returncode, made.stdout, made.stderr), {}
        if ref:
            read = ahub("schedule", "runs", "--run", ref)
            if read.returncode:
                raise RuntimeError("cannot read run " + ref + ": " + read.stderr.strip()[-300:])
            run = json.loads(read.stdout)["run"]
        verdict, notes = judge(made.returncode, run, job["commands"], before, after)
        record.update(verdict=verdict, notes=notes, run=ref, exit=made.returncode,
                      tokens=run.get("tokens", 0), error=run.get("error") or "")
        if made.returncode and not ref:
            record["error"] = made.stderr.strip()[-500:]
    except Exception as e:  # a broken checker must leave a record too
        record.update(verdict="checker_error", notes=[repr(e)])
    with open(log, "a") as f:
        f.write(json.dumps(record) + "\n")
    print(json.dumps(record))
    return 0 if record["verdict"] == "correct" else 1


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "run":
        sys.exit(check(sys.argv[2]))
    if len(sys.argv) == 3 and sys.argv[1] == "report":
        with open(sys.argv[2]) as f:
            print(json.dumps(summary([json.loads(line) for line in f if line.strip()]), indent=2))
        sys.exit(0)
    sys.exit(__doc__)
