"""Rules 31 to 37: where the user stopped, and what comes next."""

from typing import Any

import pytest
from calls import OPERATIONS, read, refused
from conftest import SMALL, App, code_of, title

COMING = "2027-04-01T16:00:00Z"
LEAVES = "2027-03-25T12:00:00Z"


def entries(app: App) -> list[tuple[str, int, str]]:
    found = read(app, "/continue")["entries"]
    return [(one["title"]["id"], one["start_at"], one["reason"]) for one in found]


def watch(app: App, title_id: str, at: int) -> None:
    app.happen("watch", title=title_id, at=at).raise_for_status()


def four_parts(app: App, **changes: dict[str, Any]) -> None:
    """A series of four parts, ti_1 to ti_4, that are all out unless changed, such as ti_2={...}."""
    files = ("one.mp4", "two.mp4", "three.mp4", "four.mp4")
    parts = [
        title(number, f"Part {number}", file, series="se_1", part=number)
        for number, file in enumerate(files, 1)
    ]
    titles = [{**one, **changes.get(one["id"], {})} for one in parts]
    app.reset(titles=[*titles, title(5, "Alone", "talk.m4a")])


def test_rule_31_no_api_call_sets_a_place(app: App) -> None:
    for path in OPERATIONS:
        read(app, path)
    app.play("ti_1")
    app.play("ti_1", range="bytes=149999-")
    assert app.changes() == []
    assert read(app, "/continue") == {"entries": []}


def test_rule_32_the_bounds_of_a_moment(app: App) -> None:
    for at in (0, 101, -1, 10**30):
        assert code_of(app.happen("watch", title="ti_1", at=at)) == (422, "bad_range"), at
    assert app.changes() == []
    for at in (1, 100):
        answer = app.happen("watch", title="ti_1", at=at).json()
        assert answer["place"]["at"] == at
        assert read(app, "/titles/ti_1")["place"] == answer["place"]


def test_rule_32_the_newest_place_replaces_the_one_before(app: App) -> None:
    watch(app, "ti_1", 100)
    app.time("2027-03-22T10:00:00Z").raise_for_status()
    watch(app, "ti_1", 3)
    place = {"at": 3, "on": "2027-03-22T11:00:00+01:00", "watched": False}
    assert read(app, "/titles/ti_1")["place"] == place
    assert entries(app) == [("ti_1", 3, "stopped")]


@pytest.mark.parametrize(
    ("seconds", "first"),
    [
        (1, 1),
        (2, 2),
        (19, 19),
        (20, 19),
        (21, 20),
        (39, 38),
        (40, 38),
        (41, 39),
        (61, 58),
        (100, 95),
    ],
)
def test_rule_33_the_last_five_percent(app: App, seconds: int, first: int) -> None:
    """`first` is the first whole second that is at least 95 % of the length."""
    one = title(1, "One", "one.mp4", seconds=seconds, chapters=[{"start": 0, "name": "A"}])
    app.reset(titles=[one], series=[])
    for at in range(1, seconds + 1):
        answer = app.happen("watch", title="ti_1", at=at).json()
        assert answer["place"]["watched"] == (at >= first), at
        assert entries(app) == ([] if at >= first else [("ti_1", at, "stopped")])


def test_rule_34_a_title_alone_goes_while_it_is_out_and_not_watched(app: App) -> None:
    assert entries(app) == []
    watch(app, "ti_5", 94)
    assert entries(app) == [("ti_5", 94, "stopped")]
    app.time("2027-03-30T11:59:59Z").raise_for_status()
    assert entries(app) == [("ti_5", 94, "stopped")]
    app.time("2027-03-30T12:00:00Z").raise_for_status()
    assert entries(app) == []


def test_rule_35_a_series_has_one_entry_from_the_part_watched_last(app: App) -> None:
    four_parts(app)
    watch(app, "ti_3", 10)
    watch(app, "ti_1", 20)
    assert entries(app) == [("ti_1", 20, "stopped")]
    watch(app, "ti_1", 95)
    assert entries(app) == [("ti_2", 0, "next_part")]


def test_rule_35_36_the_next_part_starts_at_its_own_place(app: App) -> None:
    four_parts(app)
    watch(app, "ti_2", 33)
    watch(app, "ti_1", 99)
    assert entries(app) == [("ti_2", 33, "next_part")]


def test_rule_35_watched_and_left_parts_are_passed_over(app: App) -> None:
    four_parts(app, ti_3={"leaves_at": "2027-03-10T12:00:00Z"})
    watch(app, "ti_2", 100)
    watch(app, "ti_1", 100)
    assert entries(app) == [("ti_4", 0, "next_part")]


