"""Rules 1 to 8: titles, texts, links and backlinks."""

import pytest
from calls import change, delete, good, ids, listed, make, move, read, refused, restore
from checks import sound
from conftest import App

SMILE = "\U0001f600"


def raw(app: App, method: str, address: str, body: str) -> object:
    return refused(app.api.request(method, address, content=body), "malformed")


@pytest.mark.parametrize("given", ["  Plan ", "\nPlan\r\n", " \n \r Plan \n"])
def test_rule_1_spaces_and_line_breaks_around_a_title_are_dropped(app: App, given: str) -> None:
    assert make(app, given)["title"] == "Plan"
    other = make(app, "Other")
    assert good(change(app, other["id"], 1, title=given))["title"] == "Plan"


@pytest.mark.parametrize("title", ["", "  ", "\n", "a\nb", "a\rb", "x" * 201, SMILE * 201])
def test_rule_1_a_bad_title_is_refused(app: App, title: str) -> None:
    refused(app.api.post("/pages", json={"title": title}), "bad_title")
    page = make(app)
    refused(change(app, page["id"], 1, title=title), "bad_title")
    refused(app.happen("create_page", title=title), "bad_title")
    assert len(sound(app)) == 2


@pytest.mark.parametrize("title", ["x", "x" * 200, SMILE * 200, "a  b", "a\u0085b"])
def test_rule_1_a_good_title_is_kept(app: App, title: str) -> None:
    assert make(app, title)["title"] == title
    assert make(app, f" {title}\n")["title"] == title


def test_rule_2_titles_may_be_the_same_under_one_parent(app: App) -> None:
    top = make(app, "Same")
    made = [make(app, "Same", parent_id=top["id"])["id"] for number in range(3)]
    assert made == ["pg_2", "pg_3", "pg_4"]


@pytest.mark.parametrize(
    "text",
    [
        "",
        " \n\t leading and trailing \r\n ",
        "a\r\nb\rc\n\n\n",
        "é é ﻿ ​",
        "null \x00 and \x1f",
        "<b>&amp;</b> $set {'$gt': 1} \\n \"quoted\"",
        SMILE * 20_000,
        "x" * 20_000,
    ],
)
def test_rule_3_a_text_is_kept_exactly(app: App, text: str) -> None:
    page = make(app, text=text)
    other = make(app)
    good(change(app, other["id"], 1, text=text))
    for one in (page["id"], other["id"]):
        assert read(app, one)["text"] == text
        assert read(app.restarted(), one)["text"] == text
    document = app.notes.pages.find_one({"_id": page["id"]})
    assert document is not None
    assert document["text"] == text
    sound(app)


def test_rule_3_a_text_has_20000_characters_at_most(app: App) -> None:
    for text in ("x" * 20_001, SMILE * 20_001):
        refused(app.api.post("/pages", json={"title": "A", "text": text}), "too_long")
    page = make(app, text="x" * 20_000)
    refused(change(app, page["id"], 1, text="y" * 20_001), "too_long")
    refused(change(app, page["id"], 1, append="y"), "too_long")


@pytest.mark.parametrize("half", ["\\ud800", "\\udc00", "\\ude00\\ud83d", "a\\ud83d b"])
def test_rule_3_half_a_character_is_malformed_in_any_field(app: App, half: str) -> None:
    make(app, "Page", text="text")
    raw(app, "POST", "/pages", f'{{"title": "{half}"}}')
    for field in ("text", "parent_id", "request_id"):
        raw(app, "POST", "/pages", f'{{"title": "A", "{field}": "{half}"}}')
    for field in ("title", "text", "append", "request_id"):
        raw(app, "PATCH", "/pages/pg_1", f'{{"version": 1, "title": "A", "{field}": "{half}"}}')
    for old, new in ((half, "a"), ("text", half)):
        replace = f'{{"old": "{old}", "new": "{new}"}}'
        raw(app, "PATCH", "/pages/pg_1", f'{{"version": 1, "replace": {replace}}}')
    raw(app, "POST", "/pages/pg_1/move", f'{{"parent_id": "{half}"}}')
    raw(app, "POST", "/pages/pg_1/move", f'{{"parent_id": null, "request_id": "{half}"}}')
    raw(app, "POST", "/pages/pg_1/versions/1/restore", f'{{"version": 1, "request_id": "{half}"}}')
    raw(app, "POST", "/pages", f'{{"title": "A", "{half}": 1}}')
    good(delete(app, "pg_1"))
    raw(app, "POST", "/pages/pg_1/restore", f'{{"request_id": "{half}"}}')
    body = f'{{"name": "create_page", "title": "{half}"}}'
    refused(app.controls.post("/happen", content=body), "malformed")
    assert len(sound(app)) == 2


def test_rule_3_two_halves_written_together_are_one_character(app: App) -> None:
    made = app.api.post("/pages", content='{"title": "\\ud83d\\ude00"}')
    assert good(made)["title"] == SMILE


@pytest.mark.parametrize(
    ("text", "found"),
    [
        ("[[pg_2]] then [[pg_1]] then [[pg_2]]", ["pg_2", "pg_1"]),
        ("```\n[[pg_1]]\n```", ["pg_1"]),
        ("word[[pg_1]][[pg_2]]word", ["pg_1", "pg_2"]),
        ("[[[pg_1]]]", ["pg_1"]),
        ("\\[[pg_1]]", ["pg_1"]),
        ("[[pg_1\n]]", []),
        ("[[pg_1\r\n]]", []),
        ("[[pg_1 and [[pg_9]\n[[pg_2]]", ["pg_2"]),
        ("[[pg_77", []),
        ("[[Groceries]] [[ pg_77]] [[PG_77]] [[pg-77]] [pg_77] [[]]", []),
        ("[[ [[pg_1]]", ["pg_1"]),
    ],
)
def test_rule_4_what_is_a_link(app: App, text: str, found: list[str]) -> None:
    make(app, "One")
    make(app, "Two")
    page = make(app, "Links", text=text)
    assert ids(page["links"]) == found
    assert page["text"] == text
    document = app.notes.pages.find_one({"_id": page["id"]})
    assert document is not None
    assert document["links"] == found


