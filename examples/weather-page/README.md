# A weather page, on a schedule, with no model

When the path is known, use a flow. This one fetches a forecast, formats it,
publishes it and reads it back, and `llm_calls` stays 0.

    timer -> flow: GET forecast -> render.py -> POST data -> GET it back -> same?

- **Deterministic.** The same forecast at the same moment gives the same page
  data. Advice such as frost or wind comes from fixed rules in `render.py`.
- **Refuses rather than guesses.** A stale reading, another unit, a missing
  value or the wrong days fail the run, and the page keeps the last good data.
- **Checks its own delivery.** It succeeds only if the host serves what was sent.
- **Keys stay in the profile.** The flow names them; they are not in its runs.

## Try it

```sh
bash examples/weather-page/run.sh
cd examples/weather-page && python3 -B -m unittest test_render
```

`run.sh` uses a stand-in for the forecast and the page host, so it needs no
network. It leaves two demo secrets in the profile, `EXAMPLE_ONLY_WRITE` and
`EXAMPLE_ONLY_READ`, because `ahub` cannot remove a secret yet. Finished runs
stay as history.

## With real services

This is written for [Open-Meteo](https://open-meteo.com/) (no key; its free API
is for non-commercial use; credit it) and [hart](https://hart.intrane.fr/).

**1. Publish the template once**, then only its data changes. Make the page
**private** if it shows where you are, with a long password:

```sh
hart publish examples/weather-page/page.html --owner <you> --artifact weather \
  --visibility private --read-key <password>
```

In hart, keeping no history is `keep=1` (`0` keeps every version):

```sh
curl -X POST -H "x-hart-owner-key: <owner key>" \
  "https://hart.intrane.fr/v1/retain?id=<you>/weather&keep=1"
```

Data updates make no versions. `page.html` builds the page with `textContent`, and
`render.py` refuses markup, because hart does not escape the data it injects.

**2. Allow what the flow reaches:**

```sh
ahub config set --allow-host api.open-meteo.com --allow-host hart.intrane.fr \
  --allow-cmd "python3 -B /path/to/render.py"
ahub config set --secret PAGE_WRITE_KEY=<owner key> --secret PAGE_READ_KEY=<password> \
  --secret-host 'PAGE_WRITE_KEY hart.intrane.fr' --secret-host 'PAGE_READ_KEY hart.intrane.fr'
ahub flow create --file examples/weather-page/flow.json
```

`--secret` is on the command line while it runs, where `ps` and shell history
can see it. On a shared machine, edit the `0600` profile instead.

**3. Put the run in a script**, `weather.sh`, with your coordinates:

```sh
#!/bin/sh
FIELDS="current=temperature_2m,apparent_temperature,precipitation,weather_code,wind_speed_10m,wind_gusts_10m"
DAILY="daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,precipitation_probability_max,wind_gusts_10m_max,snowfall_sum,sunrise,sunset"
exec ahub flow run example-weather \
  --input forecast_url="https://api.open-meteo.com/v1/forecast?latitude=<lat>&longitude=<lon>&timezone=auto&forecast_days=5&$FIELDS&$DAILY" \
  --input update_url="https://hart.intrane.fr/v1/data?id=<you>/weather" \
  --input served_url="https://hart.intrane.fr/a/<you>/weather/data.json" \
  --input render=/path/to/render.py --input place="<place name>"
```

## On a timer

With user systemd, in `~/.config/systemd/user/`:

```ini
# weather.service
[Unit]
Description=Update the weather page
StartLimitIntervalSec=3h
StartLimitBurst=4

[Service]
Type=oneshot
ExecStart=/path/to/weather.sh
Restart=on-failure
RestartSec=10min
```

```ini
# weather.timer
[Unit]
Description=Every day at noon

[Timer]
OnCalendar=*-*-* 12:00:00
Persistent=true

[Install]
WantedBy=timers.target
```

```sh
systemctl --user daemon-reload && systemctl --user enable --now weather.timer
# a manual run, through the same service as the timer
systemctl --user reset-failed weather.service; systemctl --user restart weather.service
```

`Persistent=true` catches up a run missed while the machine was off or asleep,
and the retries cover a network that is not up yet. **systemd counts manual
starts against the start limit**, so the fifth in three hours is refused unless
`reset-failed` clears the count first.

`ahub` and `python3` must be on the service's `PATH`, or named in full.

## Limits

- Nothing sends an alert. The page warns when its data is over 26 hours old, and
  a failed unit shows in `systemctl --user --failed`.
- One forecast source, not cross-checked.
- A permitted command cannot hold a path with spaces.

## What has been tried

`run.sh` and the unit tests run in the repo's live suite. On 2026-11-28 an
earlier, private version of this job ran against the real Open-Meteo and hart:
manual runs through systemd completed with no model call, the data matched a
fresh forecast, and a broken forecast left the page unchanged. **A timed run, a
catch-up and a systemd retry have not been seen yet**, and the real-service
steps above have not been followed word for word.
