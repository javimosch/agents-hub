"""A made-up forecast in Open-Meteo's shape, dated now. Used by the tests and
by the stand-in service, so neither needs the network."""
import datetime as dt

OFFSET = 3600


def forecast(now=None, days=5):
    now = now or dt.datetime.now(dt.timezone.utc)
    local = now + dt.timedelta(seconds=OFFSET)
    dates = [(local.date() + dt.timedelta(days=i)).isoformat() for i in range(days)]

    def each(*values):
        return list(values)[:days]

    return {
        "utc_offset_seconds": OFFSET,
        "current_units": {"temperature_2m": "°C", "apparent_temperature": "°C", "precipitation": "mm",
                          "wind_speed_10m": "km/h", "wind_gusts_10m": "km/h", "weather_code": "wmo code"},
        "current": {"time": local.strftime("%Y-%m-%dT%H:%M"), "temperature_2m": 11.5,
                    "apparent_temperature": 9.0, "precipitation": 0.2, "wind_speed_10m": 14.0,
                    "wind_gusts_10m": 31.0, "weather_code": 3},
        "daily_units": {"weather_code": "wmo code", "temperature_2m_max": "°C", "temperature_2m_min": "°C",
                        "precipitation_sum": "mm", "precipitation_probability_max": "%",
                        "wind_gusts_10m_max": "km/h", "snowfall_sum": "cm"},
        "daily": {"time": dates,
                  "weather_code": each(3, 61, 45, 0, 71),
                  "temperature_2m_max": each(13.0, 12.0, 9.5, 14.0, 3.0),
                  "temperature_2m_min": each(6.0, 7.5, 4.0, 5.0, -2.0),
                  "precipitation_sum": each(0.4, 6.1, 0.0, 0.0, 2.0),
                  "precipitation_probability_max": each(35, 90, 10, 0, 70),
                  "wind_gusts_10m_max": each(34.0, 62.0, 12.0, 20.0, 25.0),
                  "snowfall_sum": each(0.0, 0.0, 0.0, 0.0, 1.4),
                  "sunrise": [d + "T07:30" for d in dates],
                  "sunset": [d + "T17:30" for d in dates]},
    }
