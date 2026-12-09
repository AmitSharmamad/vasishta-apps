"""What must always hold, checked on the app, on the database and against the model."""

from collections.abc import Iterable
from datetime import datetime
from itertools import pairwise
from typing import Any

from calls import good, ids, listed, read
from conftest import App
from model import Notes, Record, number


def written(value: object) -> object:
    """A value of the database as the app writes it."""
    return value.strftime("%Y-%m-%dT%H:%M:%SZ") if isinstance(value, datetime) else value


def kept(app: App) -> list[Record]:
    """Everything in the database, in the order and the shape of GET /changes."""
    pages = [record(one) for one in app.notes.pages.find()]
    versions = [record(one) for one in app.notes.versions.find()]
    pages.sort(key=lambda one: number(one["id"]))
    versions.sort(key=lambda one: (number(one["page_id"]), one["number"]))
    return [*pages, *versions]


def record(document: dict[str, Any]) -> Record:
    return {"id" if name == "_id" else name: written(one) for name, one in document.items()}


def applied(start: Iterable[Record], changes: list[dict[str, Any]]) -> list[Record]:
    """The starting data with GET /changes applied to it, in no order."""
    found = {one["id"]: one for one in start}
    for one in changes:
        assert found.get(one["id"]) == one["before"]
        assert one["before"] != one["after"]
        assert one["change"] == ("added" if one["before"] is None else "changed")
        found[one["id"]] = one["after"]
    return list(found.values())


def same(found: list[Record], expected: list[Record]) -> None:
    by_id = {one["id"]: one for one in found}
    assert len(by_id) == len(found)
    assert by_id == {one["id"]: one for one in expected}


def holds(records: list[Record]) -> None:
    """Numbers 1, 2, 3, 4 and 5 of "What must always hold", on the data alone."""
    pages = {one["id"]: one for one in records if "page_id" not in one}
    places: dict[str | None, list[int]] = {}
    histories: dict[str, list[Record]] = {page: [] for page in pages}
    for one in records:
        if "page_id" in one:
            histories[one["page_id"]].append(one)
    for page in pages.values():
        assert all(link in pages for link in page["links"])
        assert (page["deleted_at"] is None) == (page["deleted_with"] is None)
        history = histories[page["id"]]
        assert [one["number"] for one in history] == list(range(1, page["version"] + 1))
        newest = history[-1]
        assert newest["title"] == page["title"]
        assert newest["text"] == page["text"]
        assert newest["saved_at"] == page["edited_at"]
        for old, new in pairwise(history):
            assert (old["title"], old["text"]) != (new["title"], new["text"])
        if page["deleted_at"] is None:
            places.setdefault(page["parent_id"], []).append(page["position"])
            assert level(pages, page) <= 6
    for found in places.values():
        assert sorted(found) == list(range(1, len(found) + 1))
        assert len(found) <= 100


def level(pages: dict[str, Record], page: Record) -> int:
    count = 1
    while page["parent_id"] is not None:
        page = pages[page["parent_id"]]
        assert page["deleted_at"] is None
        count += 1
        assert count <= 6
    return count


def sound(app: App) -> list[Record]:
    """The data of an app with no starting data, once everything that must hold is checked."""
    found = kept(app)
    holds(found)
    same(applied([], app.changes()), found)
    again = app.restarted()
    assert again.changes() == app.changes()
    assert listed(again) == listed(app)
    return found


def page_view(model: Notes, page: Record) -> Record:
    """A page as GET /pages/{id} must give it."""
    return {
        **page,
        "path": model.path(page),
        "subpages": [{"id": one["id"], "title": one["title"]} for one in model.subpages(page)],
        "links": [
            {
                "id": one,
                "title": model.named(one)["title"],
                "path": model.path(model.named(one)),
                "deleted": model.named(one)["deleted_at"] is not None,
            }
            for one in page["links"]
        ],
        "backlinks": [
            {"id": one["id"], "title": one["title"], "path": model.path(one)}
            for one in model.pages
            if one["deleted_at"] is None and page["id"] in one["links"]
        ],
    }


def gone_view(model: Notes, page: Record) -> Record:
    """A page as DELETE and GET /deleted-pages must give it."""
    fields = ("id", "title", "deleted_at", "deleted_with")
    return {**{name: page[name] for name in fields}, "path": model.path(page)}


def line_view(model: Notes, page: Record) -> Record:
    """A page as GET /pages must give it."""
    fields = ("id", "title", "parent_id", "position", "edited_at")
    return {**{name: page[name] for name in fields}, "path": model.path(page)}


def deleted(model: Notes) -> list[Record]:
    found = [one for one in model.pages if one["deleted_at"] is not None]
    return sorted(found, key=lambda one: str(one["deleted_at"]), reverse=True)


def lists_match(app: App, model: Notes) -> None:
    assert listed(app) == [line_view(model, one) for one in model.all_living()]
    assert listed(app, "/deleted-pages") == [gone_view(model, one) for one in deleted(model)]


def everything_matches(app: App, model: Notes) -> None:
    """Every page, history and list that can be read is as the model has it."""
    lists_match(app, model)
    for page in model.pages:
        assert read(app, page["id"]) == page_view(model, page)
        history = [without(one, "id") for one in reversed(model.history(page["id"]))]
        assert listed(app, f"/pages/{page['id']}/versions") == [
            without(one, "text") for one in history
        ]
        for one in history:
            address = f"/pages/{page['id']}/versions/{one['number']}"
            assert good(app.api.get(address)) == one
        if page["deleted_at"] is None:
            under = [one["id"] for one in model.tree(page)[1:]]
            assert ids(listed(app, under=page["id"])) == under


def without(given: Record, name: str) -> Record:
    return {key: one for key, one in given.items() if key != name}
