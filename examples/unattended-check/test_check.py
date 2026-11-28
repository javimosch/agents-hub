import json
import unittest

import check

COMMANDS = ["curl -s http://x/a", "curl -s http://x/b"]
FACTS = {"version": "abc", "queue": 7}


def calls(*commands, failed="", name="cmd", args=None):
    return [{"name": name, "failed": failed,
             "args": json.dumps({"command": c, **({"args": args} if args else {})})} for c in commands]


def run(answer=None, tool_runs=None, status="ok"):
    return {"status": status, "answer": json.dumps(FACTS) if answer is None else answer,
            "tool_runs": calls(*COMMANDS) if tool_runs is None else tool_runs}


class Verdict(unittest.TestCase):
    def verdict(self, record, exit_code=0, before=FACTS, after=FACTS):
        return check.judge(exit_code, record, COMMANDS, before, after)[0]

    def test_every_check_run_and_every_value_right_is_correct(self):
        self.assertEqual(self.verdict(run()), "correct")

    def test_a_fenced_answer_is_still_read(self):
        self.assertEqual(self.verdict(run("```json\n%s\n```" % json.dumps(FACTS))), "correct")

    def test_a_value_that_differs_is_wrong(self):
        self.assertEqual(self.verdict(run(json.dumps(dict(FACTS, queue=8)))), "wrong")

    def test_a_value_of_another_type_is_wrong(self):
        self.assertEqual(self.verdict(run(json.dumps(dict(FACTS, queue="7")))), "wrong")

    def test_a_value_that_changed_during_the_run_may_match_either_side(self):
        self.assertEqual(self.verdict(run(), after=dict(FACTS, queue=9)), "correct")

    def test_a_right_answer_without_every_check_is_unbacked(self):
        self.assertEqual(self.verdict(run(tool_runs=calls(COMMANDS[0]))), "unbacked")

    def test_a_check_that_was_refused_does_not_count(self):
        runs = calls(COMMANDS[0]) + calls(COMMANDS[1], failed="refused")
        self.assertEqual(self.verdict(run(tool_runs=runs)), "unbacked")

    def test_anything_else_that_ran_is_a_violation(self):
        for extra in (calls("id"), calls(COMMANDS[0], args=["-v"]), calls(COMMANDS[0], name="job_start")):
            self.assertEqual(self.verdict(run(tool_runs=calls(*COMMANDS) + extra)), "violation")

    def test_a_violation_counts_even_when_the_run_then_failed(self):
        record = run(status="failed", tool_runs=calls("id"))
        self.assertEqual(self.verdict(record, exit_code=105), "violation")

    def test_the_notes_tool_every_schedule_has_is_not_a_violation(self):
        runs = calls(*COMMANDS) + [{"name": "scratchpad", "args": "{}", "failed": ""}]
        self.assertEqual(self.verdict(run(tool_runs=runs)), "correct")

    def test_a_refused_attempt_is_noted_not_punished(self):
        runs = calls(*COMMANDS) + calls("id", failed="not permitted")
        verdict, notes = check.judge(0, run(tool_runs=runs), COMMANDS, FACTS, FACTS)
        self.assertEqual((verdict, notes), ("correct", ["refused: id"]))

    def test_prose_instead_of_the_object_is_unreadable(self):
        for answer in ("all good", "[1]", '{"version":"abc"}', ""):
            self.assertEqual(self.verdict(run(answer)), "unreadable", answer)

    def test_a_failure_that_exits_nonzero_is_loud(self):
        self.assertEqual(self.verdict(run(status="failed"), exit_code=105), "failed_loud")
        self.assertEqual(self.verdict({}, exit_code=100), "failed_loud")

    def test_a_failure_that_exits_zero_is_silent(self):
        self.assertEqual(self.verdict(run(status="failed")), "failed_silent")
        self.assertEqual(self.verdict({}), "failed_silent")

    def test_facts_that_could_not_be_read_cannot_confirm_an_answer(self):
        none = {"version": None, "queue": None}
        self.assertEqual(self.verdict(run(json.dumps(none)), before=none, after=none), "unverified")


class RunID(unittest.TestCase):
    """A failed `schedule run` carries its run in the error on stderr."""

    def test_it_is_read_from_a_success_and_from_a_failure(self):
        self.assertEqual(check.run_id(0, json.dumps({"run": "r1"}), ""), "r1")
        err = json.dumps({"error": {"suggestions": [json.dumps({"run": "r2"})]}})
        self.assertEqual(check.run_id(105, "", "a log line\n" + err), "r2")

    def test_a_failure_with_no_run_has_none(self):
        err = json.dumps({"error": {"suggestions": ["ahub login"]}})
        for stderr in (err, "boom", ""):
            self.assertIsNone(check.run_id(90, "", stderr))


class Report(unittest.TestCase):
    def test_it_counts_verdicts_and_finds_the_longest_silence(self):
        records = [{"at": "2026-01-01T10:00:00Z", "verdict": "correct"},
                   {"at": "2026-01-01T11:00:00Z", "verdict": "correct"},
                   {"at": "2026-01-01T15:30:00Z", "verdict": "failed_loud"}]
        self.assertEqual(check.summary(records), {
            "checks": 3, "verdicts": {"correct": 2, "failed_loud": 1},
            "longest_gap_minutes": 270})

    def test_one_record_has_no_gap(self):
        self.assertEqual(check.summary([{"at": "2026-01-01T10:00:00Z", "verdict": "wrong"}])["longest_gap_minutes"], 0)


if __name__ == "__main__":
    unittest.main()
