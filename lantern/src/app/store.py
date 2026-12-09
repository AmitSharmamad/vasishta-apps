"""The library kept in one SQLite file: the starting data, and everything that can change."""

import sqlite3
import threading
from collections.abc import Callable, Collection
from datetime import datetime
from pathlib import Path

from pydantic import BaseModel

from app.book import Book, Record, number
from app.shapes import Data, Moment, Place, Title

TABLE = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)"
WRITE = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body"


class Dates(BaseModel):
    """What can change of a title."""

    id: str
    title: str
    out_at: Moment
    leaves_at: Moment | None


class State(BaseModel):
    now: Moment
    titles: dict[str, Dates]
    places: dict[str, Place]


def dates(one: Title) -> Dates:
    return Dates.model_construct(
        id=one.id, title=one.title, out_at=one.out_at, leaves_at=one.leaves_at
    )


def state(book: Book) -> State:
    titles = {name: dates(one) for name, one in book.titles.items()}
    return State.model_construct(now=book.now, titles=titles, places=dict(book.places))


def put(book: Book, kept: State) -> None:
    book.now, book.places = kept.now, dict(kept.places)
    for name, one in kept.titles.items():
        book.titles[name].out_at, book.titles[name].leaves_at = one.out_at, one.leaves_at


class Store:
    """One lock, one book and one file: each change is saved whole or not at all."""

    def __init__(self, path: Path, data: Data, files: Collection[str]) -> None:
        self.lock = threading.RLock()
        self.file = sqlite3.connect(path, check_same_thread=False)
        self.file.execute(TABLE)
        self.own, self.files = data, files
        rows = dict(self.file.execute("SELECT name, body FROM kept").fetchall())
        if rows:
            self.book = Book(Data.model_validate_json(rows["data"]), files)
            self.first = state(self.book)
            put(self.book, State.model_validate_json(rows["state"]))
        else:
            self.reset(None)

    def reset(self, data: Data | None) -> None:
        """Starts again from the data given, or from the app's own."""
        with self.lock:
            fresh = data or self.own
            book = Book(fresh, self.files)
            first = state(book)
            self.save({"data": fresh, "state": first})
            self.book, self.first = book, first

    def save(self, rows: dict[str, BaseModel]) -> None:
        with self.file:
            self.file.executemany(
                WRITE, [(name, body.model_dump_json()) for name, body in rows.items()]
            )

    def read[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        with self.lock:
            return act(self.book)

    def write[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        """The change made and saved; on any failure the library stands as it was."""
        with self.lock:
            before = state(self.book)
            try:
                answer = act(self.book)
                self.save({"state": state(self.book)})
            except BaseException:
                put(self.book, before)
                raise
            return answer

    def now(self) -> datetime:
        return self.read(lambda book: book.now)

    def changes(self) -> list[Record]:
        """Every title and place that differs from the start, each kind by the number in the id."""
        with self.lock:
            first, now = self.first.model_dump(), state(self.book).model_dump()
        found = []
        for kind in ("titles", "places"):
            for name in sorted(first[kind].keys() | now[kind].keys(), key=number):
                before, after = first[kind].get(name), now[kind].get(name)
                if before != after:
                    found.append(
                        {
                            "kind": kind.removesuffix("s"),
                            "id": name,
                            "change": "added" if before is None else "changed",
                            "before": before,
                            "after": after,
                        }
                    )
        return found
