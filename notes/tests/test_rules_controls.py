"""The test controls: what happens from outside, the time, resets and changes."""

import json
from typing import Any

import pytest
from calls import change, delete, good, ids, listed, make, move, past, read, refused, restore
from checks import applied, kept, same, sound
from conftest import NOW, App
from model import Notes

START = "2027-03-01T09:00:00Z"


def test_the_user_does_the_same_on_another_device(app: App) -> None:
    home = good(app.happen("create_page", title=" Home ", text=None))
    assert home == read(app, "pg_1")
    assert home["title"] == "Home"
    page = good(app.happen("create_page", title="Page", text="one", parent_id="pg_1", position=1))
    assert page["path"] == ["Home"]
    assert good(app.happen("change_page", page="pg_2", text="two"))["version"] == 2
    assert good(app.happen("change_page", page="pg_2", title="P", append="b"))["text"] == "two\nb"
    replace = {"old": "b", "new": ""}
    assert good(app.happen("change_page", page="pg_2", replace=replace))["text"] == "two\n"
    assert good(app.happen("move_page", page="pg_2", parent_id=None, position=1))["position"] == 1
    good(app.happen("move_page", page="pg_2", parent_id="pg_1"))
    assert ids(good(app.happen("delete_page", page="pg_1"))["deleted"]) == ["pg_1", "pg_2"]
    back = good(app.happen("restore_page", page="pg_1"))
    assert back == read(app, "pg_1")
    assert ids(back["subpages"]) == ["pg_2"]
    sound(app)


@pytest.mark.parametrize(
    "given",
    [
        {"name": "change_page", "title": "A"},
        {"name": "move_page", "parent_id": None},
        {"name": "delete_page"},
        {"name": "restore_page"},
    ],
)
def test_what_happens_to_a_page_that_does_not_exist(app: App, given: dict[str, Any]) -> None:
    refused(app.controls.post("/happen", json={**given, "page": "pg_77"}), "not_found")
    refused(app.controls.post("/happen", json=given), "malformed")


@pytest.mark.parametrize(
    "given",
    [
        {},
        {"name": "burn_page"},
        {"name": "create_page", "title": "A", "request_id": "r1"},
        {"name": "change_page", "page": "pg_1", "title": "A", "version": 1},
        {"name": "change_page", "page": "pg_1", "title": "A", "request_id": "r1"},
        {"name": "delete_page", "page": "pg_1", "request_id": "r1"},
        {"name": "restore_version", "page": "pg_1", "number": 1},
        {"name": "revoke_key", "page": "pg_1"},
    ],
)
def test_what_can_not_happen_is_malformed(app: App, given: dict[str, Any]) -> None:
    make(app)
    refused(app.controls.post("/happen", json=given), "malformed")
    assert len(sound(app)) == 2


def test_the_rules_hold_for_what_happens(app: App) -> None:
    make(app, text="aaa")
    for code, name, given in (
        ("bad_title", "change_page", {"page": "pg_1", "title": ""}),
        ("no_match", "change_page", {"page": "pg_1", "replace": {"old": "b", "new": ""}}),
        ("many_matches", "change_page", {"page": "pg_1", "replace": {"old": "a", "new": ""}}),
        ("too_long", "create_page", {"title": "A", "text": "x" * 20_001}),
        ("unknown_page", "create_page", {"title": "A", "text": "[[pg_77]]"}),
        ("unknown_page", "move_page", {"page": "pg_1", "parent_id": "pg_77"}),
        ("bad_position", "move_page", {"page": "pg_1", "parent_id": None, "position": 2}),
    ):
        refused(app.happen(name, **given), code)
    assert len(sound(app)) == 2


def test_the_time_stands_still_until_it_is_moved(app: App) -> None:
    assert make(app)["created_at"] == NOW
    good(app.time("2027-03-22T10:30:00+01:00"))
    assert make(app)["created_at"] == "2027-03-22T09:30:00Z"
    good(app.time("2027-03-22T09:30:00Z"))
    for earlier in ("2027-03-22T09:29:59Z", "2027-03-22T10:30:00+01:01", NOW):
        answer = app.time(earlier)
        assert answer.status_code == 422
        refused(answer, "bad_time")
    good(app.time("2028-02-29T23:59:59-11:00"))
    again = app.restarted()
    assert make(again)["created_at"] == "2028-03-01T10:59:59Z"


@pytest.mark.parametrize(
    "now",
    [
        "2027-04-01T09:00:00",
        "2027-04-01T09:00:00.5Z",
        "2027-04-01T09:00:00+01:00:00.5",
        "2027-04-01",
        "2027-02-30T09:00:00Z",
        "soon",
        "",
        "1806566400",
    ],
)
def test_a_time_has_an_offset_and_whole_seconds(app: App, now: str) -> None:
    refused(app.time(now))
    assert make(app)["created_at"] == NOW


@pytest.mark.parametrize("now", ["0001-01-01T00:00:00+14:00", "9999-12-31T23:59:59-12:00"])
def test_a_time_out_of_every_calendar_is_refused(app: App, now: str) -> None:
    refused(app.time(now))
    assert make(app)["created_at"] == NOW


def story(app: App, *times: str) -> None:
    """The same actions, with these steps of time after the first few."""
    app.reset(past(START, "create_page", title="Home"), past(START, "create_page", title="Old"))
    page = make(app, "Page", text="[[pg_1]]", parent_id="pg_1")["id"]
    good(delete(app, "pg_2"))
    for now in times:
        good(app.time(now))
    good(change(app, page, 1, append="late"))
    good(restore(app, "pg_2"))


