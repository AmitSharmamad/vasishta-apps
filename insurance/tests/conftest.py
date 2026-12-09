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
from app.data import Data
from app.signin import SignIn
from app.store import Store
from app.webhooks import Sender

ADDRESS = "http://127.0.0.1:4107"


def cover(name: str, *documents: str, **changes: object) -> dict[str, Any]:
    """A cover of 400 euros a claim, 600 a year, 50 excess and 30 days to file."""
    fields = {
        "id": name,
        "name": name.title(),
        "what": f"The test cover {name}",
        "limit_per_claim_cents": 40000,
        "limit_per_year_cents": 60000,
        "excess_cents": 5000,
        "filing_days": 30,
        "documents": ["receipt", *documents],
    }
    return {**fields, **changes}


#: No claims yet. The date is Monday 22 March 2027, 09:00 in Berlin.
SMALL: dict[str, Any] = {
    "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"},
    "user": "ann@test.example",
    "policies": [
        {
            "id": "POL-1",
            "name": "Things",
            "starts": "2026-03-10",
            "ends": "2028-03-09",
            "covers": [cover("plain"), cover("repair", "repair_report")],
        },
        {
            "id": "POL-2",
            "name": "Ended",
            "starts": "2026-01-01",
            "ends": "2027-03-15",
            "covers": [cover("plain")],
        },
    ],
    "history": [],
    "outcomes": [],
}


class Clock:
    """The real clock's stand-in for webhook signatures, moved by hand."""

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
    path: Path

    def reset(self, **changes: object) -> Response:
        """The small data with these parts replaced, such as history=[...]."""
        return self.controls.post("/reset", json={**copy.deepcopy(SMALL), **changes})

    def to(self, now: str) -> None:
        """The app's time moved to a UTC time, such as 2027-03-25T07:00:00Z."""
        self.controls.put("/time", json={"now": now}).raise_for_status()

    def happen(self, name: str, **given: object) -> Response:
        return self.controls.post("/happen", json={"name": name, **given})

    def changes(self) -> list[dict[str, Any]]:
        found: list[dict[str, Any]] = self.controls.get("/changes").json()["changes"]
        return found


def started(path: Path, clock: Clock) -> tuple[Store, App]:
    """The app on this file; started a second time, it goes on with what is kept there."""
    sender = Sender(again=(0.05, 0.1), clock=clock)
    store = Store(path, Data.model_validate(copy.deepcopy(SMALL)), sender)
    served = api(store, SignIn("ann", "test-password"), ADDRESS)
    signed = TestClient(served)
    signed.auth = ("ann", "test-password")
    return store, App(signed, TestClient(served), TestClient(controls(store)), clock, path)


@pytest.fixture
def app(tmp_path: Path) -> Iterator[App]:
    store, running = started(tmp_path / "insurance.db", Clock())
    yield running
    store.sender.line.shutdown()
    store.file.close()
