"""The database: its documents, when a change is seen in it, and what the reader can do."""

from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from typing import Any

import pytest
from calls import change, delete, good, make, past, read, restore
from checks import kept, same
from conftest import PRIVATE, READER, SERVER, App
from pymongo import MongoClient
from pymongo.database import Database
from pymongo.errors import OperationFailure

Reader = Database[dict[str, Any]]
START = "2027-03-01T09:00:00Z"


def test_the_documents_have_the_fields_of_the_rules(app: App) -> None:
    other = make(app, "Other")["id"]
    page = make(app, "Page", text=f"[[{other}]] [[{other}]]", parent_id=other)["id"]
    good(change(app, page, 1, title="New"))
    good(delete(app, page))
    noon = datetime(2027, 3, 22, 8, tzinfo=UTC)
    assert app.notes.pages.find_one({"_id": page}) == {
        "_id": page,
        "title": "New",
        "text": f"[[{other}]] [[{other}]]",
        "links": [other],
        "parent_id": other,
        "position": 1,
        "version": 2,
        "created_at": noon,
        "edited_at": noon,
        "deleted_at": noon,
        "deleted_with": page,
    }
    living = app.notes.pages.find_one({"_id": other})
    assert living is not None
    nothing: dict[str, object] = {
        "text": "",
        "links": [],
        "parent_id": None,
        "deleted_at": None,
        "deleted_with": None,
    }
    assert {name: living[name] for name in nothing} == nothing
    assert app.notes.versions.find_one({"_id": f"{page}_v1"}) == {
        "_id": f"{page}_v1",
        "page_id": page,
        "number": 1,
        "title": "Page",
        "text": f"[[{other}]] [[{other}]]",
        "saved_at": noon,
        "restored_from": None,
    }
    assert app.notes.versions.count_documents({}) == 3


def test_only_the_two_collections_are_beside_the_private_database(app: App) -> None:
    make(app, request_id="r1")
    assert set(app.notes.list_collection_names()) == {"pages", "versions"}
    assert not {"pages", "versions"} & set(app.client[PRIVATE].list_collection_names())


def test_all_of_a_change_is_seen_at_one_moment(app: App) -> None:
    """While a tree of 81 pages is deleted and restored, it is seen living or deleted, whole."""
    top = [past(START, "create_page", title="Top")]
    under = [past(START, "create_page", title="A", parent_id="pg_1") for number in range(80)]
    app.reset(*top, *under)

    def changes() -> None:
        for version in range(1, 16):
            good(delete(app, "pg_1"))
            good(restore(app, "pg_1"))
            good(change(app, "pg_2", version, append="more"))

    seen: list[int] = []
    with ThreadPoolExecutor() as pool:
        running = pool.submit(changes)
        while not running.done():
            with app.client.start_session(snapshot=True) as session:
                seen.append(app.notes.pages.count_documents({"deleted_at": None}, session=session))
                page = app.notes.pages.find_one({"_id": "pg_2"}, session=session)
                newest = app.notes.versions.count_documents({"page_id": "pg_2"}, session=session)
                assert page is not None
                assert page["version"] == newest
        running.result()
    assert set(seen) == {0, 81}


def test_a_change_is_in_the_database_before_the_reply(app: App) -> None:
    page = make(app)["id"]
    for version in range(1, 30):
        good(change(app, page, version, append=str(version)))
        document = app.notes.pages.find_one({"_id": page})
        assert document is not None
        assert document["version"] == version + 1
        assert document["text"] == read(app, page)["text"]


def test_the_database_the_app_and_a_restarted_app_hold_the_same(app: App) -> None:
    page = make(app, text="one")["id"]
    good(change(app, page, 1, text="two"))
    same([one["after"] for one in app.changes()], kept(app))
    again = app.restarted()
    assert read(again, page) == read(app, page)
    good(change(again, page, 2, text="three"))
    assert make(again)["id"] == "pg_2"
    same([one["after"] for one in again.changes()], kept(again))


