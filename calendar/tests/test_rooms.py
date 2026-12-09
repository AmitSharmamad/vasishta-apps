"""Rooms: never booked twice, a seat for everyone, and free again when an event is cancelled."""

import json

import pytest
from calls import (
    ANN,
    BEN,
    CARA,
    DEV,
    NEW_YORK,
    answer,
    body,
    cancel,
    change,
    good,
    listed,
    make,
    read,
    refused,
    seed,
)
from conftest import App

DAILY = {"every": "day", "count": 3}


def test_a_room_held_by_an_event_the_user_cannot_see_is_taken(app: App) -> None:
    """Rules 15 and 19."""
    app.reset(events=[seed(BEN, body("2027-03-25T10:00", "2027-03-25T11:00", room="small"))])
    new = body("2027-03-25T10:30", "2027-03-25T11:30", room="small")
    refused(app.api.post("/events", json=new), "room_taken")
    make(app, "2027-03-25T10:30", "2027-03-25T11:30", room="large")


def test_a_move_into_a_taken_room_is_refused(app: App) -> None:
    """Rule 15: by time, by zone, or by room."""
    make(app, "2027-03-25T16:00", "2027-03-25T17:00", room="small")
    made = make(app, "2027-03-25T11:00", "2027-03-25T12:00", room="small")
    other = make(app, "2027-03-25T16:00", "2027-03-25T17:00", room="large")
    refused(change(app, made["id"], end="2027-03-25T16:01:00"), "room_taken")
    refused(change(app, made["id"], time_zone=NEW_YORK), "room_taken")
    refused(change(app, other["id"], room="small"), "room_taken")
    assert read(app, made["id"]) == made
    assert read(app, other["id"]) == other


def test_an_event_does_not_clash_with_itself(app: App) -> None:
    """Rule 15."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small")
    good(change(app, "ev_1", start="2027-03-25T10:30:00", end="2027-03-25T11:30:00"))
    make(app, "2027-03-26T10:00", "2027-03-26T11:00", room="small", repeat=DAILY)
    good(change(app, "ev_2", start="2027-03-26T10:30:00", end="2027-03-26T11:30:00"))


def test_two_repeats_of_one_series_cannot_share_the_room(app: App) -> None:
    """Rule 15."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", room="small", repeat=DAILY)
    when = {"start": "2027-03-25T10:30:00", "end": "2027-03-25T11:30:00"}
    refused(change(app, "ev_1_20270324T090000Z", **when), "room_taken")
    good(change(app, "ev_1_20270324T090000Z", room=None, **when))


def test_a_series_that_the_skipped_hour_pushes_into_itself_is_refused(app: App) -> None:
    """Rules 4 and 15: the repeat of the 28th moves to 03:30 and ends after the next begins."""
    new = body("2027-03-27T02:30", "2027-03-28T02:15", room="small", repeat=DAILY)
    refused(app.api.post("/events", json=new), "bad_time")
    new = body("2027-03-26T02:30", "2027-03-27T02:15", room="small", repeat={**DAILY, "count": 4})
    refused(app.api.post("/events", json=new), "room_taken")


def test_repeats_of_two_series_that_meet_once_clash(app: App) -> None:
    """Rule 16: every third day and every Thursday first meet on Thursday 8 April."""
    third = {"every": "day", "interval": 3, "count": 10}
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", room="small", repeat=third)
    weekly = {"every": "week", "count": 3}
    new = body("2027-03-25T10:00", "2027-03-25T11:00", room="small", repeat=weekly)
    details = json.dumps(refused(app.api.post("/events", json=new), "room_taken"))
    assert "2027-04-08T08:00:00Z" in details
    assert "2027-03-25" not in details
    assert "2027-04-01" not in details
    assert len(listed(app, "2027-03-20", "2027-05-30")) == 10
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small", repeat={**weekly, "count": 2})


def test_every_clashing_time_is_listed(app: App) -> None:
    """Rule 16."""
    daily = {"every": "day", "count": 60}
    make(app, "2027-04-01T10:00", "2027-04-01T11:00", room="small", repeat=daily)
    new = body("2027-04-01T10:00", "2027-04-01T11:00", room="small", repeat=daily)
    details = json.dumps(refused(app.api.post("/events", json=new), "room_taken"))
    for one in listed(app, "2027-04-01", "2027-06-30"):
        assert one["start_utc"] in details


def test_the_last_of_366_repeats_is_checked(app: App) -> None:
    """Rule 16."""
    make(app, "2028-03-24T10:00", "2028-03-24T11:00", room="small")
    long = {"every": "day", "count": 366}
    new = body("2027-03-25T10:30", "2027-03-25T11:00", room="small", repeat=long)
    details = json.dumps(refused(app.api.post("/events", json=new), "room_taken"))
    assert "2028-03-24" in details
    make(app, "2027-03-25T10:30", "2027-03-25T11:00", room="small", repeat={**long, "count": 365})


def test_a_series_clash_after_the_clock_change_is_found(app: App) -> None:
    """Rules 3 and 16: 15:00 in Berlin is 10:00 in New York, and 09:00 from 28 March."""
    weekly = {"every": "week", "count": 2}
    make(app, "2027-03-25T15:00", "2027-03-25T16:00", room="small", repeat=weekly)
    late = body("2027-04-01T09:00", "2027-04-01T10:00", time_zone=NEW_YORK, room="small")
    refused(app.api.post("/events", json=late), "room_taken")
    make(app, "2027-04-01T10:00", "2027-04-01T11:00", time_zone=NEW_YORK, room="small")


