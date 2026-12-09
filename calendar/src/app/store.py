"""The calendar kept in one SQLite file: the starting data, and everything as it stands now."""

import copy
import json
import sqlite3
import threading
from collections.abc import Callable
from datetime import datetime
from pathlib import Path
from typing import Any

from app.book import Book
from app.errors import Refused
from app.events import Record
from app.times import local, shown, stamp, utc, zone

TABLE = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)"
WRITE = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body"
State = dict[str, Any]


def loaded(data: Record) -> Book:
    """A book filled through its own rules, so data that breaks one is refused."""
    now = utc(local(data["now"]["local"]), zone(data["now"]["time_zone"]))
    book = Book(data["user"], now, data["people"], data["rooms"])
    for person in data["people"]:
        zone(person["time_zone"])
    if len(book.people) < len(data["people"]) or len(book.rooms) < len(data["rooms"]):
        raise Refused("malformed", "two people share an email, or two rooms an id")
    for email in (data["user"], *(one["organiser"] for one in data["events"])):
        if email not in book.people:
            raise Refused("unknown_person", f"'{email}' is not among the people of the data")
    for one in data["events"]:
        made = book.create(one["organiser"], one["event"])
        for email, answer in one.get("replies", {}).items():
            book.reply(email, made["id"], answer)
        for single in one.get("singles", []):
            alter(book, one["organiser"], made["id"], single)
        if one.get("cancelled"):
            book.cancel(one["organiser"], made["id"])
    return book


def alter(book: Book, organiser: str, event_id: str, single: Record) -> None:
    """What the data says of one repeat, named by its local start."""
    event = book.events[event_id]
    key = stamp(utc(local(single["repeat"]), zone(event["time_zone"])))
    repeat = f"{event_id}_{key}"
    if "change" in single:
        book.change(organiser, repeat, single["change"])
    for email, answer in single.get("replies", {}).items():
        book.reply(email, repeat, answer)
    if single.get("cancelled"):
        book.cancel(organiser, repeat)


class Store:
    """One lock, one book and one file: each change is saved whole or not at all."""

    def __init__(self, path: Path, data: Record) -> None:
        self.lock = threading.RLock()
        self.file = sqlite3.connect(path, check_same_thread=False)
        self.file.execute(TABLE)
        self.own = self.data = data
        rows = dict(self.file.execute("SELECT name, body FROM kept").fetchall())
        self.webhooks: dict[str, Record] = {}
        if "state" in rows:
            self.data, self.first = json.loads(rows["data"]), json.loads(rows["first"])
            self.put(json.loads(rows["state"]))
        else:
            self.reset(None)

    def reset(self, data: Record | None) -> None:
        """Starts again from the data given, or from the app's own."""
        with self.lock:
            fresh = data if data is not None else self.own
            book = loaded(fresh)
            self.data, self.book, self.webhooks = fresh, book, {}
            self.first = self.state()
            self.save({"data": self.data, "first": self.first, "state": self.first})

    def state(self) -> State:
        return copy.deepcopy(
            {
                "now": shown(self.book.now),
                "events": self.book.events,
                "webhooks": self.webhooks,
                "requests": self.book.requests,
            }
        )

    def put(self, state: State) -> None:
        now = datetime.fromisoformat(state["now"])
        self.book = Book(self.data["user"], now, self.data["people"], self.data["rooms"])
        self.book.events, self.book.requests = state["events"], state["requests"]
        self.webhooks = state["webhooks"]

    def save(self, rows: State) -> None:
        with self.file:
            self.file.executemany(WRITE, [(name, json.dumps(body)) for name, body in rows.items()])

    def read[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        with self.lock:
            return act(self.book)

    def write[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        """The change made and saved; on any failure the calendar stands as it was."""
        with self.lock:
            before = self.state()
            try:
                answer = act(self.book)
                self.save({"state": self.state()})
            except BaseException:
                self.put(before)
                raise
            return answer

    def forward(self, to: datetime) -> None:
        with self.lock:
            if to < self.book.now:
                raise Refused("bad_time", "the calendar's time only moves forward")
            self.book.now = to
            self.save({"state": self.state()})

    def changes(self) -> list[Record]:
        """Every event and webhook that differs from the start; a webhook's token is left out."""
        with self.lock:
            now = self.state()
        found = []
        for kind in ("events", "webhooks"):
            for name in sorted(self.first[kind].keys() | now[kind].keys()):
                before, after = self.first[kind].get(name), now[kind].get(name)
                if before != after:
                    what = "added" if before is None else "deleted" if after is None else "changed"
                    found.append(
                        {
                            "kind": kind.removesuffix("s"),
                            "id": name,
                            "change": what,
                            "before": without(before),
                            "after": without(after),
                        }
                    )
        return found


def without(record: Record | None) -> Record | None:
    return record and {name: value for name, value in record.items() if name != "token"}
