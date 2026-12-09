"""The real starting data, loaded by the app and played again by the model."""

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest
from calls import good
from checks import everything_matches, holds, kept
from conftest import App
from model import Notes, Record

FILE = Path(__file__).parent.parent / "data" / "notes.json"


@pytest.fixture
def data() -> dict[str, Any]:
    found: dict[str, Any] = json.loads(FILE.read_text())
    return found


@pytest.fixture
def pages(app: App, data: dict[str, Any]) -> list[Record]:
    """The pages the app has once it holds the starting data."""
    good(app.controls.post("/reset", json=data))
    return [one for one in kept(app) if "page_id" not in one]


def test_the_starting_data_is_what_its_history_makes(app: App, data: dict[str, Any]) -> None:
    good(app.controls.post("/reset", json=data))
    model = Notes("")
    times = [one["at"] for one in data["history"]]
    assert times == sorted(times)
    for one in data["history"]:
        model.now = one["at"]
        given = {name: value for name, value in one["do"].items() if name != "name"}
        assert play(model, one["do"]["name"], given) is None
    assert kept(app) == model.records()
    holds(kept(app))
    everything_matches(app, model)
    assert app.changes() == []
    assert good(app.controls.get("/health"))["now"] == "2027-03-22T08:00:00Z"


def play(model: Notes, name: str, given: dict[str, Any]) -> str | None:
    actions: dict[str, Callable[..., str | None]] = {
        "create_page": model.create_page,
        "change_page": model.change_page,
        "move_page": model.move_page,
        "delete_page": model.delete_page,
        "restore_page": model.restore_page,
    }
    return actions[name](**given)


def test_about_80_pages_with_versions(pages: list[Record]) -> None:
    assert 75 <= len(pages) <= 85
    assert len([one for one in pages if one["version"] > 1]) > 30
    assert any(one["version"] >= 3 for one in pages)


def test_six_deleted_pages_from_four_deletions(pages: list[Record]) -> None:
    gone = {one["id"]: one for one in pages if one["deleted_at"]}
    assert len(gone) == 6
    assert len({one["deleted_with"] for one in gone.values()}) == 4
    before = [
        one
        for one in gone.values()
        if one["parent_id"] in gone and one["deleted_at"] < gone[one["parent_id"]]["deleted_at"]
    ]
    assert len(before) == 1
    linked = {link for one in pages if one["deleted_at"] is None for link in one["links"]}
    assert len(linked & set(gone)) == 1


def test_links_and_titles_that_are_the_same(pages: list[Record]) -> None:
    assert any(one["links"] for one in pages)
    titles = [one["title"] for one in pages]
    assert len(set(titles)) < len(titles)
    for word in ("Compass 2.0", "Meeting notes", "Atlântico", "offsite", "Travel", "Recipes"):
        assert any(word in title for title in titles), word
