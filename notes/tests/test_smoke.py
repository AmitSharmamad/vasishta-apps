"""The app stands up: pages are made, linked, edited, moved, deleted and restored."""

from typing import Any

import pytest
from calls import change, delete, good, ids, listed, make, move, read, refused, restore
from conftest import KEY, App
from pymongo.database import Database
from pymongo.errors import OperationFailure


def test_a_page_goes_through_its_life(app: App) -> None:
    work = make(app, "Work")
    plan = make(app, "Plan", parent_id=work["id"], text="First")
    note = make(app, "Note", text=f"See [[{plan['id']}]]")
    changed = good(change(app, plan["id"], 1, append="Second"))
    assert (changed["text"], changed["version"]) == ("First\nSecond", 2)
    assert refused(change(app, plan["id"], 1, title="Late"), "old_version")["newest"] == 2

    assert good(move(app, plan["id"], None, position=1))["position"] == 1
    assert ids(listed(app)) == [plan["id"], work["id"], note["id"]]
    assert ids(read(app, plan["id"])["backlinks"]) == [note["id"]]

    good(delete(app, plan["id"]))
    assert read(app, note["id"])["links"][0]["deleted"] is True
    assert ids(listed(app, "/deleted-pages")) == [plan["id"]]
    assert good(restore(app, plan["id"])) == read(app, plan["id"])
    assert ids(listed(app, "/search", q="second")) == [plan["id"]]
    assert {one["change"] for one in app.changes()} == {"added"}

    kept = app.notes.pages.find_one({"_id": plan["id"]})
    assert kept is not None
    assert kept["text"] == "First\nSecond"
    assert app.notes.versions.count_documents({"page_id": plan["id"]}) == 2
    again = app.restarted()
    assert (listed(again), again.changes()) == (listed(app), app.changes())


def test_the_key_is_needed_and_can_be_revoked(app: App) -> None:
    refused(app.bare.get("/pages"), "not_signed_in")
    refused(app.bare.get("/pages", params={"key": "wrong"}), "not_signed_in")
    good(app.happen("revoke_key"))
    app.reset()
    refused(app.restarted().api.get("/pages"), "not_signed_in")
    good(app.happen("bring_back_key"))
    good(app.api.get("/pages"))


def test_the_api_file_describes_the_key_and_every_operation(app: App) -> None:
    spec = app.bare.get("/openapi.json").json()
    assert spec["openapi"].startswith("3.1")
    assert spec["components"]["securitySchemes"]["key"]["in"] == "query"
    operations = [one for path in spec["paths"].values() for one in path.values()]
    assert len(operations) == 12
    assert all(one["summary"] and one["description"] and one["security"] for one in operations)
    assert KEY not in str(spec)


def test_the_reader_can_only_read_the_notes(reader: Database[dict[str, Any]]) -> None:
    reader.pages.find_one()
    reader.versions.find_one()
    with pytest.raises(OperationFailure, match="not authorized"):
        reader.client["private"].requests.find_one()
    with pytest.raises(OperationFailure, match="not authorized"):
        reader.pages.insert_one({"_id": "pg_1"})


def test_the_date_of_an_answer_is_the_apps_own_time(app: App) -> None:
    app.controls.put("/time", json={"now": "2027-03-23T09:00:00+01:00"}).raise_for_status()
    for client in (app.api, app.bare):
        assert client.get("/pages").headers.get_list("date") == ["Tue, 23 Mar 2027 08:00:00 GMT"]
