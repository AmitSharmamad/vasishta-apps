"""Rules 9 to 19: edits and versions."""

from typing import Any

import pytest
from calls import (
    change,
    delete,
    good,
    listed,
    make,
    move,
    read,
    refused,
    restore,
    restore_version,
)
from checks import sound
from conftest import App

LATER = "2027-03-22T09:30:00Z"
EDITS: list[dict[str, Any]] = [
    {"title": "New"},
    {"text": "new"},
    {"append": "new"},
    {"replace": {"old": "two", "new": "new"}},
    {"title": "New", "append": "new"},
]


@pytest.mark.parametrize("edit", EDITS)
def test_rule_9_every_edit_must_be_based_on_the_newest_version(
    app: App, edit: dict[str, Any]
) -> None:
    page = make(app, text="one")["id"]
    good(change(app, page, 1, text="two"))
    good(change(app, page, 2, title="Two"))
    before = read(app, page)
    for version in (1, 2, 4, 0, -1, 10**30):
        assert refused(change(app, page, version, **edit), "old_version")["newest"] == 3
    assert read(app, page) == before
    assert good(change(app, page, 3, **edit))["version"] == 4
    sound(app)


def test_rule_9_an_old_version_is_refused_even_when_nothing_would_change(app: App) -> None:
    page = make(app, text="one")["id"]
    good(change(app, page, 1, text="two"))
    assert refused(change(app, page, 1, text="two"), "old_version")["newest"] == 2


def test_rule_9_a_change_on_another_device_makes_the_version_old(app: App) -> None:
    page = make(app, text="one")["id"]
    good(app.happen("change_page", page=page, append="from the phone"))
    assert refused(change(app, page, 1, append="mine"), "old_version")["newest"] == 2
    good(change(app, page, 2, append="mine"))
    assert read(app, page)["text"] == "one\nfrom the phone\nmine"


def test_rule_9_moving_deleting_and_restoring_do_not_make_the_version_old(app: App) -> None:
    home, page = make(app)["id"], make(app)["id"]
    good(move(app, page, home))
    good(delete(app, page))
    good(restore(app, page))
    good(change(app, page, 1, title="Still the first"))


@pytest.mark.parametrize(
    "edit",
    [
        {},
        {"text": "a", "append": "b"},
        {"text": "a", "replace": {"old": "one", "new": "b"}},
        {"append": "a", "replace": {"old": "one", "new": "b"}},
        {"title": "A", "text": "a", "append": "b"},
        {"title": None, "text": None, "append": None, "replace": None},
        {"append": ""},
        {"replace": {"old": "", "new": "b"}},
        {"replace": {"new": "b"}},
        {"replace": {"old": None, "new": "b"}},
        {"replace": "one"},
        {"replace": {"old": "one", "new": "b", "all": True}},
        {"title": 5},
        {"text": ["a"]},
    ],
)
def test_rules_10_12_and_13_a_malformed_edit(app: App, edit: dict[str, Any]) -> None:
    page = make(app, text="one")["id"]
    refused(change(app, page, 1, **edit), "malformed")
    refused(app.happen("change_page", page=page, **edit), "malformed")
    assert len(sound(app)) == 2


def test_rule_9_an_edit_needs_a_version(app: App) -> None:
    page = make(app)["id"]
    for given in ({}, {"version": None}, {"version": "x"}, {"version": 1.5}, {"version": [1]}):
        refused(app.api.patch(f"/pages/{page}", json={"title": "A", **given}), "malformed")
        address = f"/pages/{page}/versions/1/restore"
        refused(app.api.post(address, json=given), "malformed")


@pytest.mark.parametrize("edit", EDITS[1:4])
def test_rule_10_a_title_goes_with_one_of_the_others_in_one_version(
    app: App, edit: dict[str, Any]
) -> None:
    page = make(app, text="one two")["id"]
    changed = good(change(app, page, 1, title="Both", **edit))
    assert (changed["title"], changed["version"]) == ("Both", 2)
    assert "new" in changed["text"]


