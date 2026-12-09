"""Moments in UTC, days, and time zones, read from text; a bad one is a ValueError."""

from datetime import UTC, date, datetime
from zoneinfo import ZoneInfo, available_timezones

ZONES = frozenset(available_timezones())
#: The first and last year a time may be in: far enough from the edges to count from.
YEARS = (1971, 2998)


def zone(name: str) -> ZoneInfo:
    if name not in ZONES:
        message = f"'{name}' is not a time zone; give a name like Europe/Berlin"
        raise ValueError(message)
    return ZoneInfo(name)


def read(text: object) -> datetime:
    """A time as written."""
    try:
        return datetime.fromisoformat(str(text))
    except ValueError as error:
        message = "this is not a time; write it like 2027-03-25T10:00:00"
        raise ValueError(message) from error


def utc(at: datetime) -> datetime:
    """The same moment in UTC, where its limits are checked: what is kept is read again as UTC."""
    message = f"give a time in whole seconds, in the years {YEARS[0]} to {YEARS[1]} in UTC"
    try:
        there = at.astimezone(UTC)
    except OverflowError as error:
        raise ValueError(message) from error
    if there.microsecond or not YEARS[0] <= there.year <= YEARS[1]:
        raise ValueError(message)
    return there


def moment(text: object) -> datetime:
    """A moment with an offset, as UTC."""
    at = read(text)
    if at.tzinfo is None:
        message = "this time needs an offset, like 2027-03-25T10:00:00+01:00"
        raise ValueError(message)
    return utc(at)


def local(text: object) -> datetime:
    at = read(text)
    if at.tzinfo is not None:
        message = "this is a local time; write it with no offset, like 2027-03-25T10:00:00"
        raise ValueError(message)
    return at


def day(text: object) -> date:
    """A day in this one form; Python alone also reads 20270325 and 2027-W12-4."""
    message = "this is not a day; write it like 2027-03-25"
    try:
        found = date.fromisoformat(str(text))
    except ValueError as error:
        raise ValueError(message) from error
    if found.isoformat() != str(text):
        raise ValueError(message)
    return found


def shown(at: datetime) -> str:
    """UTC, as the test controls show it."""
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")
