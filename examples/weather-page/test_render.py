import datetime as dt
import unittest

import render
from fake_forecast import forecast

NOW = dt.datetime(2030, 3, 5, 11, 0, tzinfo=dt.timezone.utc)


def build(f=None, now=NOW, place="Somewhere"):
    return render.build(forecast(NOW) if f is None else f, now, place)


def changed(path, value):
    f = forecast(NOW)
    node = f
    *parents, last = path.split(".")
    for p in parents:
        node = node[p]
    node[int(last) if isinstance(node, list) else last] = value
    return f


def day(**values):
    """The first day's advice with the given daily values, otherwise calm."""
    calm = dict(weather_code=0, temperature_2m_max=18, temperature_2m_min=8, precipitation_sum=0,
                precipitation_probability_max=0, wind_gusts_10m_max=10, snowfall_sum=0)
    calm.update(values)
    f = forecast(NOW)
    for name, value in calm.items():
        f["daily"][name][0] = value
    return build(f)["advice"]


class Build(unittest.TestCase):
    def test_the_same_forecast_and_time_give_the_same_bytes(self):
        self.assertEqual(render.encode(build()), render.encode(build()))

    def test_the_values_are_the_forecasts_own(self):
        d, f = build(), forecast(NOW)
        self.assertEqual(d["place"], "Somewhere")
        self.assertEqual(d["now"]["temp"], f["current"]["temperature_2m"])
        self.assertEqual([x["max"] for x in d["days"]], f["daily"]["temperature_2m_max"])
        self.assertEqual(d["updated_utc"], "2030-03-05T11:00:00Z")

    def test_a_weather_code_is_named(self):
        self.assertEqual((render.describe(0), render.describe(73)), ("Clear sky", "Snow"))

    def test_a_calm_day_has_no_advice(self):
        self.assertEqual(day(), [])

    def test_each_rule_fires_at_its_threshold_and_not_below(self):
        for word, name, on, off in [("Frost", "temperature_2m_min", 0, 0.1),
                                    ("Snow:", "snowfall_sum", 0.1, 0),
                                    ("likely", "precipitation_probability_max", 60, 59),
                                    ("Wind", "wind_gusts_10m_max", 50, 49.9),
                                    ("Heat", "temperature_2m_max", 30, 29.9),
                                    ("Fog", "weather_code", 45, 3),
                                    ("Freezing", "weather_code", 66, 61)]:
            with self.subTest(word):
                self.assertTrue(any(word in a for a in day(**{name: on})), day(**{name: on}))
                self.assertFalse(any(word in a for a in day(**{name: off})), day(**{name: off}))


class Refusals(unittest.TestCase):
    """A page that is wrong is worse than one that is a day old."""

    def refused(self, *args, **kwargs):
        with self.assertRaises(render.BadForecast):
            build(*args, **kwargs)

    def test_a_stale_reading(self):
        self.refused(now=NOW + dt.timedelta(minutes=181))
        build(now=NOW + dt.timedelta(minutes=179))

    def test_a_forecast_that_does_not_start_today(self):
        self.refused(changed("daily.time.0", "2000-01-01"))

    def test_another_unit(self):
        self.refused(changed("current_units.temperature_2m", "°F"))
        self.refused(changed("daily_units.wind_gusts_10m_max", "mp/h"))

    def test_a_missing_or_non_numeric_value(self):
        self.refused(changed("current.temperature_2m", None))
        self.refused(changed("daily.snowfall_sum.2", "0"))
        broken = forecast(NOW)
        del broken["daily"]["sunset"]
        self.refused(broken)

    def test_too_few_days(self):
        self.refused(forecast(NOW, days=2))

    def test_an_error_body(self):
        self.refused({"error": True, "reason": "rate limited"})

    def test_markup_that_could_leave_the_script_tag_it_is_put_in(self):
        self.refused(changed("daily.sunrise.0", "</script><script>x"))
        with self.assertRaises(render.BadForecast):
            render.encode(build(place="</script>"))


if __name__ == "__main__":
    unittest.main()
