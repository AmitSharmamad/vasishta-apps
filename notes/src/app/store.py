"""The notes kept in MongoDB: "notes" is for anyone to read, "private" for the app alone."""

import threading
from collections.abc import Callable
from dataclasses import asdict, dataclass, replace
from datetime import UTC, datetime

from pymongo import DeleteOne, MongoClient, ReplaceOne
from pymongo.client_session import ClientSession
from pymongo.collection import Collection

from app.actions import Data, play
from app.book import Book
from app.errors import Refused
from app.pages import Page, Record, Sent, Version
from app.times import moment, shown

Documents = dict[str, dict[str, Record]]
Client = MongoClient[Record]


@dataclass(frozen=True)
class State:
    """Everything that is kept. A change makes a new one and leaves this one as it was."""

    book: Book
    data: Data
    revoked: bool


def connect(address: str) -> Client:
    return MongoClient(address, tz_aware=True, tzinfo=UTC)


def loaded(data: Data) -> Book:
    """A book filled by playing the data through its own rules, each action at its time."""
    book = Book(datetime.min.replace(tzinfo=UTC))
    for one in data.history:
        forward(book, moment(one.at))
        play(book, one.do)
    forward(book, moment(data.now))
    return book


def forward(book: Book, to: datetime) -> None:
    if to < book.now:
        raise Refused("bad_time", f"{shown(to)} is before {shown(book.now)}; time moves forward")
    book.now = to


def documents(state: State) -> Documents:
    """The state as it stands in the database: collection, id, document."""
    book = state.book
    return {
        "pages": {name: asdict(one) for name, one in book.pages.items()},
        "versions": {name: asdict(one) for name, one in book.versions.items()},
        "requests": {name: asdict(one) for name, one in book.requests.items()},
        "kept": {
            "state": {"id": "state", "now": book.now, "revoked": state.revoked},
            "data": {"id": "data", **state.data.model_dump()},
        },
    }


class Store:
    """One lock and one state: each change is in the database whole, or not at all."""

    def __init__(
        self, client: Client, data: Data, notes: str = "notes", private: str = "private"
    ) -> None:
        self.lock = threading.RLock()
        self.client = client
        self.own = data
        self.places: dict[str, Collection[Record]] = {
            "pages": client[notes].pages,
            "versions": client[notes].versions,
            "requests": client[private].requests,
            "kept": client[private].kept,
        }
        self.known: State | None = None
        # An app killed in a change leaves it open, and its documents held for a minute or more.
        client.admin.command("killSessions", [])
        if self.places["kept"].find_one({"_id": "state"}) is None:
            self.save({name: {} for name in self.places}, State(loaded(data), data, False))
        # The app's time as it was last known, which it still is while the database is away.
        self.now = self.state.book.now

    @property
    def state(self) -> State:
        """What is kept, read from the database at the start and after a write that failed."""
        if self.known is None:
            found = {
                name: [{"id": one.pop("_id"), **one} for one in place.find()]
                for name, place in self.places.items()
            }
            kept = {one.pop("id"): one for one in found["kept"]}
            book = Book(
                kept["state"]["now"],
                {
                    one["id"]: Page(**{**one, "links": tuple(one["links"])})
                    for one in found["pages"]
                },
                {one["id"]: Version(**one) for one in found["versions"]},
                {one["id"]: Sent(**one) for one in found["requests"]},
            )
            data = Data.model_validate(kept["data"])
            self.known = State(book, data, kept["state"]["revoked"])
            self.now = book.now
        return self.known

    def save(self, before: Documents, state: State) -> None:
        """Writes what differs, in one transaction. If it fails, the database is asked again."""
        after = documents(state)

        def write(session: ClientSession) -> None:
            for name, place in self.places.items():
                old, new = before[name], after[name]
                acts: list[DeleteOne | ReplaceOne[Record]] = [
                    DeleteOne({"_id": one}) for one in old.keys() - new.keys()
                ]
                for one, document in new.items():
                    if old.get(one) != document:
                        acts.append(ReplaceOne({"_id": one}, unnamed(document), upsert=True))
                if acts:
                    place.bulk_write(acts, session=session)

        self.known = None
        with self.client.start_session() as session:
            session.with_transaction(write)
        self.known = state
        self.now = state.book.now

    def read[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        with self.lock:
            return act(self.state.book)

    def write[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        """The change made on a copy, which is dropped when it is refused, and kept if not."""
        with self.lock:
            state = self.state
            book = state.book.copy()
            answer = act(book)
            self.save(documents(state), replace(state, book=book))
            return answer

    def reset(self, data: Data | None) -> None:
        """The app's own starting data, or other data; a revoked key stays revoked."""
        with self.lock:
            state = self.state
            fresh = data or self.own
            self.save(documents(state), State(loaded(fresh), fresh, state.revoked))

    def accepts(self) -> bool:
        """Whether the key works now."""
        with self.lock:
            return not self.state.revoked

    def revoke(self, revoked: bool) -> None:
        with self.lock:
            state = self.state
            self.save(documents(state), replace(state, revoked=revoked))

    def changes(self) -> list[Record]:
        """Every page, then every version, that differs from the starting data."""
        with self.lock:
            now = self.state
        first = loaded(now.data)
        return [
            *differing("page", first.pages, now.book.pages),
            *differing("version", first.versions, now.book.versions),
        ]


def unnamed(document: Record) -> Record:
    return {name: value for name, value in document.items() if name != "id"}


def differing[Kept: (Page, Version)](
    kind: str, first: dict[str, Kept], now: dict[str, Kept]
) -> list[Record]:
    found = []
    both = {**first, **now}
    for name in sorted(both, key=lambda one: both[one].order):
        before, after = first.get(name), now.get(name)
        if before != after:
            what = "added" if before is None else "deleted" if after is None else "changed"
            sides = {"before": recorded(before), "after": recorded(after)}
            found.append({"kind": kind, "id": name, "change": what, **sides})
    return found


def recorded(one: Page | Version | None) -> Record | None:
    if one is None:
        return None
    return {
        name: shown(value) if isinstance(value, datetime) else value
        for name, value in asdict(one).items()
    }
