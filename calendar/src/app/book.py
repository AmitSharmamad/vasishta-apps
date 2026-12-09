"""The calendar's rules: every read and change, whoever makes it.

A change is built on a copy, checked whole, and only then put in place, so a refused one leaves
nothing behind. The numbers in the comments are the rules in RULES.md.
"""

import copy
from collections.abc import Iterator
from datetime import datetime, timedelta
from typing import Any

from app.errors import Refused
from app.events import OWN, TIMES, WAITING, Occurrence, Record, occurrences, span, whole
from app.repeats import DAYS, checked
from app.times import local, moment, shown, zone

PAGE = 50
WIDEST = timedelta(days=92)
FREE_WIDEST = timedelta(days=14)
QUARTER = timedelta(minutes=15)


class Book:
    def __init__(self, user: str, now: datetime, people: list[Record], rooms: list[Record]) -> None:
        self.user = user
        self.now = now
        self.people = {one["email"]: one for one in people}
        self.rooms = {one["id"]: one for one in rooms}
        self.events: dict[str, Record] = {}
        self.requests: dict[str, Record] = {}

    # Finding

    def stored(self, event_id: str) -> tuple[Record, str | None]:
        """The stored event an id stands for, and the repeat's key when it names one."""
        parts = event_id.split("_")
        event = self.events.get("_".join(parts[:2]))
        key = parts[2] if len(parts) == 3 else None
        known = event is not None and (key is None or key in self.keys(event))
        if event is None or not known or len(parts) > 3:
            raise Refused("not_found", f"there is no event '{event_id}'")
        return event, key

    def keys(self, event: Record) -> set[str]:
        return {one.key for one in occurrences(event) if one.key}

    def seen(self, event_id: str, by: str) -> tuple[Record, str | None]:
        """The same, for an event this person organises or is invited to (19)."""
        event, key = self.stored(event_id)
        if not any(one.involves(by) for one in occurrences(event) if key in (None, one.key)):
            raise Refused("not_found", f"there is no event '{event_id}'")
        return event, key

    def view(self, event: Record, key: str | None) -> Record:
        if key is None:
            return whole(event)
        return next(one for one in occurrences(event) if one.key == key).shown()

    def all(self) -> Iterator[Occurrence]:
        for event in self.events.values():
            yield from occurrences(event)

    # Reading

    def get(self, event_id: str) -> Record:
        return self.view(*self.seen(event_id, self.user))

    def listed(self, start: str, end: str, q: str | None, page: int) -> Record:
        begins, ends = self.between(start, end, WIDEST)
        wanted = (q or "").casefold()
        found = [
            one
            for one in self.all()
            if not one.cancelled
            and one.involves(self.user)
            and one.start_utc < ends
            and begins < one.end_utc
            and (wanted in one.title.casefold() or wanted in one.notes.casefold())
        ]
        found.sort(key=lambda one: (one.start_utc, int(one.event.split("_")[1]), one.id))
        first = (page - 1) * PAGE
        return {
            "events": [one.shown() for one in found[first : first + PAGE]],
            "page": page,
            "more": len(found) > first + PAGE,
        }

    def between(self, start: str, end: str, widest: timedelta) -> tuple[datetime, datetime]:
        begins, ends = moment(start, "from"), moment(end, "to")
        if ends <= begins:
            raise Refused("bad_range", "to must be after from")
        if ends - begins > widest:
            raise Refused("bad_range", f"from and to are {widest.days} days apart at most")
        return begins, ends

    def find_people(self, q: str | None) -> list[Record]:
        wanted = (q or "").casefold()
        return [
            one
            for one in self.people.values()
            if wanted in one["name"].casefold() or wanted in one["email"].casefold()
        ]

    # Checking

    def invited(self, emails: list[str], organiser: str) -> list[str]:
        for email in emails:
            if email not in self.people:
                message = f"'{email}' is not someone you can invite; look them up in GET /people"
                raise Refused("unknown_person", message, {"email": email})
        if organiser in emails:
            raise Refused("unknown_person", "the organiser is not invited to their own event")
        if len(set(emails)) != len(emails):
            raise Refused("unknown_person", "a person is invited once")
        return emails

    def check(self, event: Record) -> None:
        """Seats and rooms, for every time the event takes place (15, 16, 17)."""
        self.seated(event["room"], len(event["people"]) + 1)
        mine = [one for one in occurrences(event) if one.room and not one.cancelled]
        for one in mine:
            self.seated(one.room, len(one.people) + 1, f" on {one.id}")
        wanted = {one.room for one in mine}
        taken = [
            one
            for one in self.all()
            if one.event != event["id"] and one.room in wanted and not one.cancelled
        ]
        clashing = [
            one
            for spot, one in enumerate(mine)
            if any(one.room == other.room and one.clashes(other) for other in taken + mine[:spot])
        ]
        if clashing:
            times = [
                {"room": one.room, "start_utc": shown(one.start_utc), "end_utc": shown(one.end_utc)}
                for one in clashing
            ]
            message = "the room is already booked at these times; nothing was saved"
            raise Refused("room_taken", message, {"times": times})

    def seated(self, name: str | None, needed: int, where: str = "") -> None:
        if name is not None and needed > self.rooms[name]["seats"]:
            room = self.rooms[name]
            message = f"{room['name']} has {room['seats']} seats and {needed} are needed{where}"
            raise Refused("room_too_small", message, {"room": name, "needed": needed})

    def check_room(self, room: str | None) -> None:
        if room is not None and room not in self.rooms:
            raise Refused("unknown_room", f"there is no room '{room}'; see GET /rooms")

    # Changing

    def create(self, by: str, given: Record, request_id: str | None = None) -> Record:
        if request_id is not None and request_id in self.requests:
            first = self.requests[request_id]
            if first["given"] != given:
                message = "this request_id was used with another body; use a new one"
                raise Refused("request_id_used", message)
            return self.view(self.events[first["event"]], None)
        span(given["start"], given["end"], given["time_zone"])
        self.check_room(given.get("room"))
        people = self.invited(list(given.get("people") or []), by)
        repeat = given.get("repeat")
        event = {
            "id": f"ev_{self.next()}",
            "title": given["title"],
            "notes": given.get("notes") or "",
            "start": local(given["start"]).isoformat(),
            "end": local(given["end"]).isoformat(),
            "time_zone": given["time_zone"],
            "repeat": checked(repeat, local(given["start"])) if repeat else None,
            "organiser": by,
            "people": people,
            "replies": dict.fromkeys(people, WAITING),
            "room": given.get("room"),
            "status": "confirmed",
            "singles": {},
        }
        self.check(event)
        self.events[event["id"]] = event
        if request_id is not None:
            self.requests[request_id] = {"given": copy.deepcopy(given), "event": event["id"]}
        return self.view(event, None)

    def next(self) -> int:
        return max((int(one.split("_")[1]) for one in self.events), default=0) + 1

    def ours(self, event_id: str, by: str) -> tuple[Record, str | None]:
        """A copy to change, for its organiser, when it is not cancelled (21, 28)."""
        event, key = self.seen(event_id, by)
        if event["organiser"] != by:
            message = f"only {event['organiser']} can change this event; you can reply to it"
            raise Refused("not_organiser", message)
        self.open(event, key)
        return copy.deepcopy(event), key

    def open(self, event: Record, key: str | None) -> None:
        single = event["singles"].get(key, {})
        if event["status"] == "cancelled" or single.get("status") == "cancelled":
            raise Refused("already_cancelled", "this event is cancelled")

    def change(self, by: str, event_id: str, given: Record) -> Record:
        if not given:
            raise Refused("malformed", "name at least one field to change")
        event, key = self.ours(event_id, by)
        if "room" in given:
            self.check_room(given["room"])
        if "people" in given:
            self.invited(given["people"], by)
        given = {
            name: local(value).isoformat() if name in ("start", "end") else value
            for name, value in given.items()
        }
        dropped = self.change_one(event, key, given) if key else self.change_all(event, given)
        self.check(event)
        self.events[event["id"]] = event
        shown_event = self.view(event, key)
        return shown_event if key else {**shown_event, "dropped": dropped}

    def change_one(self, event: Record, key: str, given: Record) -> list[Record]:
        """One repeat alone: what is given is kept as its own (10, 11, 14)."""
        if "repeat" in given:
            raise Refused("bad_repeat", "repeat belongs to the series; change it by series_id")
        now = next(one for one in occurrences(event) if one.key == key).shown()
        now["people"] = [one["email"] for one in now["people"]]
        new = {name: value for name, value in given.items() if value != now[name]}
        single = event["singles"].setdefault(key, {})
        if any(name in new for name in TIMES):
            times: Record = {name: {**now, **given}[name] for name in TIMES}
            span(times["start"], times["end"], times["time_zone"])
            single.update(times)
            single["replies"] = dict.fromkeys({**now, **new}["people"], WAITING)
        single.update({name: new[name] for name in OWN if name in new and name not in TIMES})
        if "people" in new:
            own = single.get("replies", {})
            stay = {one: own[one] for one in new["people"] if one in own and one in now["people"]}
            fresh = {one: WAITING for one in new["people"] if one not in now["people"]}
            single["replies"] = {**stay, **fresh}
        if not single:
            del event["singles"][key]
        return []

    def change_all(self, event: Record, given: Record) -> list[Record]:
        """The whole series or a single event (8, 12, 13, 22, 23)."""
        wanted: Record = {**event, **given}
        repeat = wanted["repeat"]
        if repeat is not None:
            if "repeat" not in given and len(repeat["weekdays"] or []) == 1:
                repeat = {**repeat, "weekdays": None}
            given = {**given, "repeat": checked(repeat, local(wanted["start"]))}
        new = {name: value for name, value in given.items() if value != event[name]}
        event.update(new)
        if "people" in new:
            self.reinvite(event)
        rebuilt = any(name in new for name in (*TIMES, "repeat"))
        if not rebuilt:
            return []
        span(event["start"], event["end"], event["time_zone"])
        lost = [
            {
                "id": f"{event['id']}_{key}",
                "was": "cancelled" if single.get("status") == "cancelled" else "changed",
            }
            for key, single in sorted(event["singles"].items())
            if set(single) - {"replies"}
        ]
        event["singles"] = {}
        if any(name in new for name in TIMES):
            event["replies"] = dict.fromkeys(event["people"], WAITING)
        return lost

    def reinvite(self, event: Record) -> None:
        """Those who stay keep their reply; a repeat with its own list keeps its replies too."""
        people, before = event["people"], event["replies"]
        event["replies"] = {one: before.get(one, WAITING) for one in people}
        for key, single in list(event["singles"].items()):
            own = single.get("replies", {})
            if "people" in single:
                held = {one: before[one] for one in single["people"] if one in before}
                single["replies"] = {**held, **own}
            elif own:
                single["replies"] = {one: own[one] for one in people if one in own}
            if single.get("replies") == {}:
                del single["replies"]
            if not single:
                del event["singles"][key]

    def cancel(self, by: str, event_id: str) -> Record:
        event, key = self.ours(event_id, by)
        if key:
            event["singles"].setdefault(key, {})["status"] = "cancelled"
        else:
            event["status"] = "cancelled"
        self.events[event["id"]] = event
        return self.view(event, key)

    def reply(self, by: str, event_id: str, answer: str) -> Record:
        stored, key = self.seen(event_id, by)
        at = [one for one in occurrences(stored) if one.key == key] if key else []
        invited = by in (dict(at[0].people) if at else stored["people"])
        if not invited:
            raise Refused("not_invited", "only a person invited to this event can reply to it")
        self.open(stored, key)
        event = copy.deepcopy(stored)
        if key:
            event["singles"].setdefault(key, {}).setdefault("replies", {})[by] = answer
        else:
            self.reply_all(event, by, answer)
        self.events[event["id"]] = event
        return self.view(event, key)

    def reply_all(self, event: Record, by: str, answer: str) -> None:
        """The series' reply, and no repeat's own reply left to differ from it (25)."""
        event["replies"][by] = answer
        for key, single in list(event["singles"].items()):
            single.get("replies", {}).pop(by, None)
            if single.get("replies") == {}:
                del single["replies"]
            if not single:
                del event["singles"][key]

    # Free times

    def free(self, given: Record) -> Record:
        """Times when the user and everyone named are free and at work (29 to 33)."""
        begins, ends = self.between(given["from"], given["to"], FREE_WIDEST)
        emails = [self.user, *(one for one in given["people"] if one != self.user)]
        self.invited(emails[1:], self.user)
        length = timedelta(minutes=given["minutes"])
        near = [one for one in self.all() if one.start_utc < ends and begins < one.end_utc]
        busy = [one for one in near if any(one.busy(email) for email in emails)]
        booked = [one for one in near if one.room and not one.cancelled]
        big = [room for room in self.rooms.values() if room["seats"] >= len(emails)]
        found: list[Record] = []
        at = (
            begins
            + (QUARTER - (begins - datetime.min.replace(tzinfo=begins.tzinfo)) % QUARTER) % QUARTER
        )
        while at + length <= ends:
            until = at + length
            free = not any(one.start_utc < until and at < one.end_utc for one in busy)
            if free and all(self.working(email, at, until) for email in emails):
                if len(found) == PAGE:
                    return {"times": found, "more": True}
                taken = {o.room for o in booked if o.start_utc < until and at < o.end_utc}
                rooms = [room["id"] for room in big if room["id"] not in taken]
                found.append({"start_utc": shown(at), "end_utc": shown(until), "rooms": rooms})
            at += QUARTER
        return {"times": found, "more": False}

    def working(self, email: str, at: datetime, until: datetime) -> bool:
        person: dict[str, Any] = self.people[email]
        where = zone(person["time_zone"])
        first, last = at.astimezone(where), until.astimezone(where)
        return (
            first.date() == last.date()
            and DAYS[first.weekday()] in person["working_days"]
            and f"{first:%H:%M}" >= person["works_from"]
            and f"{last:%H:%M}" <= person["works_to"]
        )
