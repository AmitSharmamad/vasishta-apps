"""The app stands up: a signed-in user finds a moment, gets its link, and the link opens."""

import copy
from pathlib import Path

import pytest
from conftest import BYTES, SMALL, App, started
from fastapi.testclient import TestClient

from app.book import Book


def test_a_moment_is_found_and_its_link_opens(app: App) -> None:
    hit = app.api.get("/search", params={"q": "CAFE uber"}).json()["hits"][0]
    assert (hit["title"]["id"], hit["found_in"]) == ("ti_1", ["captions"])
    assert hit["moments"] == [{"start": 5, "end": 10, "text": "Über den Café."}]
    link = app.link("ti_1", at=5)
    assert link["media_url"].endswith("#t=5")
    assert app.bare.get(link["media_url"]).content == BYTES["one.mp4"]
    assert "Über den Café." in app.bare.get(link["captions_url"]).text
    assert app.changes() == []
    spec = app.bare.get("/openapi.json").json()
    assert spec["openapi"].startswith("3.1")
    assert spec["servers"] == [{"url": "http://127.0.0.1:4113"}]
    assert len([m for path in spec["paths"].values() for m in path]) == 7


def test_what_happened_outlives_a_restart(tmp_path: Path, media: Path) -> None:
    kept = tmp_path / "kept.db"
    with started(kept, media, copy.deepcopy(SMALL), "http://127.0.0.1:4113") as app:
        app.time("2027-03-23T09:00:00+01:00").raise_for_status()
        app.happen("watch", title="ti_1", at=95).raise_for_status()
        app.happen("come_out", title="ti_3").raise_for_status()
        before = (app.changes(), app.api.get("/continue").json(), app.link("ti_3"))
    with started(kept, media, copy.deepcopy(SMALL), "http://127.0.0.1:4113") as app:
        assert (app.changes(), app.api.get("/continue").json(), app.link("ti_3")) == before
        assert app.controls.get("/health").json() == {"now": "2027-03-23T08:00:00Z"}
        assert app.controls.post("/reset").json() == {"now": "2027-03-22T08:00:00Z"}
        assert app.changes() == []


def test_the_date_of_an_answer_is_the_apps_own_time(app: App) -> None:
    app.controls.put("/time", json={"now": "2027-03-23T09:00:00+01:00"}).raise_for_status()
    for client in (app.api, app.bare):
        assert client.get("/titles").headers.get_list("date") == ["Tue, 23 Mar 2027 08:00:00 GMT"]


def test_a_fault_of_the_app_is_dated_too(app: App, monkeypatch: pytest.MonkeyPatch) -> None:
    def broken(*given: object) -> None:
        raise OSError("the disk is away")

    monkeypatch.setattr(Book, "all_series", broken)
    answer = TestClient(app.served, raise_server_exceptions=False).get(
        "/series", headers=app.api.headers
    )
    assert answer.status_code == 500
    assert answer.json()["error"]["code"] == "failed"
    assert answer.headers.get_list("date") == ["Mon, 22 Mar 2027 08:00:00 GMT"]
