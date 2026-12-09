"""Deliveries to the addresses that asked for them: tried three times, then given up."""

import asyncio
import json
import threading
import time
import uuid
from dataclasses import dataclass
from typing import Any

import httpx

from app.errors import Refused

#: How long after a failed try the next one comes, in real seconds.
AGAIN_S = (10.0, 60.0)
ANSWER_S = 10.0
TYPES = ("invitation.answered", "event.moved")


@dataclass(frozen=True)
class Delivery:
    id: str
    hook: str
    url: str
    token: str
    type: str
    body: bytes


async def answered(one: Delivery, headers: dict[str, str]) -> int:
    """The status, once the whole answer is in; the machine's own proxy settings play no part."""
    async with (
        asyncio.timeout(ANSWER_S),
        httpx.AsyncClient(timeout=None, trust_env=False) as client,
        client.stream("POST", one.url, content=one.body, headers=headers) as answer,
    ):
        async for _ in answer.aiter_raw():
            pass
        return answer.status_code


class Sender:
    def __init__(self, again: tuple[float, ...] = AGAIN_S) -> None:
        self.again = again
        self.holding = False
        self.held: dict[str, Delivery] = {}
        #: What is on its way; one that is taken out is not tried again.
        self.going: dict[str, Delivery] = {}
        self.last: Delivery | None = None
        self.log: list[dict[str, object]] = []

    def tell(self, hooks: list[dict[str, Any]], kind: str, event: dict[str, Any]) -> None:
        """One delivery to each address that wants this type."""
        for hook in hooks:
            if kind in hook["events"]:
                name = str(uuid.uuid4())
                body = json.dumps({"id": name, "type": kind, "event": event}).encode()
                self.start(Delivery(name, hook["id"], hook["url"], hook["token"], kind, body))

    def start(self, one: Delivery) -> None:
        if self.holding:
            self.held[one.id] = one
            return
        self.last = self.going[one.id] = one
        threading.Thread(target=self.send, args=([one],), daemon=True).start()

    def send(self, going: list[Delivery]) -> None:
        """One after another; a failed one is tried again without holding up the rest."""
        for one in going:
            if one.id in self.going and not self.post(one):
                threading.Thread(target=self.retry, args=(one,), daemon=True).start()

    def retry(self, one: Delivery) -> None:
        for wait in self.again:
            time.sleep(wait)
            if one.id not in self.going or self.post(one):
                return

    def stop(self, hook: str) -> None:
        """A deleted webhook gets nothing more, held or to be tried again."""
        self.held = {name: one for name, one in self.held.items() if one.hook != hook}
        self.going = {name: one for name, one in self.going.items() if one.hook != hook}

    def post(self, one: Delivery) -> bool:
        headers = {
            "Content-Type": "application/json",
            "X-Calendar-Token": one.token,
            "X-Calendar-Event": one.type,
            "X-Calendar-Delivery": one.id,
        }
        log = self.log  # A reset starts a new one, which this delivery is no part of.
        status: int | None = None
        loop = asyncio.new_event_loop()
        try:
            status = loop.run_until_complete(answered(one, headers))
        except Exception:  # Whatever an odd address brings up, it is no 2xx answer.
            status = None
        finally:
            loop.close()  # Unlike asyncio.run, this does not wait for a slow look-up of a name.
        log.append({"id": one.id, "type": one.type, "status": status})
        return status is not None and 200 <= status < 300

    def hold(self) -> None:
        self.holding = True

    def release(self, order: list[str]) -> None:
        """The held deliveries sent one after another, those named first and in that order."""
        unknown = [name for name in order if name not in self.held]
        if unknown:
            raise Refused("not_found", f"no held delivery '{unknown[0]}'")
        going = [self.held[name] for name in dict.fromkeys([*order, *self.held])]
        self.holding, self.held = False, {}
        if going:
            self.last = going[-1]
            self.going |= {one.id: one for one in going}
            threading.Thread(target=self.send, args=(going,), daemon=True).start()

    def repeat(self) -> None:
        self.post(self.latest())

    def false(self) -> None:
        last, name = self.latest(), str(uuid.uuid4())
        body = json.dumps({**json.loads(last.body), "id": name}).encode()
        self.post(Delivery(name, last.hook, last.url, "not-the-token", last.type, body))

    def latest(self) -> Delivery:
        if self.last is None:
            raise Refused("not_found", "nothing has been delivered yet")
        return self.last

    def clear(self) -> None:
        self.holding, self.held, self.going, self.last, self.log = False, {}, {}, None, []
