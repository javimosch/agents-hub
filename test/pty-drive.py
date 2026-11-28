#!/usr/bin/env python3
"""Runs a command on a real terminal and answers it, for the live suite.

  pty-drive.py <stdout-file> <steps-json> -- command...

stdin and stderr are the terminal; stdout goes to the file. steps is a list of
[text to wait for, keys to type]. Prints JSON: the exit code, everything the
terminal showed, and whether it still echoed after the command had finished.
"""
import json
import os
import pty
import select
import signal
import subprocess
import sys
import termios

stdout_file, steps, command = sys.argv[1], json.loads(sys.argv[2]), sys.argv[4:]
pid, master = pty.fork()
if pid == 0:
    # Handled, not ignored, so that the command starts with the default: a
    # Ctrl-C reaches both, and this has to outlive it to look at the terminal.
    for s in (signal.SIGINT, signal.SIGQUIT, signal.SIGTSTP):
        signal.signal(s, lambda *a: None)
    with open(stdout_file, "wb") as out:
        code = subprocess.run(command, stdout=out).returncode
    echo = "on" if termios.tcgetattr(0)[3] & termios.ECHO else "off"
    os.write(2, f"\nECHO_AFTER={echo} EXIT={code}\n".encode())
    os._exit(0)

shown = b""


def read_until(text):
    global shown
    start = read_until.seen
    while text.encode() not in shown[start:]:
        if not select.select([master], [], [], 20)[0]:
            raise TimeoutError(f"never saw {text!r}")
        chunk = os.read(master, 4096)
        if not chunk:
            raise EOFError(f"ended before {text!r}")
        shown += chunk
    read_until.seen = shown.index(text.encode(), start) + len(text)


read_until.seen = 0
problem = ""
try:
    for wait_for, keys in steps:
        read_until(wait_for)
        os.write(master, keys.encode())
    read_until("EXIT=")
    read_until("\n")
except (TimeoutError, EOFError, OSError) as e:
    problem = str(e)
    os.kill(pid, signal.SIGKILL)
os.waitpid(pid, 0)
text = shown.decode(errors="replace")
tail = text.rsplit("ECHO_AFTER=", 1)[-1].split()
print(json.dumps({"problem": problem, "terminal": text,
                  "echo": tail[0] if not problem and tail else "",
                  "exit": tail[1].split("=")[1] if not problem and len(tail) > 1 else ""}))
