"""The whole app for each test: the API with its key, the test controls, and the database.

The database must be up: `docker compose up -d --wait db` in the app's folder. The tests use
databases of their own in it, so the app's data is never touched.
"""

from collections.abc import Iterator
from dataclasses import dataclass
from typing import Any

import pytest
from fastapi.testclient import TestClient
from httpx import QueryParams, Response
from pymongo.database import Database

from app.actions import Data
from app.api import api
from app.controls import controls
from app.store import Client, Store, connect

ADDRESS = "http://127.0.0.1:4109"
SERVER = "127.0.0.1:4309"
ROOT = f"mongodb://root:notes-root-password@{SERVER}/admin?directConnection=true"
READER = f"mongodb://reader:notes-reader-password@{SERVER}/notes?directConnection=true"
NOTES, PRIVATE = "test_notes", "test_private"
KEY = "test-key"
NOW = "2027-03-22T08:00:00Z"


@dataclass
class App:
    """`api` has the key; `bare` has not; `controls` is the second port; `notes` the database."""

    api: TestClient
    bare: TestClient
    controls: TestClient
    notes: Database[dict[str, Any]]
    client: Client

    def reset(self, *history: dict[str, Any]) -> None:
        """These actions as the starting data, as `past` in calls.py writes them."""
        data = {"now": NOW, "history": list(history)}
        self.controls.post("/reset", json=data).raise_for_status()

    def time(self, now: str) -> Response:
        return self.controls.put("/time", json={"now": now})

    def happen(self, name: str, **given: object) -> Response:
        return self.controls.post("/happen", json={"name": name, **given})

    def changes(self) -> list[dict[str, Any]]:
        found: list[dict[str, Any]] = self.controls.get("/changes").json()["changes"]
        return found

    def restarted(self) -> "App":
        """The app started again on the same database."""
        return started(self.client)


def started(client: Client) -> App:
    store = Store(client, Data(now=NOW, history=[]), NOTES, PRIVATE)
    served = api(store, KEY, ADDRESS)
    signed = TestClient(served)
    signed.params = QueryParams(key=KEY)
    return App(signed, TestClient(served), TestClient(controls(store)), client[NOTES], client)


@pytest.fixture(scope="session")
def client() -> Iterator[Client]:
    with connect(ROOT) as found:
        yield found
        for name in (NOTES, PRIVATE):
            found.drop_database(name)


@pytest.fixture
def app(client: Client) -> App:
    """The app with no pages, on Monday 22 March 2027, 08:00 in UTC, and a key that works."""
    for name in (NOTES, PRIVATE):
        for place in client[name].list_collection_names():
            client[name][place].delete_many({})
    return started(client)


@pytest.fixture
def reader() -> Iterator[Database[dict[str, Any]]]:
    """The app's real "notes" database, as the agent's read-only user. Only for its rights."""
    with connect(READER) as found:
        yield found["notes"]