def test_one_big_step_of_time_is_the_same_as_many_small_ones(app: App) -> None:
    story(app, "2027-04-01T00:00:00Z")
    big = (app.changes(), kept(app), listed(app))
    story(app, *[f"2027-03-{day}T12:00:00Z" for day in range(22, 32)], "2027-04-01T00:00:00Z")
    assert (app.changes(), kept(app), listed(app)) == big


def test_a_reset_puts_the_starting_data_in_place_of_all(app: App) -> None:
    make(app, "Mine")
    good(app.time("2028-01-01T00:00:00Z"))
    app.reset(
        past(START, "create_page", title="One", text="a"),
        past(START, "create_page", title="Two", text="[[pg_1]]", parent_id="pg_1"),
        past("2027-03-02T09:00:00Z", "change_page", page="pg_1", append="b"),
        past("2027-03-03T09:00:00+01:00", "delete_page", page="pg_2"),
        past("2027-03-04T09:00:00Z", "restore_page", page="pg_2"),
        past("2027-03-05T09:00:00Z", "move_page", page="pg_2", parent_id=None, position=1),
        past(NOW, "delete_page", page="pg_2"),
    )
    assert app.changes() == []
    one, two = read(app, "pg_1"), read(app, "pg_2")
    assert (one["text"], one["edited_at"]) == ("a\nb", "2027-03-02T09:00:00Z")
    assert (two["created_at"], two["deleted_at"]) == (START, NOW)
    assert make(app)["id"] == "pg_3"
    assert make(app)["created_at"] == NOW


@pytest.mark.parametrize(
    ("code", "history"),
    [
        (
            "bad_time",
            [
                past("2027-03-02T09:00:00Z", "create_page", title="A"),
                past("2027-03-02T08:59:59Z", "create_page", title="B"),
            ],
        ),
        ("bad_time", [past("2027-03-22T08:00:01Z", "create_page", title="A")]),
        ("bad_title", [past(START, "create_page", title="")]),
        ("unknown_page", [past(START, "create_page", title="A", text="[[pg_2]]")]),
        ("not_found", [past(START, "delete_page", page="pg_1")]),
        ("malformed", [past(START, "revoke_key")]),
        ("malformed", [past(START, "create_page", title="A", request_id="r1")]),
    ],
)
def test_impossible_data_is_refused_and_the_old_stays(
    app: App, code: str, history: list[dict[str, Any]]
) -> None:
    make(app, "Mine", request_id="r1")
    before = (kept(app), app.changes())
    refused(app.controls.post("/reset", json={"now": NOW, "history": history}), code)
    assert (kept(app), app.changes()) == before
    assert kept(app.restarted()) == before[0]
    assert make(app, "Mine", request_id="r1")["id"] == "pg_1"


def test_a_reset_with_nothing_puts_back_the_starting_data(app: App) -> None:
    make(app, "Mine")
    good(app.controls.post("/reset"))
    assert (kept(app), app.changes()) == ([], [])


def test_a_reset_takes_8_million_bytes_and_no_more(app: App) -> None:
    text = "\U0001f600" * 20_000
    parents = [past(START, "create_page", title="Parent") for number in range(4)]
    pages = [
        past(START, "create_page", title="Long", text=text, parent_id=f"pg_{number % 4 + 1}")
        for number in range(96)
    ]
    data = json.dumps({"now": NOW, "history": [*parents, *pages]}, ensure_ascii=False).encode()
    full = data.ljust(8_000_000)
    good(app.controls.post("/reset", content=full))
    refused(app.controls.post("/reset", content=full + b" "), "malformed")
    assert app.notes.pages.count_documents({}) == 100
    good(delete(app, "pg_1"))
    assert len(app.changes()) == 28
    assert app.restarted().changes() == app.changes()


def test_changes_are_the_records_that_differ_from_the_starting_data(app: App) -> None:
    history = [past(START, "create_page", title=f"Page {number}") for number in range(12)]
    app.reset(*history)
    start = kept(app)
    good(change(app, "pg_11", 1, title="New"))
    good(change(app, "pg_2", 1, title="New"))
    good(change(app, "pg_2", 2, title="Newer"))
    good(delete(app, "pg_12"))
    make(app)
    changes = app.changes()
    assert [(one["kind"], one["id"], one["change"]) for one in changes] == [
        ("page", "pg_2", "changed"),
        ("page", "pg_11", "changed"),
        ("page", "pg_12", "changed"),
        ("page", "pg_13", "added"),
        ("version", "pg_2_v2", "added"),
        ("version", "pg_2_v3", "added"),
        ("version", "pg_11_v2", "added"),
        ("version", "pg_13_v1", "added"),
    ]
    same(applied(start, changes), kept(app))
    assert app.restarted().changes() == changes


def test_changes_hold_the_pages_that_moved_up(app: App) -> None:
    app.reset(*[past(START, "create_page", title="A") for number in range(3)])
    good(move(app, "pg_1", None))
    moved = [(one["before"]["position"], one["after"]["position"]) for one in app.changes()]
    assert moved == [(1, 3), (2, 1), (3, 2)]


def test_the_model_of_the_tests_plays_the_same_history(app: App) -> None:
    story(app)
    model = Notes(START)
    model.create_page("Home")
    model.create_page("Old")
    model.now = NOW
    model.create_page("Page", "[[pg_1]]", "pg_1")
    model.delete_page("pg_2")
    model.change_page("pg_3", append="late")
    model.restore_page("pg_2")
    assert kept(app) == model.records()


def test_the_controls_have_the_same_errors(app: App) -> None:
    refused(app.controls.get("/nowhere"), "not_found")
    answer = app.controls.get("/reset")
    assert answer.status_code == 405
    refused(answer, "malformed")
    refused(app.controls.post("/happen", content=b"{"), "malformed")
    refused(app.controls.put("/time", json={"now": NOW, "more": 1}), "malformed")
