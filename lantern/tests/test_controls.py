"""The test controls: time, what happens from outside, changes, reset, and what data is refused."""

import copy
from pathlib import Path
from typing import Any

import pytest
from calls import listed, read, refused, signed
from conftest import SMALL, App, code_of, said, started, title

NOW = {"now": "2027-03-22T08:00:00Z"}


def test_time_moves_forward_only(app: App) -> None:
    assert app.controls.get("/health").json() == NOW
    assert app.time("2027-03-22T09:00:00+01:00").json() == NOW
    refused(app.time("2027-03-22T07:59:59Z"), "bad_time")
    refused(app.time("2027-03-22T08:30:00+01:00"), "bad_time")
    assert app.controls.get("/health").json() == NOW
    assert app.time("2027-03-22T03:00:01-05:00").json() == {"now": "2027-03-22T08:00:01Z"}
    refused(app.time("2027-03-22T08:00:00Z"), "bad_time")


@pytest.mark.parametrize(
    "now", ["2027-03-23T08:00:00", "2027-03-23", "tomorrow", "", "2027-03-23T08:00:00.5Z", 5, None]
)
def test_time_needs_an_offset_and_whole_seconds(app: App, now: object) -> None:
    refused(app.controls.put("/time", json={"now": now}), "malformed")
    assert app.controls.get("/health").json() == NOW


def test_time_alone_changes_no_record(app: App) -> None:
    app.time("2027-05-01T08:00:00Z").raise_for_status()
    assert read(app, "/titles/ti_3")["state"] == "out"
    assert read(app, "/titles/ti_5")["state"] == "left"
    assert app.changes() == []


def test_one_big_step_is_as_many_small_ones(app: App) -> None:
    def seen() -> list[object]:
        paths = ("/titles", "/search?q=walk", "/series", "/continue")
        return [app.api.get(path).json() for path in paths] + [app.changes()]

    def begin() -> None:
        app.controls.post("/reset").raise_for_status()
        app.happen("watch", title="ti_5", at=50).raise_for_status()
        app.happen("watch", title="ti_2", at=95).raise_for_status()

    begin()
    for day in range(23, 32):
        for hour in (0, 11, 12, 23):
            app.time(f"2027-03-{day}T{hour:02}:00:00Z").raise_for_status()
    app.time("2027-04-01T16:00:00Z").raise_for_status()
    small = seen()
    begin()
    app.time("2027-04-01T16:00:00Z").raise_for_status()
    assert seen() == small


def test_a_title_comes_out_now(app: App) -> None:
    app.time("2027-03-28T01:00:00Z").raise_for_status()
    shown = app.happen("come_out", title="ti_3")
    assert (shown.status_code, shown.json()["out_at"]) == (200, "2027-03-28T03:00:00+02:00")
    assert {**read(app, "/titles/ti_3"), "chapters": 0} == {**shown.json(), "chapters": 0}
    assert listed(app)[0] == "ti_3"
    assert app.play("ti_3").status_code == 200
    assert app.changes() == [
        {
            "kind": "title",
            "id": "ti_3",
            "change": "changed",
            "before": {
                "id": "ti_3",
                "title": "Walk three",
                "out_at": "2027-04-01T16:00:00Z",
                "leaves_at": None,
            },
            "after": {
                "id": "ti_3",
                "title": "Walk three",
                "out_at": "2027-03-28T01:00:00Z",
                "leaves_at": None,
            },
        }
    ]
    refused(app.happen("come_out", title="ti_3"), "not_coming")


def test_a_title_is_taken_away_now(app: App) -> None:
    app.happen("watch", title="ti_5", at=5).raise_for_status()
    shown = app.happen("take_away", title="ti_5").json()
    assert (shown["state"], shown["leaves_at"]) == ("left", "2027-03-22T09:00:00+01:00")
    assert shown["place"]["at"] == 5
    assert refused(app.happen("take_away", title="ti_5"), "has_left") == {
        "leaves_at": "2027-03-22T09:00:00+01:00"
    }
    refused(app.happen("watch", title="ti_5", at=5), "has_left")
    assert refused(app.happen("take_away", title="ti_3"), "not_out_yet") == {
        "out_at": "2027-04-01T18:00:00+02:00"
    }


@pytest.mark.parametrize("name", ["come_out", "take_away", "watch"])
def test_what_happens_to_an_unknown_title(app: App, name: str) -> None:
    given: dict[str, object] = {"at": 5} if name == "watch" else {}
    for one in ("ti_99", "ti_01", "", "Walk one"):
        refused(app.happen(name, title=one, **given), "not_found")


def test_changes_are_titles_then_places_by_number(app: App) -> None:
    files = {10: "one.mp4", 9: "two.mp4", 2: "three.mp4"}
    app.reset(titles=[title(one, "T", file) for one, file in files.items()], series=[])
    for one in ("ti_10", "ti_2", "ti_9"):
        app.happen("watch", title=one, at=5).raise_for_status()
    for one in ("ti_9", "ti_10", "ti_2"):
        app.happen("take_away", title=one).raise_for_status()
    order = [(one["kind"], one["id"]) for one in app.changes()]
    assert order == [
        (kind, one) for kind in ("title", "place") for one in ("ti_2", "ti_9", "ti_10")
    ]


