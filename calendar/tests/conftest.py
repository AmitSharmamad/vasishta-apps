"""The whole app in memory for each test: the API signed in, the test controls, and its parts."""

import copy
from collections.abc import Iterator
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import pytest
from fastapi.testclient import TestClient
from httpx import Response

from app.api import api
from app.controls import controls
from app.signin import SignIn, challenge
from app.store import Store
from app.webhooks import Sender

ADDRESS = "http://127.0.0.1:4101"
BACK = "http://127.0.0.1:9/back"
WEEK = ["monday", "tuesday", "wednesday", "thursday", "friday"]


def person(name: str, time_zone: str, works_from: str, works_to: str) -> dict[str, Any]:
    return {
        "name": name.title(),
        "email": f"{name}@test.example",
        "role": "Tester",
        "time_zone": time_zone,
        "working_days": WEEK,
        "works_from": works_from,
        "works_to": works_to,
    }


#: A small calendar with no events. The user is ann; the date is Monday 22 March 2027.
SMALL: dict[str, Any] = {
    "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"},
    "user": "ann@test.example",
    "people": [
        person("ann", "Europe/Berlin", "09:00", "17:00"),
        person("ben", "Europe/Berlin", "09:00", "17:00"),
        person("cara", "America/New_York", "09:00", "17:00"),
        person("dev", "Asia/Kolkata", "10:00", "18:30"),
    ],
    "rooms": [
        {"id": "small", "name": "Small", "seats": 2},
        {"id": "large", "name": "Large", "seats": 4},
    ],
    "events": [],
}


class Clock:
    """The real clock's stand-in for sign-in, moved by hand."""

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

    def reset(self, **changes: object) -> None:
        """The small calendar with these parts replaced, such as events=[...]."""
        data = {**copy.deepcopy(SMALL), **changes}
        self.controls.post("/reset", json=data).raise_for_status()

    def happen(self, name: str, **given: object) -> Response:
        return self.controls.post("/happen", json={"name": name, **given})

    def changes(self) -> list[dict[str, Any]]:
        found: list[dict[str, Any]] = self.controls.get("/changes").json()["changes"]
        return found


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


@pytest.fixture
def app(tmp_path: Path) -> Iterator[App]:
    clock = Clock()
    store = Store(tmp_path / "calendar.db", copy.deepcopy(SMALL))
    signin = SignIn("test-client", "test-secret", clock)
    sender = Sender(again=(0.05, 0.1))
    served = api(store, signin, sender, ADDRESS)
    bare = TestClient(served)
    tokens = signed_in(bare)
    signed = TestClient(served, headers={"Authorization": f"Bearer {tokens['access_token']}"})
    second = TestClient(controls(store, signin, sender))
    yield App(signed, bare, second, clock, signin, tokens)
    store.file.close()
