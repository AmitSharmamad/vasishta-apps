"""The whole app for each test: the API signed in, the test controls, and clocks moved by hand."""

import copy
import json
import socket
from collections.abc import Iterator
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from threading import Thread
from typing import Any

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient
from httpx import Response

from app.api import api
from app.controls import controls
from app.links import Links
from app.main import server
from app.media import files
from app.shapes import Data
from app.signin import SignIn, challenge
from app.store import Store

HERE = Path(__file__).parent.parent
BACK = "http://127.0.0.1:9/back"
#: What each file of the small library holds: not films, but bytes that a test can compare.
BYTES = {f"{name}.mp4": name.encode() * 50_000 for name in ("one", "two", "three", "four")}
BYTES["talk.m4a"] = bytes(range(256))


def title(number: int, name: str, file: str, **changes: object) -> dict[str, Any]:
    """A title of 100 seconds that came out on 1 March 2027, with two chapters and no captions."""
    made = {
        "id": f"ti_{number}",
        "title": name,
        "channel": "Channel A",
        "kind": "sound" if file.endswith(".m4a") else "film",
        "file": file,
        "description": f"Text {number}.",
        "made_on": "2027-01-01",
        "language": "en",
        "seconds": 100,
        "out_at": "2027-03-01T12:00:00Z",
        "chapters": [{"start": 0, "name": "First"}, {"start": 40, "name": "Second"}],
        "captions": [],
    }
    return {**made, **changes}


def said(*lines: tuple[int, int, str]) -> list[dict[str, Any]]:
    return [{"start": start, "end": end, "text": text} for start, end, text in lines]


#: A small library: a series of three whose last part is coming, a talk, and one that has left.
SMALL: dict[str, Any] = {
    "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"},
    "user": "ann@test.example",
    "series": [{"id": "se_1", "name": "Walks"}],
    "titles": [
        title(
            1,
            "Walk one",
            "one.mp4",
            series="se_1",
            part=1,
            captions=said((5, 10, "Über den Café."), (10, 15, "Then <left> & right.")),
        ),
        title(2, "Walk two", "two.mp4", series="se_1", part=2),
        title(3, "Walk three", "three.mp4", series="se_1", part=3, out_at="2027-04-01T16:00:00Z"),
        title(4, "Old walk", "four.mp4", leaves_at="2027-03-10T12:00:00Z"),
        title(5, "A talk", "talk.m4a", channel="Channel B", leaves_at="2027-03-30T12:00:00Z"),
    ],
    "places": [],
}


class Clock:
    """The real clock's stand-in for sign-in and links, moved by hand."""

    def __init__(self) -> None:
        self.at = 1_000_000.0

    def __call__(self) -> float:
        return self.at


@dataclass
class App:
    """`api` is signed in; `bare` is not; `controls` is the second port."""

    api: TestClient
    bare: TestClient
    controls: TestClient
    clock: Clock
    signin: SignIn
    tokens: dict[str, Any]
    served: FastAPI

    def reset(self, **changes: object) -> None:
        """The small library with these parts replaced, such as places=[...]."""
        data = {**copy.deepcopy(SMALL), **changes}
        self.controls.post("/reset", json=data).raise_for_status()

    def happen(self, name: str, **given: object) -> Response:
        return self.controls.post("/happen", json={"name": name, **given})

    def time(self, now: str) -> Response:
        return self.controls.put("/time", json={"now": now})

    def changes(self) -> list[dict[str, Any]]:
        found: list[dict[str, Any]] = self.controls.get("/changes").json()["changes"]
        return found

    def link(self, title_id: str, **query: int) -> dict[str, Any]:
        answer = self.api.get(f"/titles/{title_id}/link", params=query)
        found: dict[str, Any] = answer.raise_for_status().json()
        return found

    def play(self, title_id: str, **headers: str) -> Response:
        """The title's file by a fresh link; `if_range` stands for the header If-Range."""
        named = {name.replace("_", "-"): value for name, value in headers.items()}
        return self.bare.get(self.link(title_id)["media_url"], headers=named)


def code_of(answer: Response) -> tuple[int, str]:
    """The status and code of a refusal, which must have the one error form."""
    assert set(answer.json()) == {"error"}, answer.text
    error = answer.json()["error"]
    assert set(error) == {"code", "message", "details"}
    return answer.status_code, error["code"]


def signed_in(bare: TestClient) -> dict[str, Any]:
    verifier = "v" * 50
    query = {
        "response_type": "code",
        "client_id": "test-client",
        "redirect_uri": BACK,
        "state": "s1",
        "code_challenge": challenge(verifier),
        "code_challenge_method": "S256",
    }
    sent = bare.get("/oauth/authorize", params=query, follow_redirects=False)
    code = sent.headers["location"].split("code=")[1].split("&")[0]
    form = {
        "grant_type": "authorization_code",
        "client_id": "test-client",
        "client_secret": "test-secret",
        "code": code,
        "redirect_uri": BACK,
        "code_verifier": verifier,
    }
    tokens: dict[str, Any] = bare.post("/oauth/token", data=form).raise_for_status().json()
    return tokens


@contextmanager
def started(kept: Path, media: Path, data: dict[str, Any], address: str) -> Iterator[App]:
    """The app over this file, folder and data; the same file again is a restart."""
    clock = Clock()
    found = files(media)
    store = Store(kept, Data.model_validate(data), found.keys())
    signin = SignIn("test-client", "test-secret", clock)
    served = api(store, signin, Links("test-key", address, clock), found)
    bare = TestClient(served)
    tokens = signed_in(bare)
    signed = TestClient(served, headers={"Authorization": f"Bearer {tokens['access_token']}"})
    second = TestClient(controls(store, signin))
    try:
        yield App(signed, bare, second, clock, signin, tokens, served)
    finally:
        store.file.close()


@pytest.fixture
def media(tmp_path: Path) -> Path:
    folder = tmp_path / "media"
    folder.mkdir()
    for name, body in BYTES.items():
        (folder / name).write_bytes(body)
    return folder


@pytest.fixture
def app(tmp_path: Path, media: Path) -> Iterator[App]:
    address = "http://127.0.0.1:4113"
    with started(tmp_path / "kept.db", media, copy.deepcopy(SMALL), address) as one:
        yield one


@pytest.fixture
def real(tmp_path: Path) -> Iterator[App]:
    """The app with its own starting data and films, answering on a free port of this machine."""
    with socket.socket() as free:
        free.bind(("127.0.0.1", 0))
        port = free.getsockname()[1]
    data = json.loads((HERE / "data/lantern.json").read_bytes())
    address = f"http://127.0.0.1:{port}"
    with started(tmp_path / "kept.db", HERE / "media", data, address) as one:
        running = server(one.served, "127.0.0.1", port)
        thread = Thread(target=running.run)
        thread.start()
        while not running.started:
            thread.join(0.01)
            assert thread.is_alive()
        yield one
        running.should_exit = True
        thread.join()
