"""Local times and UTC: the hour skipped in spring, and the hour that happens twice in autumn."""

from datetime import UTC, datetime, timedelta
from zoneinfo import ZoneInfo, available_timezones

from app.errors import Refused

ZONES = frozenset(available_timezones())
#: The first and last year a time may be in: far enough from the edges to count from.
YEARS = (1971, 2998)


def zone(name: str) -> ZoneInfo:
    if name not in ZONES:
        raise Refused("bad_time", f"'{name}' is not a time zone; give a name like 'Europe/Berlin'")
    return ZoneInfo(name)


def local(text: str) -> datetime:
    """A local time as written, with no offset, to the minute."""
    try:
        read = datetime.fromisoformat(text)
    except ValueError as error:
        message = f"'{text}' is not a time; write it like 2027-03-25T10:00:00"
        raise Refused("bad_time", message) from error
    if read.tzinfo is not None or "T" not in text:
        message = f"'{text}' must be a local date and time with no offset; the zone is time_zone"
        raise Refused("bad_time", message)
    if read.second or read.microsecond:
        raise Refused("bad_time", f"'{text}' must be a whole minute")
    if not YEARS[0] <= read.year <= YEARS[1]:
        raise Refused("bad_time", f"'{text}' must be in the years {YEARS[0]} to {YEARS[1]}")
    return read


def moment(text: str, name: str) -> datetime:
    """A moment with an offset, as UTC."""
    try:
        read = datetime.fromisoformat(text)
    except ValueError as error:
        message = (
            f"{name} is not a time; write it like 2027-03-25T00:00:00+01:00, "
            "and in a web address write + as %2B"
        )
        raise Refused("bad_range", message) from error
    if read.tzinfo is None:
        raise Refused("bad_range", f"{name} needs an offset, like 2027-03-25T00:00:00+01:00")
    if not YEARS[0] <= read.year <= YEARS[1]:
        raise Refused("bad_range", f"{name} must be in the years {YEARS[0]} to {YEARS[1]}")
    return read.astimezone(UTC)


def utc(at: datetime, where: ZoneInfo) -> datetime:
    """The local time in UTC; a time that happens twice is the first of the two."""
    return at.replace(tzinfo=where, fold=0).astimezone(UTC)


def skip(at: datetime, where: ZoneInfo) -> timedelta:
    """How far the clocks jump over this local time; nothing for a time that exists."""
    back = utc(at, where).astimezone(where).replace(tzinfo=None)
    return back - at


def stamp(at: datetime) -> str:
    """UTC as it stands in an id: 20270325T090000Z."""
    return at.strftime("%Y%m%dT%H%M%SZ")


def shown(at: datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")
