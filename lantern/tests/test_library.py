"""Lists, search, going on, and what happens from outside, on the small and the real library."""

import copy
import json
from typing import Any

import pytest
from conftest import SMALL, App, code_of, title

JSON = {"Content-Type": "application/json"}


def entries(app: App) -> list[tuple[str, int, str]]:
    found = app.api.get("/continue").json()["entries"]
    return [(one["title"]["id"], one["start_at"], one["reason"]) for one in found]


def test_the_last_five_percent_count_as_watched_and_the_next_part_follows(app: App) -> None:
    app.happen("watch", title="ti_1", at=94).raise_for_status()
    assert entries(app) == [("ti_1", 94, "stopped")]
    app.happen("watch", title="ti_1", at=95).raise_for_status()
    assert entries(app) == [("ti_2", 0, "next_part")]
    app.happen("watch", title="ti_5", at=1).raise_for_status()
    assert entries(app) == [("ti_5", 1, "stopped"), ("ti_2", 0, "next_part")]
    app.happen("watch", title="ti_2", at=100).raise_for_status()
    assert entries(app) == [("ti_3", 0, "next_part"), ("ti_5", 1, "stopped")]
    app.time("2027-03-30T14:00:00+02:00").raise_for_status()
    assert entries(app) == [("ti_3", 0, "next_part")]
    assert [(one["kind"], one["id"], one["change"]) for one in app.changes()] == [
        ("place", "ti_1", "added"),
        ("place", "ti_2", "added"),
        ("place", "ti_5", "added"),
    ]


@pytest.mark.parametrize(
    ("happening", "code"),
    [
        ({"name": "watch", "title": "ti_1", "at": 0}, (422, "bad_range")),
        ({"name": "watch", "title": "ti_1", "at": 101}, (422, "bad_range")),
        ({"name": "watch", "title": "ti_3", "at": 5}, (409, "not_out_yet")),
        ({"name": "watch", "title": "ti_4", "at": 5}, (410, "has_left")),
        ({"name": "watch", "title": "ti_9", "at": 5}, (404, "not_found")),
        ({"name": "watch", "title": "ti_1", "at": True}, (400, "malformed")),
        ({"name": "come_out", "title": "ti_1"}, (409, "not_coming")),
        ({"name": "come_out", "title": "ti_4"}, (409, "not_coming")),
        ({"name": "take_away", "title": "ti_3"}, (409, "not_out_yet")),
        ({"name": "take_away", "title": "ti_4"}, (410, "has_left")),
        ({"name": "rain"}, (400, "malformed")),
    ],
)
def test_what_cannot_happen_changes_nothing(
    app: App, happening: dict[str, Any], code: tuple[int, str]
) -> None:
    assert code_of(app.controls.post("/happen", json=happening)) == code
    assert app.changes() == []


def test_a_title_comes_out_and_is_taken_away(app: App) -> None:
    assert app.happen("come_out", title="ti_3").json()["state"] == "out"
    assert app.happen("take_away", title="ti_3").json()["state"] == "left"
    change = app.changes()[0]
    assert change["before"]["out_at"] == "2027-04-01T16:00:00Z"
    assert change["after"]["out_at"] == change["after"]["leaves_at"] == "2027-03-22T08:00:00Z"


@pytest.mark.parametrize(
    ("path", "code"),
    [
        ("/titles?page=0", (400, "malformed")),
        ("/titles?page=1.0", (400, "malformed")),
        ("/titles?page=1&page=2", (400, "malformed")),
        ("/titles?colour=red", (400, "malformed")),
        ("/titles?min_seconds=9&max_seconds=8", (422, "bad_range")),
        ("/titles?channel=Nobody", (422, "unknown_channel")),
        ("/titles?series=se_9", (422, "unknown_series")),
        ("/titles?state=gone", (400, "malformed")),
        ("/titles/ti_01", (404, "not_found")),
        ("/titles/ti_1/captions?from=100", (422, "bad_range")),
        ("/titles/ti_1/captions?from=5&to=5", (422, "bad_range")),
        ("/titles/ti_3/captions?from=500", (409, "not_out_yet")),
        ("/titles/ti_1/link?at=100", (422, "bad_range")),
        ("/titles/ti_1/link?at=-1", (400, "malformed")),
        ("/search", (400, "malformed")),
        ("/search?q=", (400, "malformed")),
        ("/search?q=...", (422, "bad_search")),
        ("/search?q=caf%E9", (400, "malformed")),
    ],
)
def test_what_cannot_be_asked(app: App, path: str, code: tuple[int, str]) -> None:
    assert code_of(app.api.get(path)) == code
    assert code_of(app.bare.get(path)) == (401, "not_signed_in")