def turns(app: App) -> dict[str, int]:
    return {one["id"]: one["after"]["turn"] for one in app.changes() if one["kind"] == "place"}


def test_a_turn_counts_up_only_for_another_title(app: App) -> None:
    for one in ("ti_1", "ti_1", "ti_2"):
        app.happen("watch", title=one, at=5).raise_for_status()
    first = turns(app)
    assert first["ti_2"] == first["ti_1"] + 1
    app.happen("watch", title="ti_2", at=6).raise_for_status()
    assert turns(app) == first
    app.happen("watch", title="ti_1", at=5).raise_for_status()
    assert turns(app) == {"ti_1": first["ti_2"] + 1, "ti_2": first["ti_2"]}


def test_a_place_of_the_starting_data_is_changed_not_added(app: App) -> None:
    on = "2027-03-20T12:00:00Z"
    app.reset(places=[{"title": "ti_1", "at": 5, "on": on}])
    app.happen("watch", title="ti_1", at=9).raise_for_status()
    (change,) = app.changes()
    assert (change["kind"], change["id"], change["change"]) == ("place", "ti_1", "changed")
    turn = change["before"]["turn"]
    assert change["before"] == {"title": "ti_1", "at": 5, "on": on, "turn": turn}
    assert change["after"] == {"title": "ti_1", "at": 9, "on": NOW["now"], "turn": turn}


def test_reset_puts_back_the_apps_own_data_after_other_data(tmp_path: Path, media: Path) -> None:
    kept, other = tmp_path / "kept.db", [title(7, "Other", "one.mp4")]
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        own = read(app, "/titles")
        app.reset(titles=other, series=[])
        app.happen("watch", title="ti_7", at=5).raise_for_status()
        app.time("2027-04-22T08:00:00Z").raise_for_status()
        before = (read(app, "/titles"), app.changes())
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        assert (read(app, "/titles"), app.changes()) == before
        assert listed(app) == ["ti_7"]
        assert app.controls.post("/reset").json() == NOW
        assert (read(app, "/titles"), app.changes()) == (own, [])


def test_the_same_actions_give_the_same_data(tmp_path: Path, media: Path) -> None:
    def run(name: str) -> list[object]:
        with started(tmp_path / name, media, copy.deepcopy(SMALL), "http://x") as app:
            answers: list[object] = []
            for given in (
                {"name": "watch", "title": "ti_1", "at": 95},
                {"name": "come_out", "title": "ti_3"},
                {"name": "watch", "title": "ti_3", "at": 5},
                {"name": "take_away", "title": "ti_2"},
                {"name": "watch", "title": "ti_2", "at": 5},
            ):
                answers.append(app.controls.post("/happen", json=given).json())
            return [*answers, app.changes(), read(app, "/continue"), read(app, "/titles")]

    assert run("a.db") == run("b.db")


def changed(number: int = 1, **changes: object) -> dict[str, Any]:
    """The small library with one title changed."""
    data = copy.deepcopy(SMALL)
    data["titles"][number - 1].update(changes)
    return data


def chapters(*starts: int) -> list[dict[str, Any]]:
    return [{"start": one, "name": "C"} for one in starts]


SERIES = [{"id": "se_1", "name": "Walks"}]
REFUSED: dict[str, dict[str, Any]] = {
    "title number 0": changed(4, id="ti_0"),
    "title number below 0": changed(4, id="ti_-4"),
    "title without a number": changed(4, id="ti_"),
    "title number in other digits": changed(4, id="ti_\uff14"),
    "title with another start": changed(4, id="se_4"),
    "title id twice": changed(4, id="ti_5"),
    "series id twice": {**SMALL, "series": SERIES * 2},
    "series with another start": {**SMALL, "series": [*SERIES, {"id": "ti_7", "name": "X"}]},
    "series without a part": {**SMALL, "series": [*SERIES, {"id": "se_2", "name": "X"}]},
    "series that is not there": changed(4, series="se_2", part=1),
    "file that is not there": changed(4, file="five.mp4"),
    "file twice": changed(4, file="one.mp4"),
    "file outside": changed(4, file="../media/four.mp4"),
    "sound in an mp4": changed(4, kind="sound"),
    "film in an m4a": changed(5, kind="film"),
    "part without series": changed(4, part=4),
    "series without part": changed(4, series="se_1"),
    "part missing": changed(3, part=4),
    "part twice": changed(3, part=2),
    "part 0": changed(1, part=0),
    "made after it is out": changed(4, made_on="2027-03-02"),
    "leaves as it comes out": changed(4, leaves_at="2027-03-01T12:00:00Z"),
    "leaves before it is out": changed(4, leaves_at="2027-03-01T11:59:59Z"),
    "first chapter late": changed(4, chapters=chapters(1)),
    "no chapter": changed(4, chapters=[]),
    "chapters at the same time": changed(4, chapters=chapters(0, 5, 5)),
    "chapters out of order": changed(4, chapters=chapters(0, 6, 5)),
    "chapter at the end": changed(4, chapters=chapters(0, 100)),
    "caption without time": changed(4, captions=said((5, 5, "a"))),
    "caption backwards": changed(4, captions=said((5, 4, "a"))),
    "caption past the end": changed(4, captions=said((99, 101, "a"))),
    "captions over each other": changed(4, captions=said((0, 6, "a"), (5, 9, "b"))),
    "captions out of order": changed(4, captions=said((5, 9, "a"), (0, 5, "b"))),
    "caption before the start": changed(4, captions=said((-1, 5, "a"))),
}


