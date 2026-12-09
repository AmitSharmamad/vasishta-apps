"""The local starts of a repeating event, in order."""

from collections.abc import Iterator
from datetime import date, datetime, timedelta

from app.errors import Refused

#: The most repeats one event may have.
MOST = 366
DAYS = ("monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday")
Repeat = dict[str, object]


def daily(start: datetime, interval: int) -> Iterator[datetime]:
    at = start
    while True:
        yield at
        at += timedelta(days=interval)


def weekly(start: datetime, interval: int, weekdays: list[int]) -> Iterator[datetime]:
    monday = start - timedelta(days=start.weekday())
    while True:
        for day in weekdays:
            at = monday + timedelta(days=day)
            if at >= start:
                yield at
        monday += timedelta(weeks=interval)


def monthly(start: datetime, interval: int) -> Iterator[datetime]:
    """The same day of each month; a month without that day is passed over."""
    months = start.year * 12 + start.month - 1
    while True:
        year, month = divmod(months, 12)
        try:
            yield start.replace(year=year, month=month + 1)
        except ValueError:
            if year > date.max.year:
                return
        months += interval


def checked(repeat: Repeat, start: datetime) -> Repeat:
    """The repeat in one form, with its weekdays in order; refused when it makes no sense."""
    every, weekdays = repeat["every"], repeat.get("weekdays")
    if every != "week" and weekdays is not None:
        raise Refused("bad_repeat", "weekdays go only with every 'week'")
    if (repeat.get("count") is None) == (repeat.get("until") is None):
        raise Refused("bad_repeat", "a repeat ends by count or by until: give exactly one")
    if every == "week":
        named = weekdays if isinstance(weekdays, list) else [DAYS[start.weekday()]]
        if DAYS[start.weekday()] not in named:
            message = f"weekdays must include the day of start, {DAYS[start.weekday()]}"
            raise Refused("bad_repeat", message)
        weekdays = [day for day in DAYS if day in named]
    until = repeat.get("until")
    if until is not None:
        try:
            last = date.fromisoformat(str(until))
        except ValueError as error:
            raise Refused("bad_repeat", "until is a date, like 2027-06-30") from error
        if last < start.date():
            raise Refused("bad_repeat", "until is before the first start")
        until = last.isoformat()
    return {
        "every": every,
        "interval": repeat.get("interval") or 1,
        "weekdays": weekdays,
        "count": repeat.get("count"),
        "until": until,
    }


def starts(repeat: Repeat, start: datetime) -> list[datetime]:
    """Every local start of a checked repeat; more than the most is refused."""
    interval = int(str(repeat["interval"]))
    if repeat["every"] == "day":
        found = daily(start, interval)
    elif repeat["every"] == "week":
        weekdays = repeat["weekdays"]
        assert isinstance(weekdays, list)
        found = weekly(start, interval, [DAYS.index(day) for day in weekdays])
    else:
        found = monthly(start, interval)
    count = None if repeat["count"] is None else int(str(repeat["count"]))
    last = None if repeat["until"] is None else date.fromisoformat(str(repeat["until"]))
    kept: list[datetime] = []
    for at in found:
        if (count is not None and len(kept) == count) or (last is not None and at.date() > last):
            return kept
        if len(kept) == MOST:
            raise Refused("bad_repeat", f"an event repeats {MOST} times at most")
        kept.append(at)
    return kept
