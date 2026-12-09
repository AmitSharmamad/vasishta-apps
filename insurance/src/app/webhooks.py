"""Deliveries to the addresses that asked for them: signed, tried three times, then given up."""

import asyncio
import json
import threading
import time
import uuid
from collections.abc import Callable, Iterable
from concurrent.futures import CancelledError, ThreadPoolExecutor
from dataclasses import dataclass, field
from typing import Any

import httpx
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

from app.book import News
from app.days import shown
from app.errors import Refused
from app.shapes import Webhook

#: How long after a failed try the next one comes, in real seconds.
AGAIN_S = (10.0, 60.0)
#: How long one try may take, from the first byte sent to the last one of the answer.
ANSWER_S = 10.0


def signature(key: Ed25519PrivateKey, seconds: str, body: bytes) -> str:
    return key.sign(seconds.encode() + body).hex()


async def answered(url: str, body: bytes, headers: dict[str, str]) -> int:
    async with (
        asyncio.timeout(ANSWER_S),
        httpx.AsyncClient(timeout=None, trust_env=False) as client,
    ):
        return (await client.post(url, content=body, headers=headers)).status_code


def posted(url: str, body: bytes, headers: dict[str, str]) -> int | None:
    """The status answered, or None; closing the loop does not wait for a slow look-up of a name."""
    loop = asyncio.new_event_loop()
    try:
        return loop.run_until_complete(answered(url, body, headers))
    except Exception:  # Whatever is wrong with an address, it only means no answer.
        return None
    finally:
        loop.close()


def written(name: str, news: News) -> bytes:
    body = {
        "id": name,
        "type": news.type,
        "happened_at": shown(news.at),
        "claim": news.claim.model_dump(mode="json"),
        "document": news.document,
    }
    return json.dumps(body).encode()


@dataclass
class Delivery:
    """`status` is held, sending, delivered or given_up; each try has its time and its answer."""

    id: str
    webhook: str
    url: str
    type: str
    claim: str
    body: bytes
    false: bool = False
    status: str = "sending"
    tries: list[dict[str, float | int | None]] = field(default_factory=list)

    def shown(self) -> dict[str, Any]:
        return {name: value for name, value in vars(self).items() if name != "body"}


class Sender:
    def __init__(
        self, again: tuple[float, ...] = AGAIN_S, clock: Callable[[], float] = time.time
    ) -> None:
        self.again = again
        self.clock = clock
        self.key = Ed25519PrivateKey.generate()
        self.line = ThreadPoolExecutor(max_workers=1)
        self.log: dict[str, Delivery] = {}
        self.holding = False
        self.last: Delivery | None = None

    def clear(self) -> None:
        """A new start with a new line; nothing of before is sent or holds up what comes."""
        self.stop(list(self.log.values()))
        before, self.line = self.line, ThreadPoolExecutor(max_workers=1)
        before.shutdown(wait=False, cancel_futures=True)
        self.log, self.holding, self.last = {}, False, None

    def forget(self, webhook_id: str) -> None:
        """A removed webhook gets nothing more."""
        self.stop([one for one in list(self.log.values()) if one.webhook == webhook_id])

    def stop(self, going: list[Delivery]) -> None:
        for one in going:
            if one.status in ("held", "sending"):
                one.status = "given_up"

    @property
    def public_key(self) -> str:
        return self.key.public_key().public_bytes_raw().hex()

    @property
    def held(self) -> list[str]:
        return [one.id for one in list(self.log.values()) if one.status == "held"]

    def tell(self, hooks: list[Webhook], news: Iterable[News]) -> None:
        """One delivery of each event to each address that wants it, in order."""
        for one in news:
            for hook in hooks:
                if one.type in hook.events:
                    name = str(uuid.uuid4())
                    body = written(name, one)
                    self.start(Delivery(name, hook.id, hook.url, one.type, one.claim.id, body))

    def start(self, one: Delivery) -> None:
        self.log[one.id] = one
        if self.holding:
            one.status = "held"
        else:
            self.send(one)

    def send(self, one: Delivery) -> None:
        one.status = "sending"
        self.last = one
        self.line.submit(self.first, one)

    def first(self, one: Delivery) -> None:
        """The first try, in line; later ones wait apart so that they hold up nobody."""
        if one.status == "sending" and not self.post(one):
            threading.Thread(target=self.later, args=(one,), daemon=True).start()

    def later(self, one: Delivery) -> None:
        for wait in self.again:
            time.sleep(wait)
            if one.status != "sending" or self.post(one):
                return
        self.stop([one])

    def post(self, one: Delivery) -> bool:
        """One try; whether it arrived."""
        seconds = str(int(self.clock()))
        key = Ed25519PrivateKey.generate() if one.false else self.key
        headers = {
            "Content-Type": "application/json",
            "X-Harbour-Event": one.type,
            "X-Harbour-Delivery": one.id,
            "X-Harbour-Time": seconds,
            "X-Harbour-Signature": signature(key, seconds, one.body),
        }
        status = posted(one.url, one.body, headers)
        one.tries.append({"at": int(seconds), "status": status})
        good = status is not None and 200 <= status < 300
        if good:
            one.status = "delivered"
        return good

    def release(self, order: list[str]) -> None:
        """The held deliveries sent, those named first and in that order."""
        held = self.held
        unknown = [name for name in order if name not in held]
        if unknown:
            raise Refused("not_found", f"no held delivery '{unknown[0]}'")
        self.holding = False
        for name in dict.fromkeys([*order, *held]):
            self.send(self.log[name])

    def once(self, one: Delivery) -> bool:
        """One try, in line, so that the first tries go out before it."""
        try:
            return self.line.submit(self.post, one).result()
        except CancelledError as error:
            raise Refused("not_found", "a reset came before this was sent") from error

    def repeat(self) -> None:
        self.once(self.latest())

    def false(self) -> None:
        last = self.latest()
        name = str(uuid.uuid4())
        one = Delivery(name, last.webhook, last.url, last.type, last.claim, last.body, false=True)
        self.log[name] = one
        if not self.once(one):
            self.stop([one])

    def latest(self) -> Delivery:
        if self.last is None:
            raise Refused("not_found", "nothing has been delivered yet")
        return self.last
