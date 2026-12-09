"""The rules worked out a second time, slowly and plainly, to check the app against."""

import copy
from collections.abc import Iterator
from dataclasses import dataclass, field, replace
from datetime import UTC, date, datetime, time, timedelta
from itertools import pairwise
from typing import Any
from zoneinfo import ZoneInfo

SEATS = {"small": 2, "large": 4}
DAYS = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"]
QUARTER = timedelta(minutes=15)


def utc(local: datetime, zone: str) -> datetime:
    """The first of two times in autumn; a skipped time counts on from before the skip."""
    return local.replace(tzinfo=ZoneInfo(zone), fold=0).astimezone(UTC)


def skip(local: datetime, zone: str) -> timedelta:
    """How far a time in the skipped hour moves; nothing for any other time."""
    return utc(local, zone).astimezone(ZoneInfo(zone)).replace(tzinfo=None, fold=0) - local


def written(moment: datetime) -> str:
    return moment.strftime("%Y-%m-%dT%H:%M:%SZ")


def key(moment: datetime) -> str:
    return moment.strftime("%Y%m%dT%H%M%SZ")


@dataclass
class Slot:
    """An event, a series, or one repeat: what it says now and what was changed on it alone."""

    title: str
    notes: str
    start: datetime
    end: datetime
    zone: str
    people: dict[str, str]
    room: str | None
    cancelled: bool = False
    own: set[str] = field(default_factory=set)
    answered: bool = False

    def when(self) -> tuple[datetime, datetime]:
        return utc(self.start, self.zone), utc(self.end, self.zone)

    def invite(self, people: list[str]) -> None:
        self.people = {one: self.people.get(one, "waiting") for one in people}

    def shown(self) -> dict[str, Any]:
        start, end = self.when()
        return {
            "title": self.title,
            "notes": self.notes,
            "start": self.start.isoformat(),
            "end": self.end.isoformat(),
            "time_zone": self.zone,
            "start_utc": written(start),
            "end_utc": written(end),
            "people": self.people,
            "room": self.room,
        }


@dataclass
class Event:
    organiser: str
    whole: Slot
    repeat: dict[str, Any] | None
    #: By original start in UTC; an event that happens once is under "".
    slots: dict[str, Slot] = field(default_factory=dict)


def falls(day: date, first: date, repeat: dict[str, Any]) -> bool:
    """Whether a series that began on `first` has a repeat on this day."""
    every: int = repeat.get("interval", 1)
    if repeat["every"] == "day":
        return (day - first).days % every == 0
    if repeat["every"] == "week":
        weekdays = repeat.get("weekdays") or [DAYS[first.weekday()]]
        mondays = [one - timedelta(days=one.weekday()) for one in (day, first)]
        weeks = (mondays[0] - mondays[1]).days // 7
        return DAYS[day.weekday()] in weekdays and weeks % every == 0
    months = (day.year - first.year) * 12 + day.month - first.month
    return day.day == first.day and months % every == 0


def dates(first: date, repeat: dict[str, Any]) -> Iterator[date]:
    day, found = first, 0
    last = date.fromisoformat(repeat["until"]) if repeat.get("until") else date(2040, 1, 1)
    while day <= last and found < repeat.get("count", 400):
        if falls(day, first, repeat):
            found += 1
            yield day
        day += timedelta(days=1)


def build(event: Event) -> None:
    """The repeats, each a copy of the series at its own time."""
    whole = event.whole
    if event.repeat is None:
        event.slots = {"": copy.deepcopy(whole)}
        return
    event.slots = {}
    for day in dates(whole.start.date(), event.repeat):
        start = datetime.combine(day, whole.start.time())
        end = start + (whole.end - whole.start)
        moved = skip(start, whole.zone)
        start, end = start + moved, end + moved
        end += skip(end, whole.zone)
        slot = replace(whole, start=start, end=end, people=dict(whole.people), own=set())
        slot.answered = False
        event.slots[key(utc(start, whole.zone))] = slot


def time_faults(slot: Slot) -> set[str]:
    start, end = slot.when()
    wrong = not timedelta() < end - start <= timedelta(hours=24)
    skipped = skip(slot.start, slot.zone) or skip(slot.end, slot.zone)
    return {"bad_time"} if wrong or skipped else set()