def test_captions_that_touch_the_range(app: App) -> None:
    def starts(query: str) -> list[int]:
        found = app.api.get(f"/titles/ti_1/captions{query}").json()["captions"]
        return [one["start"] for one in found]

    assert starts("") == [5, 10]
    assert starts("?to=10") == [5]
    assert starts("?from=10&to=999") == [10]
    assert starts("?from=9&to=11") == [5, 10]
    assert starts("?to=5") == []


def broken(number: int, **changes: object) -> dict[str, Any]:
    """The small library with one title changed."""
    data = copy.deepcopy(SMALL)
    data["titles"][number - 1].update(changes)
    return data


@pytest.mark.parametrize(
    "data",
    [
        {},
        {**SMALL, "series": []},
        {**SMALL, "series": [*SMALL["series"], {"id": "se_2", "name": "Empty"}]},
        {**SMALL, "titles": [*SMALL["titles"], title(6, "Again", "one.mp4")]},
        {**SMALL, "places": [{"title": "ti_4", "at": 5, "on": "2027-03-11T12:00:00Z"}]},
        {**SMALL, "places": [{"title": "ti_1", "at": 5, "on": "2027-03-22T08:00:01Z"}]},
        {**SMALL, "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berln"}},
        broken(1, part=2),
        broken(1, part=None),
        broken(1, id="ti_2"),
        broken(1, id="ti_01"),
        broken(1, file="../one.mp4"),
        broken(1, kind="sound"),
        broken(1, title="\ud83d"),
        broken(1, title="two\nlines"),
        broken(1, made_on="2027-03-02"),
        broken(1, leaves_at="2027-03-01T13:00:00+01:00"),
        broken(1, chapters=[]),
        broken(1, chapters=[{"start": 1, "name": "Late"}]),
        broken(1, captions=[{"start": 99, "end": 101, "text": "Past the end"}]),
        broken(1, captions=[{"start": 9, "end": 9, "text": "No time"}]),
        broken(1, seconds=0),
        broken(1, colour="red"),
    ],
)
def test_a_reset_with_impossible_data_changes_nothing(app: App, data: dict[str, Any]) -> None:
    app.happen("watch", title="ti_1", at=5).raise_for_status()
    before = (app.changes(), app.api.get("/titles").json())
    assert app.controls.post("/reset", content=json.dumps(data), headers=JSON).is_client_error
    assert (app.changes(), app.api.get("/titles").json()) == before


def test_the_real_library(real: App) -> None:
    """What RULES.md says of the starting data."""
    found: list[dict[str, Any]] = []
    for page in (1, 2, 3):
        answer = real.api.get("/titles", params={"page": page}).json()
        assert answer["more"] == (page < 3)
        found += answer["titles"]
    states = [one["state"] for one in found]
    assert (len(found), states.count("coming"), states.count("left")) == (26, 3, 1)
    assert [one["kind"] for one in found].count("sound") == 3
    assert len({one["channel"] for one in found}) == 10
    series = real.api.get("/series").json()["series"]
    assert [(one["name"], len(one["parts"])) for one in series] == [
        ("From Hut to Hut", 4),
        ("Five Minutes of Piano", 3),
        ("The Year of the Pond", 3),
    ]
    assert entries(real) == [
        ("ti_9", 12, "stopped"),
        ("ti_11", 31, "stopped"),
        ("ti_19", 0, "next_part"),
        ("ti_21", 22, "stopped"),
        ("ti_17", 16, "stopped"),
        ("ti_26", 0, "next_part"),
        ("ti_2", 18, "stopped"),
        ("ti_22", 27, "stopped"),
        ("ti_8", 52, "stopped"),
    ]
    assert real.changes() == []
