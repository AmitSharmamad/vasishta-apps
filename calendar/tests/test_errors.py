"""Errors: one shape and one list of codes, whatever is sent."""

from typing import Any

import pytest
from calls import ANN, BEN, body, cancel, change, make, read, refused
from conftest import App

WHEN = ("2027-03-25T10:00", "2027-03-25T11:00")


@pytest.mark.parametrize(
    "fields",
    [
        {"start": "2027-03-25T10:00:00Z"},
        {"start": "2027-03-25T10:00:00+01:00"},
        {"start": "2027-02-30T10:00:00"},
        {"start": "tomorrow"},
        {"start": ""},
        {"end": "9999-12-31T23:59:59"},
        {"start": "0001-01-01T00:00:00", "end": "0001-01-01T00:30:00"},
        {"time_zone": "Mars/Base"},
        {"time_zone": ""},
        {"time_zone": "Europe"},
        {"time_zone": "../Europe/Berlin"},
        {"time_zone": "/etc/localtime"},
        {"time_zone": "Europe/Berlin\u0000"},
        {"time_zone": "+01:00"},
    ],
)
def test_a_time_that_cannot_be_read_is_refused(app: App, fields: dict[str, Any]) -> None:
    """Errors: bad_time."""
    refused(app.api.post("/events", json=body(*WHEN) | fields), "bad_time", "malformed")
    made = make(app, *WHEN)
    refused(change(app, "ev_1", **fields), "bad_time", "malformed")
    assert read(app, "ev_1") == made


def test_an_event_at_the_end_of_the_calendar_gets_an_answer(app: App) -> None:
    """Errors: taken or refused, never a crash."""
    last = body("9999-12-31T22:00", "9999-12-31T23:00")
    assert app.api.post("/events", json=last).status_code in (201, 400, 422)
    for repeat in ({"every": "day", "count": 3}, {"every": "month", "count": 3}):
        new = app.api.post("/events", json={**last, "repeat": repeat})
        assert new.status_code in (201, 400, 422)


@pytest.mark.parametrize("field", ["title", "start", "end", "time_zone"])
def test_a_missing_or_null_required_field_is_refused(app: App, field: str) -> None:
    """Errors: the title is required, and so are the times."""
    new = body(*WHEN)
    refused(app.api.post("/events", json={**new, field: None}), "malformed")
    del new[field]
    refused(app.api.post("/events", json=new), "malformed")
    made = make(app, *WHEN)
    refused(change(app, "ev_1", **{field: None}), "malformed", "bad_time")
    assert read(app, "ev_1") == made


def test_an_empty_title_is_refused(app: App) -> None:
    """Errors: the title is required."""
    refused(app.api.post("/events", json=body(*WHEN, title="")), "malformed")
    make(app, *WHEN)
    refused(change(app, "ev_1", title=""), "malformed")


@pytest.mark.parametrize(
    "fields", [{"title": 5}, {"people": BEN}, {"people": [5]}, {"room": 1}, {"repeat": "daily"}]
)
def test_a_value_of_the_wrong_type_is_refused(app: App, fields: dict[str, Any]) -> None:
    """Errors: malformed."""
    refused(app.api.post("/events", json=body(*WHEN) | fields), "malformed")


@pytest.mark.parametrize("sent", ["", "{", "[]", "null", '"text"', "\x00"])
def test_a_body_that_is_not_an_object_is_refused(app: App, sent: str) -> None:
    """Errors: malformed."""
    make(app, *WHEN)
    json_type = {"Content-Type": "application/json"}
    for method, path in (("POST", "/events"), ("PATCH", "/events/ev_1"), ("POST", "/free-times")):
        refused(app.api.request(method, path, content=sent, headers=json_type), "malformed")


@pytest.mark.parametrize(
    "event",
    ["ev_9", "ev_", "ev_1_", "ev_1_x", "ev_01", "EV_1", "ev_1_20270325T090000", "ev_-1", "ev_1 "],
)
def test_an_id_that_names_nothing_is_not_found(app: App, event: str) -> None:
    """Errors: not_found."""
    make(app, *WHEN, repeat={"every": "day", "count": 2})
    refused(app.api.get(f"/events/{event}"), "not_found")
    refused(change(app, event, title="X"), "not_found")
    refused(cancel(app, event), "not_found")


def test_a_path_that_is_not_there_has_the_same_error_shape(app: App) -> None:
    """Errors: every error has the one shape."""
    refused(app.api.get("/calendars"), "not_found")
    refused(app.api.delete("/webhooks/wh_9"), "not_found")


@pytest.mark.parametrize(
    "when",
    [
        {},
        {"from": "2027-03-25T00:00:00Z"},
        {"from": "x", "to": "y"},
        {"from": "0001-01-01T00:00:00+14:00", "to": "0001-01-02T00:00:00Z"},
        {"from": "9999-12-31T00:00:00Z", "to": "9999-12-31T23:59:59-12:00"},
        {"from": "2027-03-25T00:00:00Z", "to": "2027-03-26T00:00:00Z", "page": "two"},
    ],
)
def test_a_range_that_cannot_be_read_is_refused(app: App, when: dict[str, str]) -> None:
    """Errors: bad_range or malformed."""
    refused(app.api.get("/events", params=when), "bad_range", "malformed", "bad_time")


def test_a_huge_page_is_answered(app: App) -> None:
    """Errors: an empty page or a refusal, never a crash."""
    when = {"from": "2027-03-25T00:00:00Z", "to": "2027-03-26T00:00:00Z", "page": str(10**30)}
    assert app.api.get("/events", params=when).status_code in (200, 400, 422)


def test_the_message_says_what_to_give(app: App) -> None:
    """Errors: the message names the value that is wrong."""
    for fields, word in (
        ({"people": ["zed@test.example"]}, "zed@test.example"),
        ({"room": "attic"}, "attic"),
        ({"time_zone": "Mars/Base"}, "Mars/Base"),
    ):
        sent = app.api.post("/events", json=body(*WHEN) | fields)
        assert word in sent.json()["error"]["message"]


def test_the_user_is_ann(app: App) -> None:
    """An event: the organiser is the signed-in user."""
    assert make(app, *WHEN)["organiser"] == ANN