def test_rule_35_a_coming_part_is_shown_before_a_later_one_that_is_out(app: App) -> None:
    four_parts(app, ti_2={"out_at": COMING})
    watch(app, "ti_1", 100)
    (entry,) = read(app, "/continue")["entries"]
    assert (entry["title"]["id"], entry["reason"], entry["start_at"]) == ("ti_2", "next_part", 0)
    assert entry["title"]["state"] == "coming"
    assert entry["title"]["out_at"] == "2027-04-01T18:00:00+02:00"


def test_rule_35_a_series_without_an_entry(app: App) -> None:
    four_parts(app, ti_2={"leaves_at": LEAVES})
    watch(app, "ti_4", 95)
    assert entries(app) == []
    watch(app, "ti_2", 50)
    assert entries(app) == [("ti_2", 50, "stopped")]
    app.time(LEAVES).raise_for_status()
    assert entries(app) == []


def test_rule_35_a_watched_part_that_left_still_leads_on(app: App) -> None:
    four_parts(app, ti_2={"leaves_at": LEAVES})
    watch(app, "ti_2", 95)
    app.time(LEAVES).raise_for_status()
    assert entries(app) == [("ti_3", 0, "next_part")]


def test_rule_35_earlier_parts_do_not_come_next(app: App) -> None:
    four_parts(app)
    watch(app, "ti_3", 100)
    assert entries(app) == [("ti_4", 0, "next_part")]
    watch(app, "ti_4", 100)
    assert entries(app) == []


def test_rule_37_what_was_watched_last_comes_first(app: App) -> None:
    four_parts(app)
    watch(app, "ti_5", 5)
    watch(app, "ti_1", 5)
    assert [one[0] for one in entries(app)] == ["ti_1", "ti_5"]
    watch(app, "ti_5", 4)
    assert [one[0] for one in entries(app)] == ["ti_5", "ti_1"]
    app.time("2027-03-23T09:00:00Z").raise_for_status()
    watch(app, "ti_2", 100)
    assert entries(app) == [("ti_3", 0, "next_part"), ("ti_5", 4, "stopped")]


def test_rule_37_places_of_the_data_at_the_same_time_keep_their_order(app: App) -> None:
    on = "2027-03-20T12:00:00Z"
    for first, second in (("ti_1", "ti_5"), ("ti_5", "ti_1")):
        app.reset(places=[{"title": one, "at": 5, "on": on} for one in (first, second)])
        assert [one[0] for one in entries(app)] == [second, first]


def test_places_of_the_data_the_same_title_twice(app: App) -> None:
    early = {"title": "ti_1", "at": 50, "on": "2027-03-02T12:00:00Z"}
    late = {"title": "ti_1", "at": 20, "on": "2027-03-03T12:00:00Z"}
    app.reset(places=[early, late])
    assert entries(app) == [("ti_1", 20, "stopped")]


@pytest.mark.parametrize(
    ("place", "code"),
    [
        ({"title": "ti_1", "at": 5, "on": "2027-03-01T11:59:59Z"}, "not_out_yet"),
        ({"title": "ti_4", "at": 5, "on": "2027-03-10T12:00:00Z"}, "has_left"),
        ({"title": "ti_1", "at": 0, "on": "2027-03-05T12:00:00Z"}, "bad_range"),
        ({"title": "ti_1", "at": 101, "on": "2027-03-05T12:00:00Z"}, "bad_range"),
        ({"title": "ti_1", "at": 5, "on": "2027-03-22T08:00:01Z"}, "bad_time"),
        ({"title": "ti_99", "at": 5, "on": "2027-03-05T12:00:00Z"}, "not_found"),
    ],
)
def test_a_place_of_the_data_that_breaks_a_rule(app: App, place: dict[str, Any], code: str) -> None:
    refused(app.controls.post("/reset", json={**SMALL, "places": [place]}), code)


@pytest.mark.parametrize(
    ("title_id", "on"),
    [
        ("ti_1", "2027-03-01T12:00:00Z"),
        ("ti_4", "2027-03-10T11:59:59Z"),
        ("ti_1", "2027-03-22T08:00:00Z"),
    ],
)
def test_a_place_of_the_data_at_the_edge(app: App, title_id: str, on: str) -> None:
    app.reset(places=[{"title": title_id, "at": 100, "on": on}])
    assert read(app, f"/titles/{title_id}")["place"]["watched"]
    assert app.changes() == []
