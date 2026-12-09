"""The insurer's data kept in one SQLite file: the starting data, and everything as it is now."""

import json
import sqlite3
import threading
from collections.abc import Callable
from datetime import datetime
from pathlib import Path
from typing import Any
from zoneinfo import ZoneInfo

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

from app.book import Book
from app.data import Data, loaded
from app.days import moment, shown
from app.errors import Refused
from app.records import Claim
from app.shapes import NewWebhook, Webhook
from app.webhooks import Sender

TABLE = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)"
WRITE = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body"
State = dict[str, Any]


class Store:
    """One lock, one book and one file: each change is saved whole or not at all."""

    def __init__(self, path: Path, data: Data, sender: Sender) -> None:
        self.lock = threading.RLock()
        self.file = sqlite3.connect(path, check_same_thread=False)
        self.file.execute(TABLE)
        self.sender = sender
        self.start = self.data = data
        self.webhooks: dict[str, Webhook] = {}
        self.webhook_count = 0
        rows = {
            name: json.loads(body)
            for name, body in self.file.execute("SELECT name, body FROM kept")
        }
        if "key" not in rows:
            rows["key"] = Ed25519PrivateKey.generate().private_bytes_raw().hex()
            self.save({"key": rows["key"]})
        sender.key = Ed25519PrivateKey.from_private_bytes(bytes.fromhex(rows["key"]))
        if "state" in rows:
            self.data, self.first = Data.model_validate(rows["data"]), rows["first"]
            self.put(rows["state"])
        else:
            self.reset(None)

    def reset(self, data: Data | None) -> None:
        """The data given, or else the app's own starting data."""
        with self.lock:
            fresh = data or self.start
            book = loaded(fresh)
            self.data, self.book, self.webhooks, self.webhook_count = fresh, book, {}, 0
            self.first = self.state()
            kept = fresh.model_dump(mode="json")
            self.save({"data": kept, "first": self.first, "state": self.first})
            self.sender.clear()

    def state(self) -> State:
        return {
            "now": shown(self.book.now),
            "claim": {name: one.model_dump(mode="json") for name, one in self.book.claims.items()},
            "webhook": {name: one.model_dump() for name, one in self.webhooks.items()},
            "webhook_count": self.webhook_count,
        }

    def put(self, state: State) -> None:
        where = ZoneInfo(self.data.now.time_zone)
        claims = [Claim.model_validate(one) for one in state["claim"].values()]
        now = moment(state["now"])
        self.book = Book(self.data.user, where, now, self.data.policies, claims)
        self.webhooks = {
            name: Webhook.model_validate(one) for name, one in state["webhook"].items()
        }
        self.webhook_count = state["webhook_count"]

    def save(self, rows: State) -> None:
        with self.file:
            self.file.executemany(WRITE, [(name, json.dumps(body)) for name, body in rows.items()])

    def read[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        with self.lock:
            return act(self.book)

    def write[Answer](self, act: Callable[[Book], Answer]) -> Answer:
        """The change made, saved and told; on any failure everything stands as it was."""
        with self.lock:
            before = self.state()
            try:
                answer = act(self.book)
                self.save({"state": self.state()})
            except BaseException:
                self.put(before)
                raise
            news, self.book.news = self.book.news, []
            self.sender.tell(list(self.webhooks.values()), news)
            return answer

    def forward(self, to: datetime) -> None:
        self.write(lambda book: book.forward(to))

    def add_webhook(self, new: NewWebhook) -> Webhook:
        def add(book: Book) -> Webhook:
            self.webhook_count += 1
            hook = Webhook(id=f"wh_{self.webhook_count}", url=new.url, events=new.events)
            self.webhooks[hook.id] = hook
            return hook

        return self.write(add)

    def remove_webhook(self, webhook_id: str) -> None:
        def remove(book: Book) -> None:
            if self.webhooks.pop(webhook_id, None) is None:
                raise Refused("not_found", f"there is no webhook '{webhook_id}'")

        with self.lock:
            self.write(remove)
            self.sender.forget(webhook_id)

    def hold(self, release: list[str] | None) -> State:
        """Holds deliveries, or sends the held ones; under the lock, so that none slips past."""
        with self.lock:
            if release is None:
                self.sender.holding = True
            else:
                self.sender.release(release)
            return {"held": self.sender.held}

    def deliveries(self) -> State:
        with self.lock:
            sent = [one.shown() for one in list(self.sender.log.values())]
            return {"deliveries": sent, "held": self.sender.held}

    def changes(self) -> list[State]:
        """Every claim and webhook that differs from the start, without the request ids."""
        with self.lock:
            now = self.state()
            first = self.first
        found = []
        for kind in ("claim", "webhook"):
            for name in sorted(first[kind].keys() | now[kind].keys()):
                before, after = first[kind].get(name), now[kind].get(name)
                if before != after:
                    what = "added" if before is None else "deleted" if after is None else "changed"
                    found.append(
                        {
                            "kind": kind,
                            "id": name,
                            "change": what,
                            "before": without(before),
                            "after": without(after),
                        }
                    )
        return found


def without(record: State | None) -> State | None:
    return record and {name: value for name, value in record.items() if name != "request_id"}
