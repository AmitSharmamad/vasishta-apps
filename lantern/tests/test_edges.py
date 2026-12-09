"""Cases at the edges that RULES.md names: years in UTC, encoded paths, and signs in a search."""

import copy
import json
from pathlib import Path

import pytest
from calls import refused, sent
from conftest import SMALL, App, started, title

from app.words import words


@pytest.mark.parametrize(
    "now",
    ["2998-12-31T23:30:00-05:00", "0001-01-01T00:00:00+14:00", "9999-12-31T23:59:59-14:00"],
)
def test_rule_2_the_year_counts_in_utc(app: App, now: str) -> None:
    refused(app.time(now), "malformed")
    assert app.time("2999-01-01T00:30:00+01:00").json() == {"now": "2998-12-31T23:30:00Z"}


@pytest.mark.parametrize(
    ("local", "time_zone"),
    [("2998-12-31T23:30:00", "America/New_York"), ("1971-01-01T00:30:00", "Europe/Berlin")],
)
def test_rule_2_the_datas_own_date_counts_in_utc_too(app: App, local: str, time_zone: str) -> None:
    now = {"local": local, "time_zone": time_zone}
    answer = app.controls.post("/reset", json={**SMALL, "titles": [], "series": [], "now": now})
    refused(answer, "malformed")


def test_the_largest_values_taken_outlive_a_restart(tmp_path: Path, media: Path) -> None:
    largest = title(999_999_999, "x" * 1000, "one.mp4", seconds=10**30, made_on="0001-01-01")
    data = {**SMALL, "titles": [largest], "series": []}
    with started(tmp_path / "kept.db", media, copy.deepcopy(SMALL), "http://x") as app:
        app.controls.post("/reset", json=data).raise_for_status()
        app.happen("watch", title="ti_999999999", at=10**29).raise_for_status()
        before = app.api.get("/continue").json()
    with started(tmp_path / "kept.db", media, copy.deepcopy(SMALL), "http://x") as app:
        assert app.api.get("/continue").json() == before


@pytest.mark.parametrize(
    ("target", "status", "code"),
    [
        ("/media/%FF", 400, "malformed"),
        ("/nothing/%FF", 400, "malformed"),
        ("/media/x%2Fy", 403, "bad_link"),
        ("/nothing%2Fti_1", 404, "not_found"),
        ("/titles%0A", 404, "not_found"),
        ("/titles/ti_1/link%0A", 404, "not_found"),
    ],
)
def test_rule_39_encoded_paths(real: App, target: str, status: int, code: str) -> None:
    answer, body = sent(real, target)
    assert (answer.status, json.loads(body)["error"]["code"]) == (status, code)


def test_rule_39_another_encoded_character_is_that_character(real: App) -> None:
    assert sent(real, "/%74itles/ti%5F1")[1] == sent(real, "/titles/ti_1")[1]


def test_rule_40_no_sign_in_comes_before_no_such_path(app: App) -> None:
    for method, path in (("GET", "/nothing"), ("POST", "/titles"), ("GET", "/media%2Fti_1.mp4")):
        refused(app.bare.request(method, path), "not_signed_in")


def test_a_percent_sign_in_a_body_is_only_text(app: App) -> None:
    refused(app.happen("come_out", title="%FF"), "not_found")


@pytest.mark.parametrize(
    ("given", "named"),
    [
        ({"name": "watch", "title": "ti_1", "at": "5"}, "watch.at: "),
        ({"name": "expire_tokens", "title": "ti_1"}, "expire_tokens.title: "),
        ({"name": "rain"}, "'revoke_sign_in'"),
    ],
)
def test_a_bad_happening_is_told_what_is_wrong_with_it(
    app: App, given: dict[str, object], named: str
) -> None:
    answer = app.controls.post("/happen", json=given)
    refused(answer, "malformed")
    assert named in answer.json()["error"]["message"]


def test_the_api_file_says_that_pages_start_at_1(app: App) -> None:
    paths = app.bare.get("/openapi.json").json()["paths"]
    for path in ("/titles", "/search"):
        (page,) = [one for one in paths[path]["get"]["parameters"] if one["name"] == "page"]
        assert page["schema"] == {"type": "integer", "minimum": 1, "default": 1, "title": "Page"}


def test_a_token_ends_at_its_exact_second(app: App) -> None:
    app.clock.at += 3599
    assert app.api.get("/titles").status_code == 200
    app.clock.at += 1
    refused(app.api.get("/titles"), "not_signed_in")


def test_rule_23_signs_that_stand_for_letters_or_digits() -> None:
    assert words("m² ™ ½") == {"m2", "tm", "1", "2"}
