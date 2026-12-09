"""Free times: everyone named is free, at work, and the rooms free then are named."""

from typing import Any

import pytest
from calls import (
    ANN,
    BEN,
    BERLIN,
    CARA,
    DEV,
    begins,
    body,
    cancel,
    free,
    good,
    make,
    refused,
    reply,
    seed,
)
from conftest import SMALL, App, person

#: Thursday 25 March in Berlin: work is 08:00Z to 16:00Z.
DAY = ("2027-03-25T00:00:00+01:00", "2027-03-26T00:00:00+01:00")


def worker(zone: str, works_from: str, works_to: str, days: list[str]) -> dict[str, Any]:
    return {**person("kim", zone, works_from, works_to), "working_days": days}


def alone(app: App, kim: dict[str, Any]) -> None:
    """A calendar whose user is kim."""
    app.reset(user=kim["email"], people=[kim, *SMALL["people"]])


@pytest.mark.parametrize("minutes", [0, 14, 481, -15])
def test_a_length_outside_15_to_480_minutes_is_refused(app: App, minutes: int) -> None:
    """Rule 29."""
    given = {"people": [], "minutes": minutes, "from": DAY[0], "to": DAY[1]}
    refused(app.api.post("/free-times", json=given))


def test_the_shortest_and_the_longest_length_are_taken(app: App) -> None:
    """Rules 29 and 31: 480 minutes fill the whole working day."""
    assert len(free(app, [], 15, *DAY)["times"]) == 32
    assert begins(free(app, [], 480, *DAY)) == ["2027-03-25T08:00"]


def test_a_search_range_is_14_days_at_most(app: App) -> None:
    """Rule 29."""
    free(app, [], 60, "2027-04-01T00:00:00Z", "2027-04-15T00:00:00Z")
    given = {"people": [], "minutes": 60, "from": "2027-04-01T00:00:00Z"}
    over = {**given, "to": "2027-04-15T00:00:01Z"}
    refused(app.api.post("/free-times", json=over), "bad_range")
    back = {**given, "to": "2027-03-31T00:00:00Z"}
    refused(app.api.post("/free-times", json=back), "bad_range")
    bare = {**given, "to": "2027-04-02T00:00:00"}
    refused(app.api.post("/free-times", json=bare))


def test_the_user_is_always_included(app: App) -> None:
    """Rule 29."""
    make(app, "2027-03-25T09:00", "2027-03-25T16:00")
    assert begins(free(app, [BEN], 60, *DAY)) == ["2027-03-25T15:00"]


def test_naming_the_user_takes_no_second_seat(app: App) -> None:
    """Rules 29 and 33: ann and ben fit the two seats of small."""
    found = free(app, [ANN, BEN], 480, *DAY)
    assert found["times"][0]["rooms"] == ["small", "large"]


def test_an_unknown_person_is_refused_in_a_search(app: App) -> None:
    """Rule 29."""
    given = {"people": ["zed@test.example"], "minutes": 60, "from": DAY[0], "to": DAY[1]}
    refused(app.api.post("/free-times", json=given), "unknown_person")


@pytest.mark.parametrize(
    ("word", "busy"), [("waiting", True), ("maybe", True), ("yes", True), ("no", False)]
)
def test_only_a_no_makes_an_invited_person_free(app: App, word: str, busy: bool) -> None:
    """Rule 30: cara organises, so she is not searched."""
    event = body("2027-03-25T09:00", "2027-03-25T16:30", people=[BEN])
    given = {} if word == "waiting" else {BEN: word}
    app.reset(events=[seed(CARA, event, replies=given)])
    found = begins(free(app, [BEN], 480, *DAY))
    assert found == ([] if busy else ["2027-03-25T08:00"])


def test_an_organiser_is_busy_whatever_the_others_answer(app: App) -> None:
    """Rule 30."""
    event = body("2027-03-25T09:00", "2027-03-25T16:00", people=[ANN])
    app.reset(events=[seed(BEN, event, replies={ANN: "no"})])
    assert begins(free(app, [BEN], 60, *DAY)) == ["2027-03-25T15:00"]
    assert len(free(app, [], 60, *DAY)["times"]) == 29


def test_a_cancelled_event_makes_no_one_busy(app: App) -> None:
    """Rule 30: whole, or one repeat."""
    make(app, "2027-03-25T09:00", "2027-03-25T17:00")
    good(cancel(app, "ev_1"))
    daily = {"every": "day", "count": 2}
    make(app, "2027-03-24T09:00", "2027-03-24T17:00", repeat=daily)
    assert begins(free(app, [], 60, *DAY)) == []
    good(cancel(app, "ev_2_20270325T080000Z"))
    assert len(free(app, [], 60, *DAY)["times"]) == 29