def test_a_series_room_change_looks_at_where_a_moved_repeat_is_now(app: App) -> None:
    """Rule 16."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    repeat = "ev_1_20270324T090000Z"
    good(change(app, repeat, start="2027-03-24T14:00:00", end="2027-03-24T15:00:00"))
    make(app, "2027-03-24T14:00", "2027-03-24T15:00", room="small")
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", room="large")
    refused(change(app, "ev_1", room="small"), "room_taken")
    assert read(app, "ev_1")["room"] is None
    good(change(app, "ev_1", room="large"))


def test_a_cancelled_repeat_needs_no_room(app: App) -> None:
    """Rules 16 and 18."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    good(cancel(app, "ev_1_20270324T090000Z"))
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", room="small")
    good(change(app, "ev_1", room="small"))


def test_a_room_needs_a_seat_for_the_organiser_and_everyone_invited(app: App) -> None:
    """Rule 17: small has 2 seats and large has 4."""
    when = ("2027-03-25T10:00", "2027-03-25T11:00")
    make(app, *when, room="small", people=[BEN])
    make(app, *when, room="large", people=[BEN, CARA, DEV])
    over = body("2027-03-26T10:00", "2027-03-26T11:00", room="small", people=[BEN, CARA])
    refused(app.api.post("/events", json=over), "room_too_small")


def test_a_change_of_people_or_room_is_held_to_the_seats(app: App) -> None:
    """Rule 17."""
    small = make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small", people=[BEN])
    large = make(app, "2027-03-26T10:00", "2027-03-26T11:00", room="large", people=[BEN, CARA])
    refused(change(app, small["id"], people=[BEN, CARA]), "room_too_small")
    refused(change(app, large["id"], room="small"), "room_too_small")
    assert read(app, small["id"]) == small
    assert read(app, large["id"]) == large
    good(change(app, large["id"], room="small", people=[CARA]))
    good(change(app, small["id"], room=None, people=[BEN, CARA, DEV]))


def test_a_person_who_answered_no_still_has_a_seat(app: App) -> None:
    """Rule 17."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small", people=[BEN])
    answer(app, "ev_1", BEN, "no")
    refused(change(app, "ev_1", people=[BEN, CARA]), "room_too_small")
    make(app, "2027-03-26T10:00", "2027-03-26T11:00", room="large", people=[BEN, CARA])
    answer(app, "ev_2", BEN, "no")
    refused(change(app, "ev_2", room="small"), "room_too_small")


def test_a_series_change_is_held_to_the_seats_of_each_repeat(app: App) -> None:
    """Rules 12 and 17: one repeat has its own people, another its own room."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    good(change(app, "ev_1_20270324T090000Z", people=[BEN, CARA]))
    refused(change(app, "ev_1", room="small"), "room_too_small")
    good(change(app, "ev_1_20270324T090000Z", people=[]))
    good(change(app, "ev_1_20270325T090000Z", room="small"))
    refused(change(app, "ev_1", people=[BEN, CARA]), "room_too_small")
    assert read(app, "ev_1")["people"] == []


def test_a_series_is_held_to_the_seats_when_every_repeat_was_cancelled_alone(app: App) -> None:
    """Rule 17: the series itself still reads as confirmed, with three people and two seats."""
    once = {"every": "day", "count": 1}
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=once, people=[BEN, CARA])
    good(cancel(app, "ev_1_20270323T090000Z"))
    assert read(app, "ev_1")["status"] == "confirmed"
    refused(change(app, "ev_1", room="small"), "room_too_small")


def test_a_series_is_held_to_the_seats_when_every_repeat_has_its_own_people(app: App) -> None:
    """Rule 17."""
    once = {"every": "day", "count": 1}
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=once, people=[BEN, CARA])
    good(change(app, "ev_1_20270323T090000Z", people=[]))
    refused(change(app, "ev_1", room="small"), "room_too_small")


def test_cancelling_frees_the_room(app: App) -> None:
    """Rule 18."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small")
    good(cancel(app, "ev_1"))
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small")


def test_cancelling_one_repeat_frees_the_room_for_that_one(app: App) -> None:
    """Rule 18."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", room="small", repeat=DAILY)
    good(cancel(app, "ev_1_20270324T090000Z"))
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", room="small")
    new = body("2027-03-25T10:00", "2027-03-25T11:00", room="small")
    refused(app.api.post("/events", json=new), "room_taken")


def test_an_answer_of_no_does_not_free_the_room(app: App) -> None:
    """Rule 18."""
    event = body("2027-03-25T10:00", "2027-03-25T11:00", room="small", people=[ANN])
    app.reset(events=[seed(BEN, event, replies={ANN: "no"})])
    new = body("2027-03-25T10:00", "2027-03-25T11:00", room="small")
    refused(app.api.post("/events", json=new), "room_taken")


@pytest.mark.parametrize("room", ["", "attic", "SMALL"])
def test_a_room_that_is_not_there_is_refused(app: App, room: str) -> None:
    """Errors: unknown_room."""
    new = body("2027-03-25T10:00", "2027-03-25T11:00", room=room)
    refused(app.api.post("/events", json=new), "unknown_room")
    make(app, "2027-03-25T10:00", "2027-03-25T11:00")
    refused(change(app, "ev_1", room=room), "unknown_room")


def test_the_rooms_are_listed_with_their_seats(app: App) -> None:
    """Operation 8."""
    rooms = good(app.api.get("/rooms"))["rooms"]
    assert {one["id"]: one["seats"] for one in rooms} == {"small": 2, "large": 4}