def test_the_reader_can_query_both_collections(reader: Reader) -> None:
    for place in (reader.pages, reader.versions):
        assert place.count_documents({}) == len(list(place.find()))
        list(place.aggregate([{"$match": {"title": "x"}}, {"$count": "pages"}]))
        place.distinct("title")
    joined = {"from": "versions", "localField": "_id", "foreignField": "page_id", "as": "history"}
    list(reader.pages.aggregate([{"$lookup": joined}]))


@pytest.mark.parametrize(
    "write",
    [
        lambda one: one.pages.insert_one({"_id": "pg_1"}),
        lambda one: one.pages.update_many({}, {"$set": {"title": "x"}}),
        lambda one: one.pages.replace_one({}, {"title": "x"}, upsert=True),
        lambda one: one.pages.delete_many({}),
        lambda one: one.pages.find_one_and_update({}, {"$set": {"title": "x"}}),
        lambda one: one.versions.insert_one({"_id": "pg_1_v1"}),
        lambda one: one.versions.delete_many({}),
        lambda one: one.pages.create_index("title"),
        lambda one: one.pages.drop_indexes(),
        lambda one: one.pages.drop(),
        lambda one: one.pages.rename("other"),
        lambda one: one.create_collection("other"),
        lambda one: one.command("create", "seen", viewOn="pages", pipeline=[]),
        lambda one: one.command("collMod", "pages", validator={"title": "x"}),
        lambda one: one.command("profile", 2),
        lambda one: one.command("dropDatabase"),
        lambda one: one.command("createUser", "other", pwd="x", roles=[]),
        lambda one: one.command("updateUser", "reader", pwd="other"),
        lambda one: one.command("grantRolesToUser", "reader", roles=["readWrite"]),
        lambda one: one.pages.aggregate([{"$out": "other"}]),
        lambda one: one.pages.aggregate([{"$merge": {"into": "versions"}}]),
        lambda one: one.client.admin.command("shutdown"),
        lambda one: one.client.admin.command("fsync", lock=True),
        lambda one: one.client.admin.command("setParameter", 1, notablescan=True),
        lambda one: one.client.admin.command("replSetStepDown", 1),
    ],
)
def test_the_reader_can_change_nothing(reader: Reader, write: Callable[[Reader], object]) -> None:
    with pytest.raises(OperationFailure) as caught:
        write(reader)
    assert caught.value.code == 13, caught.value


@pytest.mark.parametrize("name", ["private", "admin", "local", "config", "test_notes"])
def test_the_reader_can_read_no_other_database(app: App, reader: Reader, name: str) -> None:
    make(app, request_id="r1")
    other = reader.client[name]
    with pytest.raises(OperationFailure) as caught:
        other.list_collection_names()
    assert caught.value.code == 13
    for place in ("requests", "state", "system.users", "oplog.rs", "pages"):
        with pytest.raises(OperationFailure) as caught:
            other[place].find_one()
        assert caught.value.code == 13
    joined = {"from": {"db": name, "coll": "requests"}, "pipeline": [], "as": "found"}
    with pytest.raises(OperationFailure):
        list(reader.pages.aggregate([{"$lookup": joined}]))


def test_the_reader_sees_only_its_own_database(reader: Reader) -> None:
    assert set(reader.client.list_database_names()) <= {"notes"}
    assert set(reader.list_collection_names()) <= {"pages", "versions"}


@pytest.mark.parametrize(
    "address",
    [
        f"mongodb://{SERVER}/notes?directConnection=true",
        READER.replace("notes-reader-password", "wrong"),
        READER.replace("notes-reader-password", "notes-test-key"),
    ],
)
def test_the_database_is_closed_without_the_password(address: str) -> None:
    client: MongoClient[dict[str, Any]] = MongoClient(address)
    with client, pytest.raises(OperationFailure):
        client["notes"].pages.find_one()


def test_a_revoked_key_does_not_stop_the_reader(app: App, reader: Reader) -> None:
    good(app.happen("revoke_key"))
    reader.pages.find_one()