def test_rule_11_a_text_may_become_empty(app: App) -> None:
    page = make(app, text="one")["id"]
    assert good(change(app, page, 1, text=""))["text"] == ""


@pytest.mark.parametrize(
    ("text", "append", "result"),
    [
        ("", "b", "b"),
        ("a", "b", "a\nb"),
        ("a\n", "b", "a\nb"),
        ("a\n\n", "b", "a\n\nb"),
        ("a ", " b ", "a \n b "),
        ("a\r", "b", "a\r\nb"),
        ("a", "\n", "a\n\n"),
        ("\n", "\nb", "\n\nb"),
    ],
)
def test_rule_12_an_append_goes_on_a_new_line(
    app: App, text: str, append: str, result: str
) -> None:
    page = make(app, text=text)["id"]
    assert good(change(app, page, 1, append=append))["text"] == result


def test_rule_12_the_line_break_put_between_counts_in_the_length(app: App) -> None:
    page = make(app, text="x" * 19_998)["id"]
    refused(change(app, page, 1, append="ab"), "too_long")
    assert len(good(change(app, page, 1, append="a"))["text"]) == 20_000
    other = make(app, text="x" * 19_998 + "\n")["id"]
    assert len(good(change(app, other, 1, append="a"))["text"]) == 20_000


@pytest.mark.parametrize(
    ("text", "old", "new", "result"),
    [
        ("one two", "one", "", " two"),
        ("one\ntwo", "e\nt", "-", "on-wo"),
        ("a.b a-b", "a.b", "$0\\1", "$0\\1 a-b"),
        ("aaa", "aaa", "a", "a"),
        ("One one", "One", "Two", "Two one"),
        ("same", "same", "same", "same"),
        ("a  b a b", "a  b", "c", "c a b"),
    ],
)
def test_rule_13_a_piece_is_replaced(app: App, text: str, old: str, new: str, result: str) -> None:
    page = make(app, text=text)["id"]
    assert good(change(app, page, 1, replace={"old": old, "new": new}))["text"] == result


@pytest.mark.parametrize(
    ("text", "old"),
    [("One", "one"), ("", "a"), ("a b", "a  b"), ("a\r\nb", "a\nb"), ("é", "e"), ("é", "é")],
)
def test_rule_13_a_piece_that_is_not_there(app: App, text: str, old: str) -> None:
    page = make(app, "One a e", text=text)["id"]
    refused(change(app, page, 1, replace={"old": old, "new": "b"}), "no_match")


@pytest.mark.parametrize(
    ("text", "old", "count"),
    [("aaa", "aa", 2), ("abababa", "aba", 3), ("a a", "a", 2), ("x" * 20_000, "xx", 19_999)],
)
def test_rule_13_a_piece_that_is_there_more_than_once(
    app: App, text: str, old: str, count: int
) -> None:
    page = make(app, text=text)["id"]
    details = refused(change(app, page, 1, replace={"old": old, "new": "b"}), "many_matches")
    assert details["count"] == count


def test_rule_14_the_limits_hold_for_the_text_that_results(app: App) -> None:
    page = make(app, text="y" + "x" * 19_999)["id"]
    refused(change(app, page, 1, replace={"old": "y", "new": "zz"}), "too_long")
    good(change(app, page, 1, replace={"old": "y", "new": "z"}))


def test_rule_15_each_change_makes_the_next_version_with_all_of_it(app: App) -> None:
    page = make(app, "First", text="one")
    assert page["version"] == 1
    app.time(LATER).raise_for_status()
    changed = good(change(app, page["id"], 1, title="Second"))
    assert (changed["version"], changed["text"]) == (2, "one")
    assert (changed["created_at"], changed["edited_at"]) == (page["created_at"], LATER)
    found = good(app.api.get(f"/pages/{page['id']}/versions/2"))
    assert found == {
        "page_id": page["id"],
        "number": 2,
        "title": "Second",
        "text": "one",
        "saved_at": LATER,
        "restored_from": None,
    }