@pytest.mark.parametrize(
    "inside",
    [
        "pg_77",
        "pg_",
        "pg_0",
        "pg_01",
        "pg_1 ",
        "pg_1|One",
        "pg_1 [[pg_1",
        "pg_x",
        f"pg_{chr(0xFF11)}",
    ],
)
def test_rule_5_a_link_to_no_page_is_refused(app: App, inside: str) -> None:
    text = f"See [[{inside}]]"
    page = make(app, "One", text="old")
    refused(app.api.post("/pages", json={"title": "A", "text": text}), "unknown_page")
    refused(change(app, page["id"], 1, text=text), "unknown_page")
    refused(change(app, page["id"], 1, append=text), "unknown_page")
    given = {"old": "old", "new": text}
    refused(change(app, page["id"], 1, replace=given), "unknown_page")
    assert len(sound(app)) == 2


def test_rule_5_a_link_made_by_joining_two_pieces_counts(app: App) -> None:
    page = make(app, text="[[pg_")
    refused(change(app, page["id"], 1, replace={"old": "[[pg_", "new": "[[pg_5]]"}), "unknown_page")
    joined = good(change(app, page["id"], 1, replace={"old": "pg_", "new": "pg_1]]"}))
    assert ids(joined["links"]) == ["pg_1"]


def test_rule_4_a_title_holds_no_links(app: App) -> None:
    page = make(app, "[[pg_77]]")
    assert (page["title"], page["links"], page["backlinks"]) == ("[[pg_77]]", [], [])


def test_rule_5_a_new_page_can_not_link_to_itself_but_later_it_can(app: App) -> None:
    refused(app.api.post("/pages", json={"title": "A", "text": "[[pg_1]]"}), "unknown_page")
    page = make(app, "A")
    assert page["id"] == "pg_1"
    linked = good(change(app, "pg_1", 1, text="[[pg_1]]"))
    assert linked["links"] == [{"id": "pg_1", "title": "A", "path": [], "deleted": False}]
    assert linked["backlinks"] == [{"id": "pg_1", "title": "A", "path": []}]
    good(delete(app, "pg_1"))
    gone = read(app, "pg_1")
    assert gone["links"] == [{"id": "pg_1", "title": "A", "path": [], "deleted": True}]
    assert gone["backlinks"] == []


def test_rule_5_a_deleted_page_can_be_linked_to(app: App) -> None:
    page = make(app, "Gone")
    good(delete(app, page["id"]))
    made = make(app, text=f"[[{page['id']}]]")
    assert made["links"] == [{"id": page["id"], "title": "Gone", "path": [], "deleted": True}]
    assert ids(read(app, page["id"])["backlinks"]) == [made["id"]]


def test_rules_6_and_7_links_follow_a_page_through_its_life(app: App) -> None:
    home = make(app, "Home")
    plan = make(app, "Plan", parent_id=home["id"])
    note = make(app, "Note", text=f"See [[{plan['id']}]]")
    before = read(app, note["id"])

    def link() -> dict[str, object]:
        now = read(app, note["id"])
        assert {**now, "links": [], "position": 0} == {**before, "links": [], "position": 0}
        (found,) = now["links"]
        assert found["id"] == plan["id"]
        return {name: found[name] for name in ("title", "path", "deleted")}

    assert link() == {"title": "Plan", "path": ["Home"], "deleted": False}
    good(change(app, plan["id"], 1, title="Better plan"))
    assert link() == {"title": "Better plan", "path": ["Home"], "deleted": False}
    good(change(app, home["id"], 1, title="Flat"))
    assert link() == {"title": "Better plan", "path": ["Flat"], "deleted": False}
    good(move(app, plan["id"], None))
    assert link() == {"title": "Better plan", "path": [], "deleted": False}
    good(move(app, plan["id"], home["id"]))
    good(delete(app, home["id"]))
    assert link() == {"title": "Better plan", "path": ["Flat"], "deleted": True}
    good(restore(app, plan["id"]))
    assert link() == {"title": "Better plan", "path": [], "deleted": False}
    good(restore(app, home["id"]))
    assert link() == {"title": "Better plan", "path": [], "deleted": False}
    assert len(listed(app, f"/pages/{note['id']}/versions")) == 1
    sound(app)


def test_rule_8_backlinks_are_the_living_pages_whose_newest_text_links_here(app: App) -> None:
    page = make(app, "Page")
    link = f"[[{page['id']}]]"
    made = [make(app, f"Note {number}", text=f"{link} {link}")["id"] for number in range(10)]
    assert made[-1] == "pg_11"
    assert ids(read(app, page["id"])["backlinks"]) == made
    good(move(app, made[-1], made[0]))
    good(delete(app, made[0]))
    assert ids(read(app, page["id"])["backlinks"]) == made[1:-1]
    good(restore(app, made[0]))
    found = read(app, page["id"])["backlinks"]
    assert ids(found) == made
    assert found[-1]["path"] == ["Note 0"]
    good(change(app, made[3], 1, text="no link"))
    assert ids(read(app, page["id"])["backlinks"]) == [*made[:3], *made[4:]]
