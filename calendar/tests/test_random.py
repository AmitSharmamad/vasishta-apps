"""Random calls by the user and by others, and after each one the six things that must hold."""

import copy
from datetime import UTC, date, datetime, time, timedelta
from itertools import pairwise
from typing import Any

from calls import ANN, BEN, CARA, DEV, good, listed, read, refused, replies, seed
from conftest import SMALL, App
from httpx import Response
from hypothesis import HealthCheck, Phase, given, note, settings
from hypothesis import strategies as st
from model import DAYS, SEATS, Event, Model, Slot, build

EVERYONE = [ANN, BEN, CARA, DEV]
ZONES = ["Europe/Berlin", "Europe/Berlin", "Europe/Berlin", "America/New_York", "Asia/Kolkata"]
#: Two days before each clock change in Berlin.
BASES = [date(2027, 3, 26), date(2027, 10, 29)]
HALVES = [0, 1, 2, 3, 3, 3, 4, 5, 5, 6, 18, 19, 20, 22, 27, 30]


class Run:
    """One random calendar: the app, the model beside it, and the data the app started from."""

    def __init__(self, app: App, data: st.DataObject) -> None:
        self.app = app
        self.data = data
        self.base = self.pick(BASES)
        self.model = Model(SMALL["people"])
        self.count = 0
        events = []
        for _ in range(self.data.draw(st.integers(1, 4))):
            organiser = self.pick([BEN, BEN, CARA, ANN])
            event = self.event(organiser)
            if not self.model.create(organiser, event):
                events.append(seed(organiser, event))
        note(f"starting data: {events}")
        app.reset(events=events)
        self.start = copy.deepcopy(self.model.events)

    def pick[T](self, options: list[T]) -> T:
        return self.data.draw(st.sampled_from(options))

    def chance(self, one_in: int) -> bool:
        return self.data.draw(st.integers(1, one_in)) == 1

    def title(self) -> str:
        self.count += 1
        return f"Title {self.count}"

    def times(self) -> dict[str, str]:
        day = self.base + timedelta(days=self.data.draw(st.integers(0, 4)))
        start = datetime.combine(day, time()) + timedelta(minutes=30 * self.pick(HALVES))
        end = start + timedelta(minutes=self.pick([30, 45, 60, 90, 120, 240, 1440]))
        if self.chance(25):
            end = start
        return {"start": start.isoformat(), "end": end.isoformat()}

    def repeat(self, start: str) -> dict[str, Any]:
        every = self.pick(["day", "day", "week", "month"])
        made: dict[str, Any] = {"every": every, "interval": self.data.draw(st.integers(1, 2))}
        if every == "week":
            first = DAYS[date.fromisoformat(start.partition("T")[0]).weekday()]
            made["weekdays"] = sorted({first, self.pick(DAYS)} - {self.pick(DAYS)}) or [first]
        if self.chance(2):
            made["count"] = self.data.draw(st.integers(1, 5 if every != "month" else 2))
        else:
            days = self.data.draw(st.integers(0, 14))
            made["until"] = (self.base + timedelta(days=days)).isoformat()
        return made

    def invited(self, organiser: str) -> list[str]:
        others = [one for one in EVERYONE if one != organiser]
        return self.data.draw(st.lists(st.sampled_from(others), unique=True, max_size=3))

    def event(self, organiser: str) -> dict[str, Any]:
        times = self.times()
        made: dict[str, Any] = {"title": self.title(), **times, "time_zone": self.pick(ZONES)}
        made["people"] = self.invited(organiser)
        made["room"] = self.pick([None, "small", "large", "large"])
        if self.chance(2):
            made["repeat"] = self.repeat(times["start"])
        return made | self.night() if self.chance(5) else made

    def night(self) -> dict[str, Any]:
        """Four nights over the clock change, beginning or ending in the hour it touches."""
        start = datetime.combine(self.base, time(self.pick([1, 2]), 30))
        end = start + timedelta(minutes=self.pick([30, 45, 60, 1440]))
        times = {"start": start.isoformat(), "end": end.isoformat()}
        return {**times, "time_zone": "Europe/Berlin", "repeat": {"every": "day", "count": 4}}

    def target(self) -> str:
        """Any id, more often one the user organises, and a whole series as often as a repeat."""
        series = list(self.model.events)
        mine = [one for one in series if self.organiser(one) == ANN]
        name = self.pick(mine if mine and not self.chance(4) else series)
        repeats = [one for one in self.model.names() if one.startswith(f"{name}_")]
        return self.pick(repeats) if repeats and self.chance(2) else name

    def asked(self, person: str) -> str:
        """An id to answer: never a series whose list names the person while no repeat does.

        RULES.md does not say whether that person is invited.
        """
        name = self.pick([*self.model.events, *self.model.names()])
        slots = self.model.events[self.model.find(name)[0]].slots
        everywhere_off = all(person not in slot.people for slot in slots.values())
        if name in self.model.events and everywhere_off and person in self.slot(name).people:
            return next(one for one in self.model.names() if one.startswith(f"{name}_"))
        return name

    def organiser(self, name: str) -> str:
        return self.model.events[self.model.find(name)[0]].organiser

    def slot(self, name: str) -> Slot:
        series, repeat = self.model.find(name)
        event = self.model.events[series]
        return event.slots[repeat] if repeat else event.whole

    def changes(self, name: str) -> dict[str, Any]:
        """Some new values, none of them what the event already says."""
        now = self.slot(name)
        given: dict[str, Any] = {}
        kind = self.pick(["title", "notes", "people", "room", "time", "time", "repeat", "mixed"])
        if kind in ("title", "mixed"):
            given["title"] = self.title()
        if kind == "notes":
            given["notes"] = self.title()
        people = self.invited(self.organiser(name))
        if kind in ("people", "mixed") and set(people) != set(now.people):
            given["people"] = people
        room = self.pick([None, "small", "large"])
        if kind in ("room", "mixed") and room != now.room:
            given["room"] = room
        if kind in ("time", "repeat"):
            given |= self.moved(now)
        if kind == "repeat" and "_" not in name.removeprefix("ev_"):
            given["repeat"] = None if self.chance(4) else self.repeat(given["start"])
        return given or {"title": self.title()}

    def moved(self, now: Slot) -> dict[str, str]:
        times = self.times()
        if times["start"] == now.start.isoformat() and times["end"] == now.end.isoformat():
            times["end"] = (now.end + timedelta(minutes=5)).isoformat()
        return times

    def step(self) -> None:
        act = self.pick(["create", "change", "change", "change", "cancel", "reply", "outside"])
        before = self.app.changes()
        if act == "create" or not self.model.events:
            sent, faults = self.create()
        elif act == "change":
            sent, faults = self.change()
        elif act == "cancel":
            name = self.target()
            sent = self.app.api.post(f"/events/{name}/cancel")
            faults = self.model.cancel(ANN, name)
        elif act == "reply":
            name, word = self.asked(ANN), self.pick(["yes", "no", "maybe"])
            sent = self.app.api.post(f"/events/{name}/reply", json={"reply": word})
            faults = self.model.reply(ANN, name, word)
        else:
            sent, faults = self.outside()
        note(f"{sent.request.method} {sent.request.url.path} {sent.request.content.decode()}")
        if faults:
            refused(sent, *faults)
            assert self.app.changes() == before
        else:
            good(sent)

    def create(self) -> tuple[Response, set[str]]:
        made = self.event(ANN)
        return self.app.api.post("/events", json=made), self.model.create(ANN, made)

    def change(self) -> tuple[Response, set[str]]:
        name = self.target()
        fields = self.changes(name)
        rebuilt = "start" in fields and name in self.model.events
        must, may = self.model.singles(name) if rebuilt else (set(), set())
        sent = self.app.api.patch(f"/events/{name}", json=fields)
        faults = self.model.change(ANN, name, fields)
        if not faults:
            dropped = {one["id"] for one in good(sent)["dropped"]}
            assert must <= dropped <= may
        return sent, faults

    def outside(self) -> tuple[Response, set[str]]:
        others = [one for one in self.model.names() if self.organiser(one) != ANN]
        kind = self.pick(["answer", "answer", "move", "book_room"])
        if kind == "move" and others:
            name = self.pick(others)
            times = self.moved(self.slot(name))
            sent = self.app.happen("move", event=name, **times)
            return sent, self.model.change(self.organiser(name), name, times)
        if kind == "answer":
            person = self.pick([BEN, CARA, DEV])
            name, word = self.asked(person), self.pick(["yes", "no", "maybe"])
            sent = self.app.happen("answer", event=name, person=person, reply=word)
            return sent, self.model.reply(person, name, word)
        person = self.pick([BEN, CARA, DEV])
        made = {"title": self.title(), **self.times(), "time_zone": self.pick(ZONES)}
        made["room"] = self.pick(list(SEATS))
        sent = self.app.happen("book_room", person=person, **made)
        return sent, self.model.create(person, made)

    def check(self) -> None:
        self.check_list()
        self.check_stored()
        self.check_free()

    def check_list(self) -> None:
        """What must always hold, 3: and every other field the user can see."""
        first, last = self.base - timedelta(days=5), self.base + timedelta(days=86)
        seen = listed(self.app, first.isoformat(), last.isoformat())
        assert [one["start_utc"] for one in seen] == sorted(one["start_utc"] for one in seen)
        expected = self.model.seen(ANN)
        assert len(seen) == len(expected)
        for one in seen:
            wanted = expected[one["id"]]
            found = {**one, "people": replies(one)}
            assert {name: found[name] for name in wanted} == wanted
        for name, event in self.model.events.items():
            if event.organiser == ANN:
                whole = read(self.app, name)
                assert (whole["title"], whole["room"]) == (event.whole.title, event.whole.room)
                assert replies(whole) == event.whole.people
                assert (whole["status"] == "cancelled") == event.whole.cancelled

    def check_stored(self) -> None:
        """What must always hold, 1, 2 and 6, over every event, those of others too."""
        now = copy.deepcopy(self.start)
        for one in self.app.changes():
            now[one["id"]] = stored(one["after"])
        booked = []
        for name, event in self.model.events.items():
            for repeat, slot in event.slots.items():
                found = now[name].slots[repeat]
                assert found.cancelled == slot.cancelled
                if not slot.cancelled:
                    assert found.shown() == slot.shown()
                if found.room and not found.cancelled:
                    assert len(found.people) + 1 <= SEATS[found.room]
                    booked.append((found.room, *found.when()))
        assert set(now) == set(self.model.events)
        booked.sort()
        for before, after in pairwise(booked):
            assert before[0] != after[0] or before[2] <= after[1]

    def check_free(self) -> None:
        """What must always hold, 5: and no free time is missing, and the rooms are right."""
        people = self.data.draw(st.lists(st.sampled_from([BEN, CARA, DEV]), unique=True))
        minutes = self.pick([15, 30, 50, 60, 120])
        day = self.base + timedelta(days=self.data.draw(st.integers(0, 4)))
        start = datetime.combine(day, time(), UTC)
        end = start + timedelta(days=self.data.draw(st.integers(1, 2)))
        asked = {"people": people, "minutes": minutes}
        asked |= {"from": start.isoformat(), "to": end.isoformat()}
        found = good(self.app.api.post("/free-times", json=asked))
        wanted = self.model.free({ANN, *people}, minutes, start, end)
        times = [{**one, "rooms": set(one["rooms"])} for one in found["times"]]
        assert times == wanted[:50]
        assert found["more"] == (len(wanted) > 50)


