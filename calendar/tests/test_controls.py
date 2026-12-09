"""The test controls: reset, the app's date, the changes since the start, and the shipped data."""

import json
from pathlib import Path

from calls import ANN, BEN, answer, body, cancel, change, good, listed, make, read, refused, seed
from conftest import App

WHEN = ("2027-03-25T10:00", "2027-03-25T11:00")
DATA = Path(__file__).parent.parent / "data" / "calendar.json"


def test_a_reset_brings_back_the_starting_data(app: App) -> None:
    """Test controls: events, request ids and webhooks all go."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN]))])
    start = read(app, "ev_1")
    make(app, *WHEN, request_id="r1")
    hook = {"url": "http://127.0.0.1:9/in", "token": "long-enough", "events": ["event.moved"]}
    made = good(app.api.post("/webhooks", json=hook))["id"]
    good(app.happen("move", event="ev_1", start="2027-03-25T12:00:00", end="2027-03-25T13:00:00"))
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN]))])
    assert app.changes() == []
    assert read(app, "ev_1") == start
    refused(app.api.get("/events/ev_2"), "not_found")
    refused(app.api.delete(f"/webhooks/{made}"), "not_found")
    assert make(app, *WHEN, title="Else", request_id="r1")["id"] == "ev_2"


def test_the_date_starts_on_22_march_and_can_be_moved(app: App) -> None:
    """Starting data: Monday 22 March 2027, 09:00 in Berlin."""
    assert good(app.controls.get("/health"))["now"] == "2027-03-22T08:00:00Z"
    good(app.controls.put("/time", json={"now": "2027-03-23T09:00:00+01:00"}))
    assert good(app.controls.get("/health"))["now"] == "2027-03-23T08:00:00Z"


def test_the_changes_hold_what_was_before_and_after(app: App) -> None:
    """What must always hold, 6."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN])), seed(ANN, body(*WHEN, people=[BEN]))])
    good(change(app, "ev_2", title="New"))
    answer(app, "ev_2", BEN, "yes")
    make(app, *WHEN)
    good(cancel(app, "ev_3"))
    changes = {one["id"]: one for one in app.changes()}
    assert set(changes) == {"ev_2", "ev_3"}
    assert (changes["ev_2"]["before"]["title"], changes["ev_2"]["after"]["title"]) == (
        "Talk",
        "New",
    )
    assert changes["ev_3"]["before"] is None
    assert changes["ev_3"]["after"]["status"] == "cancelled"


def test_reading_changes_nothing(app: App) -> None:
    """What must always hold, 6."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN]))])
    read(app, "ev_1")
    listed(app, "2027-03-20", "2027-04-20")
    good(app.api.get("/people"))
    assert app.changes() == []


def test_the_shipped_data_is_what_the_rules_describe(app: App) -> None:
    """Starting data."""
    app.controls.post("/reset", json=json.loads(DATA.read_text())).raise_for_status()
    people = good(app.api.get("/people"))["people"]
    assert len(people) == 8
    assert {one["time_zone"] for one in people} == {
        "Europe/Berlin",
        "Europe/London",
        "America/New_York",
        "Asia/Kolkata",
    }
    assert sorted(one["seats"] for one in good(app.api.get("/rooms"))["rooms"]) == [4, 8, 20]
    assert good(app.controls.get("/health"))["now"] == "2027-03-22T08:00:00Z"
    assert 35 <= len(json.loads(DATA.read_text())["events"]) <= 45
    assert listed(app, "2027-03-01", "2027-05-30")
