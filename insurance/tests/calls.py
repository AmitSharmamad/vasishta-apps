"""Short ways to file claims, send documents and receive webhooks, used by every test file."""

import time
from collections.abc import Iterator
from contextlib import contextmanager
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, HTTPServer
from threading import Thread
from typing import Any

from conftest import App
from httpx import Response


def body(**changes: object) -> dict[str, Any]:
    """A new claim of 200 euros for Monday 15 March 2027, under a cover that needs a receipt."""
    fields = {
        "policy": "POL-1",
        "cover": "plain",
        "event_date": "2027-03-15",
        "amount_cents": 20000,
        "description": "It broke",
    }
    return {**fields, **changes}


def receipt(cents: int, text: str = "A receipt") -> dict[str, Any]:
    """Another text makes another file: the same one is taken once for each claim."""
    return {"kind": "receipt", "file_name": "receipt.txt", "amount_cents": cents, "text": text}


def paper(kind: str, text: str = "") -> dict[str, Any]:
    """A document of any kind but a receipt."""
    return {"kind": kind, "file_name": f"{kind}.txt", "text": text or f"A {kind}"}


def good(answer: Response) -> dict[str, Any]:
    """The body of an answer that must be a success."""
    assert answer.is_success, answer.text
    found: dict[str, Any] = answer.json()
    return found


def refused(answer: Response, code: str) -> dict[str, Any]:
    """The details of a refusal in the one error shape, with this code."""
    assert answer.is_client_error, f"{answer.status_code} {answer.text}"
    error = answer.json()["error"]
    assert set(error) == {"code", "message", "details"}
    assert error["message"]
    assert error["code"] == code, answer.text
    details: dict[str, Any] = error["details"]
    return details


def file(app: App, *documents: dict[str, Any], **changes: object) -> str:
    """A claim filed with these documents; its id."""
    claim: str = good(app.api.post("/claims", json=body(**changes)))["id"]
    for one in documents:
        good(send(app, claim, one))
    return claim


def send(app: App, claim: str, document: dict[str, Any]) -> Response:
    return app.api.post(f"/claims/{claim}/documents", json=document)


def read(app: App, claim: str) -> dict[str, Any]:
    return good(app.api.get(f"/claims/{claim}"))


@dataclass
class Post:
    headers: dict[str, str]
    body: bytes


@dataclass
class Inbox:
    """A small web server that keeps what it gets and answers with the codes given, then 200."""

    url: str = ""
    posts: list[Post] = field(default_factory=list)
    codes: list[int] = field(default_factory=list)

    def wait(self, count: int) -> list[Post]:
        """The posts, once there are this many; and no more come a little later."""
        until = time.monotonic() + 5
        while len(self.posts) < count and time.monotonic() < until:
            time.sleep(0.01)
        time.sleep(0.3)
        assert len(self.posts) == count
        return self.posts


@contextmanager
def inbox() -> Iterator[Inbox]:
    kept = Inbox()

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self) -> None:
            content = self.rfile.read(int(self.headers["Content-Length"]))
            kept.posts.append(Post(dict(self.headers.items()), content))
            self.send_response(kept.codes.pop(0) if kept.codes else 200)
            self.end_headers()

        def log_message(self, format: str, *args: object) -> None:
            """Nothing on the screen."""

    server = HTTPServer(("127.0.0.1", 0), Handler)
    kept.url = f"http://127.0.0.1:{server.server_port}/events"
    Thread(target=server.serve_forever, daemon=True).start()
    yield kept
    server.shutdown()
    server.server_close()