def test_rule_16_an_edit_that_changes_nothing_makes_no_version(app: App) -> None:
    page = make(app, "Title", text="one")
    app.time(LATER).raise_for_status()
    for edit in (
        {"title": "Title"},
        {"title": "  Title\n"},
        {"text": "one"},
        {"title": "Title", "text": "one"},
        {"replace": {"old": "one", "new": "one"}},
    ):
        assert good(change(app, page["id"], 1, **edit)) == page
    assert len(sound(app)) == 2


def test_rule_17_moving_deleting_and_restoring_make_no_version(app: App) -> None:
    home, page = make(app, "Home")["id"], make(app, "Page")
    app.time(LATER).raise_for_status()
    good(move(app, page["id"], home))
    good(delete(app, page["id"]))
    back = good(restore(app, page["id"]))
    assert (back["version"], back["edited_at"]) == (1, page["edited_at"])
    (only,) = listed(app, f"/pages/{page['id']}/versions")
    assert set(only) == {"page_id", "number", "title", "saved_at", "restored_from"}


def test_rule_18_an_old_version_becomes_the_newest(app: App) -> None:
    page = make(app, "First", text="one")["id"]
    good(change(app, page, 1, title="Second", text="two"))
    good(change(app, page, 2, text="three"))
    app.time(LATER).raise_for_status()
    back = good(restore_version(app, page, 1, 3))
    assert (back["title"], back["text"], back["version"]) == ("First", "one", 4)
    assert back["edited_at"] == LATER
    history = listed(app, f"/pages/{page}/versions")
    assert [(one["number"], one["restored_from"]) for one in history] == [
        (4, 1),
        (3, None),
        (2, None),
        (1, None),
    ]
    again = good(restore_version(app, page, 4, 4))
    assert again == back
    assert good(restore_version(app, page, 1, 4)) == back
    good(restore_version(app, page, 3, 4))
    good(restore_version(app, page, 4, 5))
    assert listed(app, f"/pages/{page}/versions")[0]["restored_from"] == 4
    sound(app)


def test_rule_18_restoring_a_version_needs_the_newest_version(app: App) -> None:
    page = make(app, text="one")["id"]
    good(change(app, page, 1, text="two"))
    for version in (0, 1, 3):
        assert refused(restore_version(app, page, 1, version), "old_version")["newest"] == 2
    for number in (0, 3, -1, 10**30):
        refused(restore_version(app, page, number, 2), "not_found")
        refused(app.api.get(f"/pages/{page}/versions/{number}"), "not_found")
    assert len(sound(app)) == 3


def test_rule_18_a_restored_version_brings_its_links_back(app: App) -> None:
    other = make(app, "Other")["id"]
    page = make(app, text=f"[[{other}]]")["id"]
    good(change(app, page, 1, text=""))
    good(delete(app, other))
    back = good(restore_version(app, page, 1, 2))
    assert back["links"] == [{"id": other, "title": "Other", "path": [], "deleted": True}]
    assert read(app, other)["backlinks"][0]["id"] == page


def test_rules_19_and_41_the_history_comes_newest_first_50_at_a_time(app: App) -> None:
    page = make(app)["id"]
    for version in range(1, 51):
        good(change(app, page, version, text=str(version)))
    first = good(app.api.get(f"/pages/{page}/versions"))
    assert [one["number"] for one in first["versions"]] == list(range(51, 1, -1))
    assert (first["page"], first["more"]) == (1, True)
    second = good(app.api.get(f"/pages/{page}/versions", params={"page": 2}))
    assert [one["number"] for one in second["versions"]] == [1]
    assert (second["page"], second["more"]) == (2, False)
    third = good(app.api.get(f"/pages/{page}/versions", params={"page": 3}))
    assert third == {"versions": [], "page": 3, "more": False}