def stored(after: dict[str, Any]) -> Event:
    """An event of `GET /changes` with its repeats built and its single changes laid over them."""
    people = {one: after["replies"].get(one, "waiting") for one in after["people"]}
    start, end = datetime.fromisoformat(after["start"]), datetime.fromisoformat(after["end"])
    zone, cancelled = after["time_zone"], after["status"] == "cancelled"
    whole = Slot(after["title"], after["notes"], start, end, zone, people, after["room"], cancelled)
    repeat = after["repeat"] and {name: one for name, one in after["repeat"].items() if one}
    event = Event(after["organiser"], whole, repeat)
    build(event)
    for name, single in after["singles"].items():
        slot = event.slots[name]
        slot.title = single.get("title", slot.title)
        slot.notes = single.get("notes", slot.notes)
        slot.room = single.get("room", slot.room)
        slot.zone = single.get("time_zone", slot.zone)
        slot.start = datetime.fromisoformat(single.get("start", slot.start.isoformat()))
        slot.end = datetime.fromisoformat(single.get("end", slot.end.isoformat()))
        given = {**slot.people, **single.get("replies", {})}
        names = single.get("people", list(slot.people))
        slot.people = {one: given.get(one, "waiting") for one in names}
        slot.cancelled = slot.cancelled or single.get("status") == "cancelled"
    return event


@settings(
    max_examples=100,
    deadline=None,
    derandomize=True,
    phases=[Phase.generate],
    database=None,
    suppress_health_check=[HealthCheck.function_scoped_fixture, HealthCheck.too_slow],
)
@given(data=st.data())
def test_what_must_always_hold_holds_after_every_action(app: App, data: st.DataObject) -> None:
    """What must always hold, 1 to 6; with rules 1 to 5, 7 to 33 and 35 on the way."""
    run = Run(app, data)
    run.check()
    for _ in range(data.draw(st.integers(5, 25))):
        run.step()
        run.check()