def test_a_no_to_one_repeat_frees_that_one_only(app: App) -> None:
    """Rules 10 and 30."""
    daily = {"every": "day", "count": 2}
    event = body("2027-03-24T09:00", "2027-03-24T17:00", repeat=daily, people=[ANN])
    app.reset(events=[seed(BEN, event)])
    good(reply(app, "ev_1_20270325T080000Z", "no"))
    found = free(app, [], 480, "2027-03-24T00:00:00Z", "2027-03-26T00:00:00Z")
    assert begins(found) == ["2027-03-25T08:00"]


def test_a_person_taken_off_one_repeat_is_free_then(app: App) -> None:
    """Rules 10 and 30."""
    daily = {"every": "day", "count": 2}
    event = body("2027-03-24T09:00", "2027-03-24T17:00", repeat=daily, people=[ANN])
    single = {"repeat": "2027-03-25T09:00:00", "change": {"people": []}}
    app.reset(events=[seed(BEN, event, singles=[single])])
    found = free(app, [], 480, "2027-03-24T00:00:00Z", "2027-03-26T00:00:00Z")
    assert begins(found) == ["2027-03-25T08:00"]


def test_a_free_time_may_touch_a_busy_time(app: App) -> None:
    """Rules 2 and 30."""
    make(app, "2027-03-25T09:00", "2027-03-25T11:00")
    make(app, "2027-03-25T12:00", "2027-03-25T17:00")
    assert begins(free(app, [], 60, *DAY)) == ["2027-03-25T10:00"]


def test_an_event_from_the_day_before_keeps_a_person_busy(app: App) -> None:
    """Rule 30: it began before the range."""
    make(app, "2027-03-24T17:00", "2027-03-25T16:00")
    assert begins(free(app, [], 60, *DAY)) == ["2027-03-25T15:00"]


def test_free_times_lie_in_everyones_own_working_hours(app: App) -> None:
    """Rule 31: New York is five hours behind Berlin before 28 March and six after."""
    before = begins(free(app, [CARA], 60, *DAY))
    assert (before[0], before[-1], len(before)) == ("2027-03-25T13:00", "2027-03-25T15:00", 9)
    after = begins(free(app, [CARA], 60, "2027-04-01T00:00:00Z", "2027-04-02T00:00:00Z"))
    assert (after[0], after[-1], len(after)) == ("2027-04-01T13:00", "2027-04-01T14:00", 5)


def test_people_whose_hours_only_touch_have_no_free_time(app: App) -> None:
    """Rule 31: work in Bengaluru ends at 13:00Z, when it begins in New York."""
    assert free(app, [DEV, CARA], 15, *DAY) == {"times": [], "more": False}
    with_dev = begins(free(app, [DEV], 60, *DAY))
    assert (with_dev[0], with_dev[-1]) == ("2027-03-25T08:00", "2027-03-25T12:00")


def test_no_free_time_falls_on_a_day_off(app: App) -> None:
    """Rule 31: 27 and 28 March are a weekend."""
    found = free(app, [], 480, "2027-03-26T00:00:00+01:00", "2027-03-30T00:00:00+02:00")
    assert begins(found) == ["2027-03-26T08:00", "2027-03-29T07:00"]


def test_a_working_day_is_the_day_in_the_persons_own_zone(app: App) -> None:
    """Rule 31: Monday morning in Auckland is still Sunday in UTC."""
    alone(app, worker("Pacific/Auckland", "08:00", "16:00", ["monday"]))
    found = free(app, [], 480, "2027-03-20T00:00:00Z", "2027-03-27T00:00:00Z")
    assert begins(found) == ["2027-03-21T19:00"]


def test_a_working_night_is_shorter_in_spring_and_longer_in_autumn(app: App) -> None:
    """Rule 31: 01:00 to 05:00 lasts three hours on 28 March and five on 31 October."""
    alone(app, worker(BERLIN, "01:00", "05:00", ["sunday"]))
    spring = begins(free(app, [], 60, "2027-03-27T12:00:00Z", "2027-03-28T12:00:00Z"))
    assert (spring[0], spring[-1], len(spring)) == ("2027-03-28T00:00", "2027-03-28T02:00", 9)
    autumn = begins(free(app, [], 60, "2027-10-30T12:00:00Z", "2027-10-31T12:00:00Z"))
    assert (autumn[0], autumn[-1], len(autumn)) == ("2027-10-30T23:00", "2027-10-31T03:00", 17)


