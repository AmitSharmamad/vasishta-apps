"""Moments, as the app takes and shows them."""

import re
from datetime import UTC, datetime

from app.errors import Refused

#: The one way a time is written: a date, T, hours, minutes and seconds, then Z or an offset.
WRITTEN = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(Z|[+-]\d{2}:\d{2})", re.ASCII)


def moment(text: str) -> datetime:
    """A moment with an offset, in whole seconds, as UTC."""
    try:
        if not WRITTEN.fullmatch(text):
            raise ValueError
        read = datetime.fromisoformat(text)
        offset = read.utcoffset()
        if offset is None or read.microsecond or offset.microseconds:
            raise ValueError
        return read.astimezone(UTC)
    except (ValueError, OverflowError) as error:
        message = f"'{text}' is not a time with an offset; write it like 2027-03-22T08:00:00Z"
        raise Refused("bad_time", message) from error


def shown(at: datetime) -> str:
    return at.replace(tzinfo=None).isoformat() + "Z"