@pytest.mark.parametrize("data", REFUSED.values(), ids=REFUSED.keys())
def test_impossible_data_is_refused(app: App, data: dict[str, Any]) -> None:
    app.happen("watch", title="ti_1", at=5).raise_for_status()
    before = (read(app, "/titles"), app.changes())
    refused(app.controls.post("/reset", json=data), "malformed")
    assert (read(app, "/titles"), app.changes()) == before


TAKEN: dict[str, dict[str, Any]] = {
    "high number": changed(4, id="ti_1234"),
    "numbers not in order": {**SMALL, "titles": SMALL["titles"][::-1]},
    "made on the day it is out": changed(4, made_on="2027-03-01"),
    "made on the day it is out in Berlin": changed(
        4, made_on="2027-03-02", out_at="2027-03-01T23:00:00Z"
    ),
    "leaves after a second": changed(4, leaves_at="2027-03-01T12:00:01Z"),
    "last chapter in the last second": changed(4, chapters=chapters(0, 1, 99)),
    "captions that touch": changed(4, captions=said((0, 5, "a"), (5, 9, "b"))),
    "caption from start to end": changed(4, captions=said((0, 100, "a"))),
    "no titles": {**SMALL, "titles": [], "series": []},
    "a series of one": changed(4, series="se_2", part=1)
    | {"series": [*SERIES, {"id": "se_2", "name": "X"}]},
}


@pytest.mark.parametrize("data", TAKEN.values(), ids=TAKEN.keys())
def test_data_at_the_edge_is_taken(app: App, data: dict[str, Any]) -> None:
    answer = app.controls.post("/reset", json=data)
    assert (answer.status_code, answer.json()) == (200, NOW)
    assert sorted(listed(app)) == sorted(one["id"] for one in data["titles"])
    assert app.changes() == []


def test_made_a_day_too_late_in_berlin_is_refused(app: App) -> None:
    data = changed(4, made_on="2027-03-02", out_at="2027-03-01T22:59:59Z")
    refused(app.controls.post("/reset", json=data), "malformed")


def test_a_very_long_title_works_or_is_refused(app: App) -> None:
    """RULES.md sets no longest length; whatever is taken must then work."""
    answer = app.controls.post("/reset", json=changed(4, id="ti_4", seconds=10**20, leaves_at=None))
    if answer.status_code == 200:
        assert app.happen("watch", title="ti_4", at=10**19).status_code == 200
    else:
        assert code_of(answer) == (400, "malformed")


def test_a_link_to_a_title_that_is_gone_and_comes_back(app: App) -> None:
    until = int(app.clock.at) + 60
    app.reset(titles=[], series=[])
    refused(app.bare.get(signed("ti_1.mp4", until)), "not_found")
    app.controls.post("/reset").raise_for_status()
    assert app.bare.get(signed("ti_1.mp4", until)).status_code == 200


@pytest.mark.parametrize(
    "now",
    ["2998-12-31T23:59:59Z", "2998-12-31T23:30:00+01:00", "2998-12-31T23:30:00-05:00"],
)
def test_rule_2_a_time_in_the_last_year_outlives_a_restart(
    tmp_path: Path, media: Path, now: str
) -> None:
    """A time outside the years of rule 2 may be refused, but what is taken must be kept."""
    kept = tmp_path / "kept.db"
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        app.time(now)
        before = app.controls.get("/health").json()
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        assert app.controls.get("/health").json() == before


def test_rule_2_data_from_the_first_year_outlives_a_restart(tmp_path: Path, media: Path) -> None:
    """The same for the starting data: this moment is in 1971 only where it is written."""
    kept = tmp_path / "kept.db"
    data = changed(4, out_at="1971-01-01T00:00:00+02:00", made_on="1970-01-01")
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        app.controls.post("/reset", json=data)
        before = read(app, "/titles")
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        assert read(app, "/titles") == before


def test_places_of_the_data_go_from_old_to_new(app: App) -> None:
    places = [
        {"title": "ti_1", "at": 5, "on": "2027-03-05T12:00:00Z"},
        {"title": "ti_2", "at": 5, "on": "2027-03-05T11:59:59Z"},
    ]
    refused(app.controls.post("/reset", json={**SMALL, "places": places}), "bad_time")
    app.reset(places=places[::-1])
