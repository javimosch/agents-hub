# Security

`ahub` is an early project and has not had an independent security audit.

## Reporting a vulnerability

Please report it privately through GitHub: **Security → Report a
vulnerability** on this repository. Do not open a public issue for it.

## Known gaps

These are known and not yet fixed. See [Limits](README.md#limits).

- Allow lists are not a sandbox. Arguments are limited to the operator's
  patterns, but a permitted command with no jail rule runs with the user's
  rights. It is not handed `ahub`'s environment, yet it can read what the user
  can, including the profile that holds the token and provider key. Jails
  (through `cell`) are opt-in, share the host's kernel, and do not cover `http`,
  `ask` or `script` steps or other agent tools.
- Self-updates are unsigned and are not checked for being newer.
