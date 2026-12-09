"""Requests: sent twice, refused, or carrying a field the operation does not know."""

from typing import Any

import pytest
from calls import ANN, BEN, body, cancel, change, good, listed, make, read, refused, seed
from conftest import App

WHEN = ("2027-03-25T10:00", "2027-03-25T11:00")
HOOK = {"url": "http://127.0.0.1:9/in", "token": "long-enough", "events": ["event.moved"]}
SEARCH = {
    "people": [],
    "minutes": 60,
    "from": "2027-03-25T00:00:00Z",
    "to": "2027-03-26T00:00:00Z",
}


def test_the_same_request_id_and_body_creates_one_event(app: App) -> None:
    """Rule 34: the room it booked itself is no clash."""
    new = body(*WHEN, room="small", people=[BEN], request_id="r1")
    first = good(app.api.post("/events", json=new))
    turned = dict(reversed(new.items()))
    assert good(app.api.post("/events", json=turned))["id"] == first["id"]
    assert len(listed(app, "2027-03-25", "2027-03-26")) == 1
    assert len(app.changes()) == 1


def test_the_same_request_id_with_another_body_is_refused(app: App) -> None:
    """Rule 34."""
    good(app.api.post("/events", json=body(*WHEN, request_id="r1")))
    for other in ({"title": "Else"}, {"people": [BEN]}, {"notes": "more"}):
        again = app.api.post("/events", json=body(*WHEN, request_id="r1", **other))
        refused(again, "request_id_used")
    assert len(listed(app, "2027-03-25", "2027-03-26")) == 1


def test_bodies_without_a_request_id_or_with_another_create_again(app: App) -> None:
    """Rule 34."""
    for more in ({}, {}, {"request_id": "r1"}, {"request_id": "r2"}):
        good(app.api.post("/events", json=body(*WHEN, **more)))
    assert len(listed(app, "2027-03-25", "2027-03-26")) == 4


def test_a_request_id_gives_back_the_event_after_it_was_changed_or_cancelled(app: App) -> None:
    """Rule 34."""
    new = body(*WHEN, request_id="r1")
    good(app.api.post("/events", json=new))
    good(change(app, "ev_1", title="Later"))
    assert good(app.api.post("/events", json=new))["id"] == "ev_1"
    good(cancel(app, "ev_1"))
    assert good(app.api.post("/events", json=new))["id"] == "ev_1"
    assert listed(app, "2027-03-25", "2027-03-26") == []
    assert read(app, "ev_1")["title"] == "Later"


def test_a_refused_request_does_not_use_up_its_id(app: App) -> None:
    """Rules 34 and 35."""
    make(app, *WHEN, room="small")
    refused(app.api.post("/events", json=body(*WHEN, room="small", request_id="r1")), "room_taken")
    made = good(app.api.post("/events", json=body(*WHEN, room="large", request_id="r1")))
    assert made["id"] == "ev_2"


@pytest.mark.parametrize(
    "fields",
    [
        {"title": "X", "end": "2027-03-23T09:00:00"},
        {"title": "X", "people": ["zed@test.example"]},
        {"title": "X", "room": "attic"},
        {"title": "X", "room": "large"},
        {"title": "X", "room": "small", "people": [BEN, "cara@test.example"]},
        {"title": "X", "repeat": {"every": "day"}},
        {"title": "X", "colour": "red"},
        {"title": "X", "time_zone": "Mars/Base"},
    ],
)
def test_a_refused_change_leaves_everything_as_it_was(app: App, fields: dict[str, Any]) -> None:
    """Rule 35: the series has one repeat changed alone and one cancelled."""
    taken = body("2027-03-24T10:00", "2027-03-24T11:00", room="large")
    app.reset(events=[seed(BEN, taken)])
    daily = {"every": "day", "count": 3}
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=daily, people=[BEN])
    good(change(app, "ev_2_20270324T090000Z", notes="Own"))
    good(cancel(app, "ev_2_20270325T090000Z"))
    before = (app.changes(), listed(app, "2027-03-20", "2027-04-10"), read(app, "ev_2"))
    refused(change(app, "ev_2", **fields))
    refused(change(app, "ev_2_20270324T090000Z", **fields))
    assert (app.changes(), listed(app, "2027-03-20", "2027-04-10"), read(app, "ev_2")) == before


def test_a_refused_new_event_leaves_no_gap_and_no_change(app: App) -> None:
    """Rule 35."""
    refused(app.api.post("/events", json=body(*WHEN, room="attic")), "unknown_room")
    assert app.changes() == []
    assert make(app, *WHEN)["id"] == "ev_1"


@pytest.mark.parametrize(
    ("path", "given"),
    [
        ("/events", body(*WHEN, colour="red")),
        ("/events", body(*WHEN, organiser=BEN)),
        ("/events", body(*WHEN, repeat={"every": "day", "count": 2, "on": "monday"})),
        ("/events/ev_1/reply", {"reply": "yes", "comment": "late"}),
        ("/free-times", {**SEARCH, "room": "small"}),
        ("/webhooks", {**HOOK, "secret": "x"}),
    ],
)
def test_an_unknown_field_in_a_body_is_refused(app: App, path: str, given: dict[str, Any]) -> None:
    """Rule 36."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN]))])
    refused(app.api.post(path, json=given), "malformed")
    assert app.changes() == []


@pytest.mark.parametrize("field", ["id", "status", "organiser", "request_id", "start_utc"])
def test_a_field_that_cannot_be_changed_is_refused(app: App, field: str) -> None:
    """Rule 36."""
    made = make(app, *WHEN)
    refused(change(app, "ev_1", title="X", **{field: "x"}), "malformed")
    assert read(app, "ev_1") == made


def test_a_field_given_to_cancel_is_refused(app: App) -> None:
    """Rule 36: cancel knows no fields."""
    make(app, *WHEN)
    refused(app.api.post("/events/ev_1/cancel", json={"reason": "ill"}), "malformed")
    assert read(app, "ev_1")["status"] == "confirmed"


@pytest.mark.parametrize(
    "path",
    [
        "/events?from=2027-03-25T00:00:00Z&to=2027-03-26T00:00:00Z&title=Talk",
        "/events/ev_1?fields=title",
        "/people?name=Ben",
        "/rooms?seats=4",
    ],
)
def test_an_unknown_field_in_the_address_is_refused(app: App, path: str) -> None:
    """Rule 36."""
    make(app, *WHEN)
    refused(app.api.get(path), "malformed")
