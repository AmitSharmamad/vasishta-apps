"""Days and times: working days, insurance years, and the moment a day's step happens."""

from datetime import UTC, date, datetime, time, timedelta
from zoneinfo import ZoneInfo

from app.errors import Refused

ONE = timedelta(days=1)
SATURDAY = 5
#: Month and day of the holidays that stay put.
FIXED = {(1, 1), (5, 1), (12, 25), (12, 26)}


def easter(year: int) -> date:
    """Easter Sunday: the first Sunday after the spring full moon of the church's tables."""
    century = year // 100
    moon = (19 * (year % 19) + century - century // 4 - (8 * century + 13) // 25 + 15) % 30
    moon -= (moon // 28) * (1 - (29 // (moon + 1)) * ((21 - year % 19) // 11))
    full = date(year, 3, 21) + moon * ONE
    return full + (6 - full.weekday() or 7) * ONE


def working(day: date) -> bool:
    sunday = easter(day.year)
    moving = (sunday - 2 * ONE, sunday + ONE)
    return day.weekday() < SATURDAY and (day.month, day.day) not in FIXED and day not in moving


def working_days_after(day: date, count: int) -> date:
    """The day itself never counts."""
    while count:
        day += ONE
        count -= working(day)
    return day


def years(starts: date, ends: date) -> list[tuple[date, date]]:
    """The insurance years of a policy, each with its first and last day."""
    found = []
    while starts <= ends:
        following = starts.replace(year=starts.year + 1)
        found.append((starts, min(following - ONE, ends)))
        starts = following
    return found


def at(day: date, hour: int, where: ZoneInfo) -> datetime:
    return datetime.combine(day, time(hour), where).astimezone(UTC)


def moment(text: str) -> datetime:
    """A moment with an offset, to the second, as UTC."""
    try:
        read = datetime.fromisoformat(text)
        utc = read.astimezone(UTC)
        utc + ONE  # It can be a day later in Berlin, and that day must exist too.
    except (ValueError, OverflowError) as error:
        message = f"'{text}' is not a time; write it like 2027-03-22T08:00:00Z"
        raise Refused("bad_time", message) from error
    if read.tzinfo is None or read.microsecond:
        raise Refused("bad_time", f"'{text}' needs an offset and whole seconds")
    return utc


def shown(when: datetime) -> str:
    return when.strftime("%Y-%m-%dT%H:%M:%SZ")