def repeat_faults(event: Event) -> set[str]:
    if event.repeat is None:
        return set()
    weekdays = event.repeat.get("weekdays")
    if weekdays and DAYS[event.whole.start.weekday()] not in weekdays:
        return {"bad_repeat"}
    count = len(list(dates(event.whole.start.date(), event.repeat)))
    return set() if 1 <= count <= 366 else {"bad_repeat"}


class Model:
    """The calendar as it should be. A call answers with the codes it may be refused with."""

    def __init__(self, people: list[dict[str, Any]]) -> None:
        self.people = {one["email"]: one for one in people}
        self.events: dict[str, Event] = {}

    def booked(self) -> list[tuple[str, datetime, datetime]]:
        return [
            (slot.room, *slot.when())
            for event in self.events.values()
            for slot in event.slots.values()
            if slot.room and not slot.cancelled
        ]

    def room_faults(self, event: Event) -> set[str]:
        faults = set()
        for slot in [event.whole, *event.slots.values()]:
            if slot.room and not slot.cancelled and len(slot.people) + 1 > SEATS[slot.room]:
                faults.add("room_too_small")
        booked = sorted(self.booked())
        for before, after in pairwise(booked):
            if before[0] == after[0] and after[1] < before[2]:
                faults.add("room_taken")
        return faults

    def keep(self, name: str, event: Event, faults: set[str]) -> set[str]:
        """Keeps the event if it breaks nothing, else leaves everything as it was."""
        before = self.events.get(name)
        self.events[name] = event
        faults = faults | self.room_faults(event)
        if faults:
            del self.events[name]
            if before is not None:
                self.events[name] = before
                self.events = dict(sorted(self.events.items(), key=lambda one: int(one[0][3:])))
        return faults

    def create(self, organiser: str, given: dict[str, Any]) -> set[str]:
        whole = Slot(
            title=given["title"],
            notes=given.get("notes", ""),
            start=datetime.fromisoformat(given["start"]),
            end=datetime.fromisoformat(given["end"]),
            zone=given["time_zone"],
            people=dict.fromkeys(given.get("people", []), "waiting"),
            room=given.get("room"),
        )
        event = Event(organiser, whole, given.get("repeat"))
        faults = time_faults(whole) | repeat_faults(event)
        if not faults:
            build(event)
        return self.keep(f"ev_{len(self.events) + 1}", event, faults)

    def find(self, name: str) -> tuple[str, str]:
        """The series' id and the repeat's key, which is empty for the series itself."""
        parts = name.split("_")
        return "_".join(parts[:2]), parts[2] if len(parts) > 2 else ""

    def cancelled(self, name: str) -> bool:
        series, repeat = self.find(name)
        event = self.events[series]
        return event.whole.cancelled or bool(repeat and event.slots[repeat].cancelled)

    def refusals(self, actor: str, name: str) -> set[str]:
        """Why this actor may not change or cancel this."""
        series, _ = self.find(name)
        faults = {"already_cancelled"} if self.cancelled(name) else set()
        if self.events[series].organiser != actor:
            faults |= {"not_organiser", "not_found"}
        return faults

    def change(self, actor: str, name: str, given: dict[str, Any]) -> set[str]:
        if faults := self.refusals(actor, name):
            return faults
        series, repeat = self.find(name)
        event = copy.deepcopy(self.events[series])
        if repeat:
            slot = event.slots[repeat]
            faults = self.alter(slot, given)
            slot.own |= {"time" if one in ("start", "end", "time_zone") else one for one in given}
            return self.keep(series, event, faults)
        faults = self.alter(event.whole, given)
        event.repeat = given.get("repeat", event.repeat)
        if "repeat" not in given and event.repeat and len(event.repeat.get("weekdays") or []) == 1:
            event.repeat = {**event.repeat, "weekdays": None}
        if {"start", "end", "time_zone", "repeat"} & set(given):
            faults |= repeat_faults(event)
            if not faults:
                build(event)
        else:
            for slot in event.slots.values():
                self.alter(slot, {one: given[one] for one in given if one not in slot.own})
        return self.keep(series, event, faults)

    def alter(self, slot: Slot, given: dict[str, Any]) -> set[str]:
        slot.title = given.get("title", slot.title)
        slot.notes = given.get("notes", slot.notes)
        slot.room = given.get("room", slot.room)
        slot.zone = given.get("time_zone", slot.zone)
        if "people" in given:
            slot.invite(given["people"])
        if "start" not in given:
            return set()
        slot.start = datetime.fromisoformat(given["start"])
        slot.end = datetime.fromisoformat(given["end"])
        slot.people = dict.fromkeys(slot.people, "waiting")
        return time_faults(slot)

    def cancel(self, actor: str, name: str) -> set[str]:
        if faults := self.refusals(actor, name):
            return faults
        series, repeat = self.find(name)
        event = self.events[series]
        for slot in [event.slots[repeat]] if repeat else [event.whole, *event.slots.values()]:
            slot.cancelled = True
        return set()

    def reply(self, actor: str, name: str, word: str) -> set[str]:
        series, repeat = self.find(name)
        event = self.events[series]
        target = event.slots[repeat] if repeat else event.whole
        faults = {"already_cancelled"} if self.cancelled(name) else set()
        if actor not in target.people:
            faults |= {"not_invited", "not_found"}
        if faults:
            return faults
        for slot in [target] if repeat else [event.whole, *event.slots.values()]:
            if actor in slot.people:
                slot.people[actor] = word
        target.answered = True
        return set()

    def singles(self, name: str) -> tuple[set[str], set[str]]:
        """The repeats a rebuild must list as dropped, and those it may list: answered alone."""
        slots = self.events[name].slots
        if self.events[name].repeat is None:
            return set(), set()
        must = {f"{name}_{one}" for one, slot in slots.items() if slot.own or slot.cancelled}
        return must, must | {f"{name}_{one}" for one, slot in slots.items() if slot.answered}

    def names(self) -> list[str]:
        """Every id: each event or series, then each repeat."""
        repeats = [
            f"{name}_{one}" for name, event in self.events.items() for one in event.slots if one
        ]
        return [*self.events, *repeats]

    def seen(self, user: str) -> dict[str, dict[str, Any]]:
        """What the user's list shows, by id."""
        found = {}
        for name, event in self.events.items():
            for one, slot in event.slots.items():
                if not slot.cancelled and (user == event.organiser or user in slot.people):
                    shown = {**slot.shown(), "organiser": event.organiser}
                    found[f"{name}_{one}" if one else name] = shown
        return found

    def busy(self, person: str) -> list[tuple[datetime, datetime]]:
        return [
            slot.when()
            for event in self.events.values()
            for slot in event.slots.values()
            if not slot.cancelled
            and (person == event.organiser or slot.people.get(person, "no") != "no")
        ]

    def works(self, person: str, start: datetime, end: datetime) -> bool:
        """Whether a time lies whole within one working day of this person."""
        about = self.people[person]
        zone = ZoneInfo(about["time_zone"])
        local = start.astimezone(zone)
        opens, closes = (
            datetime.combine(local.date(), time.fromisoformat(about[side]), zone).astimezone(UTC)
            for side in ("works_from", "works_to")
        )
        return DAYS[local.weekday()] in about["working_days"] and opens <= start and end <= closes

    def free(
        self, people: set[str], minutes: int, start: datetime, end: datetime
    ) -> list[dict[str, Any]]:
        """Every free time in the range, tried one quarter after another."""
        busy = [one for person in people for one in self.busy(person)]
        booked = self.booked()
        found = []
        while start + timedelta(minutes=minutes) <= end:
            stop = start + timedelta(minutes=minutes)
            if all(self.works(one, start, stop) for one in people) and not any(
                one[0] < stop and start < one[1] for one in busy
            ):
                taken = {room for room, begin, until in booked if begin < stop and start < until}
                rooms = {one for one in SEATS if SEATS[one] >= len(people)} - taken
                times = {"start_utc": written(start), "end_utc": written(stop)}
                found.append({**times, "rooms": rooms})
            start += QUARTER
        return found
