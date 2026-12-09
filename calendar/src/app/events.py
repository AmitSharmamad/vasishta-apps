"""One stored event, and the occurrences it stands for.

A stored event is a plain record, so it is kept and compared as JSON:
its own fields; `people`, the emails invited; `replies` by email; and `singles`, what was
changed, cancelled or answered on one repeat alone, by that repeat's original start in UTC.
"""

import json
from dataclasses import dataclass
from datetime import datetime, timedelta
from functools import lru_cache
from typing import Any

from app.errors import Refused
from app.repeats import starts
from app.times import local, shown, skip, stamp, utc, zone

Record = dict[str, Any]
LONGEST = timedelta(hours=24)
WAITING = "waiting"
#: The fields that a change on one repeat may give.
OWN = ("title", "notes", "start", "end", "time_zone", "people", "room")
TIMES = ("start", "end", "time_zone")


@dataclass(frozen=True)
class Occurrence:
    """One time an event takes place, with everything that holds for that time."""

    id: str
    event: str
    key: str | None
    title: str
    notes: str
    start: str
    end: str
    time_zone: str
    start_utc: datetime
    end_utc: datetime
    organiser: str
    people: tuple[tuple[str, str], ...]
    room: str | None
    cancelled: bool

    def clashes(self, other: "Occurrence") -> bool:
        return self.start_utc < other.end_utc and other.start_utc < self.end_utc

    def busy(self, email: str) -> bool:
        """Whether this takes the person's time: theirs, or an invitation not answered no."""
        if self.cancelled:
            return False
        return self.organiser == email or dict(self.people).get(email, "no") != "no"

    def involves(self, email: str) -> bool:
        return self.organiser == email or email in dict(self.people)

    def shown(self) -> Record:
        return {
            "id": self.id,
            "series_id": self.event if self.key else None,
            "title": self.title,
            "notes": self.notes,
            "start": self.start,
            "end": self.end,
            "time_zone": self.time_zone,
            "start_utc": shown(self.start_utc),
            "end_utc": shown(self.end_utc),
            "repeat": None,
            "organiser": self.organiser,
            "people": [{"email": email, "reply": reply} for email, reply in self.people],
            "room": self.room,
            "status": "cancelled" if self.cancelled else "confirmed",
        }


def span(start: str, end: str, time_zone: str) -> tuple[datetime, datetime]:
    """A time as a user gives it, in UTC; refused when it cannot be."""
    where, first, last = zone(time_zone), local(start), local(end)
    for name, at in (("start", first), ("end", last)):
        if skip(at, where):
            message = f"{name} {at.isoformat()} does not exist in {time_zone}: the clocks skip it"
            raise Refused("bad_time", message)
    begins, ends = utc(first, where), utc(last, where)
    if ends <= begins:
        raise Refused("bad_time", "end must be after start")
    if ends - begins > LONGEST:
        raise Refused("bad_time", "an event lasts 24 hours at most")
    return begins, ends


def moved(first: datetime, last: datetime, time_zone: str) -> tuple[datetime, datetime]:
    """A repeat's local times, moved forward when the clocks skip them."""
    where = zone(time_zone)
    jump = skip(first, where)
    if jump:
        return first + jump, last + jump
    return first, last + skip(last, where)


def replies(event: Record, single: Record) -> tuple[tuple[str, str], ...]:
    """Each person invited to this repeat with the reply that holds for it."""
    invited: list[str] = {**event, **single}["people"]
    own = single.get("replies", {})
    return tuple((email, own.get(email, event["replies"].get(email, WAITING))) for email in invited)


def occurrence(event: Record, key: str | None, first: datetime, last: datetime) -> Occurrence:
    single: Record = event["singles"].get(key, {}) if key else {}
    merged: Record = {name: single.get(name, event[name]) for name in OWN}
    if not any(name in single for name in TIMES):
        merged["start"], merged["end"] = first.isoformat(), last.isoformat()
    where = zone(merged["time_zone"])
    return Occurrence(
        id=f"{event['id']}_{key}" if key else event["id"],
        event=event["id"],
        key=key,
        title=merged["title"],
        notes=merged["notes"],
        start=merged["start"],
        end=merged["end"],
        time_zone=merged["time_zone"],
        start_utc=utc(local(merged["start"]), where),
        end_utc=utc(local(merged["end"]), where),
        organiser=event["organiser"],
        people=replies(event, single),
        room=merged["room"],
        cancelled=event["status"] == "cancelled" or single.get("status") == "cancelled",
    )


@lru_cache(maxsize=4096)
def expanded(text: str) -> tuple[Occurrence, ...]:
    event: Record = json.loads(text)
    first, last = local(event["start"]), local(event["end"])
    if event["repeat"] is None:
        return (occurrence(event, None, first, last),)
    found = []
    for at in starts(event["repeat"], first):
        begins, ends = moved(at, at + (last - first), event["time_zone"])
        key = stamp(utc(begins, zone(event["time_zone"])))
        found.append(occurrence(event, key, begins, ends))
    return tuple(found)


def occurrences(event: Record) -> tuple[Occurrence, ...]:
    """Every time the event takes place, cancelled ones included."""
    return expanded(json.dumps(event, sort_keys=True))


def whole(event: Record) -> Record:
    """A series or a single event as the user sees it."""
    if event["repeat"] is None:
        return occurrences(event)[0].shown()
    begins, ends = span(event["start"], event["end"], event["time_zone"])
    return {
        "id": event["id"],
        "series_id": None,
        "title": event["title"],
        "notes": event["notes"],
        "start": event["start"],
        "end": event["end"],
        "time_zone": event["time_zone"],
        "start_utc": shown(begins),
        "end_utc": shown(ends),
        "repeat": event["repeat"],
        "organiser": event["organiser"],
        "people": [{"email": e, "reply": r} for e, r in replies(event, {})],
        "room": event["room"],
        "status": event["status"],
    }
