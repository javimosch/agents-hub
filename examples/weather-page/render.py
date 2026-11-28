#!/usr/bin/env python3
"""Turns an Open-Meteo forecast (stdin) into the page's data (stdout).

  render.py <place name>

The same forecast at the same moment gives the same bytes. Anything unexpected
is refused: the page then keeps the last good data and says how old it is.
"""
import datetime as dt
import json
import re
import sys

DAYS = 5
MAX_AGE = dt.timedelta(hours=3)
CURRENT = {"temperature_2m": "°C", "apparent_temperature": "°C", "precipitation": "mm",
           "wind_speed_10m": "km/h", "wind_gusts_10m": "km/h", "weather_code": "wmo code"}
DAILY = {"weather_code": "wmo code", "temperature_2m_max": "°C", "temperature_2m_min": "°C",
         "precipitation_sum": "mm", "precipitation_probability_max": "%",
         "wind_gusts_10m_max": "km/h", "snowfall_sum": "cm"}
CODES = {0: "Clear sky", 1: "Mainly clear", 2: "Partly cloudy", 3: "Overcast", 45: "Fog",
         48: "Freezing fog", 51: "Light drizzle", 53: "Drizzle", 55: "Heavy drizzle",
         56: "Light freezing drizzle", 57: "Freezing drizzle", 61: "Light rain", 63: "Rain",
         65: "Heavy rain", 66: "Light freezing rain", 67: "Freezing rain", 71: "Light snow",
         73: "Snow", 75: "Heavy snow", 77: "Snow grains", 80: "Light showers", 81: "Showers",
         82: "Violent showers", 85: "Snow showers", 86: "Heavy snow showers",
         95: "Thunderstorm", 96: "Thunderstorm with hail", 99: "Thunderstorm with heavy hail"}


class BadForecast(Exception):
    pass


def describe(code):
    return CODES.get(code, f"Weather code {code}")


def number(value, name):
    if type(value) not in (int, float):
        raise BadForecast(f"{name} is not a number: {value!r}")
    return value


def advice(d):
    rules = [
        (d["code"] in (56, 57, 66, 67), "Freezing drizzle or rain: ice is possible"),
        (d["min"] <= 0, f"Frost: down to {d['min']} °C"),
        (d["snow_cm"] > 0, f"Snow: {d['snow_cm']} cm"),
        (d["rain_chance"] >= 60, f"Rain or snow likely ({d['rain_chance']} %)"),
        (d["gust"] >= 50, f"Wind: gusts up to {d['gust']} km/h"),
        (d["max"] >= 30, f"Heat: up to {d['max']} °C"),
        (d["code"] in (45, 48), "Fog"),
    ]
    return [text for applies, text in rules if applies]


def build(forecast, now, place):
    try:
        for part, units in (("current", CURRENT), ("daily", DAILY)):
            for name, unit in units.items():
                if forecast[part + "_units"][name] != unit:
                    raise BadForecast(f"{name} is not in {unit}")
        current, daily = forecast["current"], forecast["daily"]
        offset = dt.timedelta(seconds=forecast["utc_offset_seconds"])
        read_at = dt.datetime.fromisoformat(current["time"]).replace(tzinfo=dt.timezone.utc) - offset
        if abs(now - read_at) > MAX_AGE:
            raise BadForecast(f"the current reading is from {current['time']}")
        today = (now + offset).date().isoformat()
        dates = daily["time"]
        if len(dates) != DAYS or dates[0] != today:
            raise BadForecast(f"expected {DAYS} days from {today}, got {dates}")
        days = []
        for i, date in enumerate(dates):
            values = {name: number(daily[name][i], name) for name in DAILY}
            sun = [daily[name][i] for name in ("sunrise", "sunset")]
            if not all(isinstance(s, str) and re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d", s) for s in sun):
                raise BadForecast(f"unexpected sunrise or sunset: {sun}")
            d = {"date": dt.date.fromisoformat(date).isoformat(),
                 "code": values["weather_code"], "sky": describe(values["weather_code"]),
                 "max": values["temperature_2m_max"], "min": values["temperature_2m_min"],
                 "rain_mm": values["precipitation_sum"],
                 "rain_chance": values["precipitation_probability_max"],
                 "gust": values["wind_gusts_10m_max"], "snow_cm": values["snowfall_sum"],
                 "sunrise": sun[0][11:], "sunset": sun[1][11:]}
            days.append(d)
        now_values = {name: number(current[name], name) for name in CURRENT}
    except (KeyError, IndexError, TypeError, ValueError) as e:
        raise BadForecast(f"unexpected forecast: {e!r} {str(forecast)[:150]}") from e
    return {"place": place,
            "updated_utc": now.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "read_local": current["time"].replace("T", " "),
            "now": {"sky": describe(now_values["weather_code"]),
                    "temp": now_values["temperature_2m"],
                    "feels": now_values["apparent_temperature"],
                    "rain_mm": now_values["precipitation"],
                    "wind": now_values["wind_speed_10m"],
                    "gust": now_values["wind_gusts_10m"]},
            "advice": advice(days[0]),
            "days": days}


def encode(data):
    text = json.dumps(data, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    # hart writes this, unescaped, inside a <script> tag and into {{...}} slots.
    if "<" in text or "{{" in text:
        raise BadForecast("the data holds markup")
    return text


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: render.py <place name>")
    try:
        print(encode(build(json.load(sys.stdin), dt.datetime.now(dt.timezone.utc), sys.argv[1])))
    except (BadForecast, ValueError) as e:
        sys.exit(f"refused: {e}")