def test_free_times_start_on_a_quarter_of_an_hour(app: App) -> None:
    """Rule 32: whatever the range, the events or the working hours say."""
    found = free(app, [], 60, "2027-03-25T10:07:00+01:00", "2027-03-25T12:00:00+01:00")
    quarters = ["09:15", "09:30", "09:45", "10:00"]
    assert begins(found) == [f"2027-03-25T{quarter}" for quarter in quarters]
    make(app, "2027-03-25T09:00", "2027-03-25T15:50")
    assert begins(free(app, [], 60, *DAY)) == ["2027-03-25T15:00"]
    alone(app, worker(BERLIN, "09:10", "10:20", ["thursday"]))
    assert begins(free(app, [], 60, *DAY)) == ["2027-03-25T08:15"]


def test_a_free_time_ends_within_the_range_and_lasts_what_was_asked(app: App) -> None:
    """Rules 29 and 32."""
    found = free(app, [], 50, "2027-03-25T10:00:00+01:00", "2027-03-25T11:05:00+01:00")
    assert [(one["start_utc"], one["end_utc"]) for one in found["times"]] == [
        ("2027-03-25T09:00:00Z", "2027-03-25T09:50:00Z"),
        ("2027-03-25T09:15:00Z", "2027-03-25T10:05:00Z"),
    ]


def test_free_times_come_50_at_most_and_say_if_there_are_more(app: App) -> None:
    """Rule 32: a day has 32 quarters, so 13:30 on the next day closes the 50th."""
    exact = free(app, [], 15, DAY[0], "2027-03-26T13:30:00+01:00")
    assert (len(exact["times"]), exact["more"]) == (50, False)
    over = free(app, [], 15, DAY[0], "2027-03-26T13:45:00+01:00")
    assert (len(over["times"]), over["more"]) == (50, True)
    assert begins(over) == begins(exact) == sorted(begins(exact))


def test_each_free_time_lists_the_rooms_free_for_all_of_it(app: App) -> None:
    """Rule 33."""
    busy = [
        seed(CARA, body("2027-03-25T10:00", "2027-03-25T11:00", room="small")),
        seed(CARA, body("2027-03-25T10:30", "2027-03-25T11:30", room="large")),
    ]
    app.reset(events=busy)
    found = free(app, [], 30, "2027-03-25T09:30:00+01:00", "2027-03-25T12:00:00+01:00")
    assert [one["rooms"] for one in found["times"]] == [
        ["small", "large"],
        ["large"],
        ["large"],
        [],
        [],
        [],
        ["small"],
        ["small"],
        ["small", "large"],
    ]


def test_a_listed_room_has_a_seat_for_everyone(app: App) -> None:
    """Rule 33."""
    assert free(app, [BEN], 480, *DAY)["times"][0]["rooms"] == ["small", "large"]
    five = [*SMALL["people"], person("eve", BERLIN, "09:00", "17:00")]
    hours = {"time_zone": BERLIN, "works_from": "09:00", "works_to": "17:00"}
    same = [{**one, **hours} for one in five]
    app.reset(people=same)
    assert free(app, [BEN, CARA], 480, *DAY)["times"][0]["rooms"] == ["large"]
    assert free(app, [BEN, CARA, DEV], 480, *DAY)["times"][0]["rooms"] == ["large"]
    every = [BEN, CARA, DEV, "eve@test.example"]
    assert free(app, every, 480, *DAY)["times"][0]["rooms"] == []


def test_a_room_stays_taken_after_a_no_and_is_free_after_a_cancel(app: App) -> None:
    """Rules 18 and 33."""
    event = body("2027-03-25T09:00", "2027-03-25T17:00", room="small", people=[ANN])
    app.reset(events=[seed(BEN, event, replies={ANN: "no"})])
    assert free(app, [], 480, *DAY)["times"][0]["rooms"] == ["large"]
    app.reset(events=[seed(BEN, event, cancelled=True)])
    assert free(app, [], 480, *DAY)["times"][0]["rooms"] == ["small", "large"]


def test_a_search_books_nothing(app: App) -> None:
    """Operation 9."""
    free(app, [BEN], 60, *DAY)
    assert app.changes() == []
