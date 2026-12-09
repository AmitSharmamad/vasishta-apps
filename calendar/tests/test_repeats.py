"""Repeats: how they end, where they fall, and what a change to one or to all does."""

from typing import Any

import pytest
from calls import (
    ANN,
    BEN,
    CARA,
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
    replies,
    seed,
    starts,
)
from conftest import App

DAILY = {"every": "day", "count": 3}
SECOND = "ev_1_20270324T090000Z"
THIRD = "ev_1_20270325T090000Z"


def daily(app: App, **more: object) -> dict[str, Any]:
    """Three days from Tuesday 23 March, 10:00 to 11:00."""
    return make(app, "2027-03-23T10:00", "2027-03-23T11:00", **{"repeat": DAILY, **more})


def days(app: App, start: str, end: str) -> list[str]:
    return [one.partition("T")[0] for one in starts(listed(app, start, end))]


@pytest.mark.parametrize(
    "repeat",
    [
        {"every": "day"},
        {"every": "day", "count": 2, "until": "2027-03-30"},
        {"every": "day", "count": 367},
        {"every": "day", "until": "2028-03-25"},
        {"every": "day", "until": "2027-03-24"},
        {"every": "day", "until": "not a day"},
        {"every": "week", "count": 2, "weekdays": ["friday"]},
        {"every": "week", "count": 2, "weekdays": []},
        {"every": "day", "count": 2, "weekdays": ["thursday"]},
        {"every": "month", "count": 2, "weekdays": ["thursday"]},
    ],
)
def test_a_repeat_that_breaks_the_rules_is_refused(app: App, repeat: dict[str, Any]) -> None:
    """Rules 7 and 8: from Thursday 25 March 2027."""
    new = body("2027-03-25T10:00", "2027-03-25T11:00", repeat=repeat)
    refused(app.api.post("/events", json=new), "bad_repeat")


@pytest.mark.parametrize(
    "repeat",
    [
        {"every": "day", "count": 0},
        {"every": "day", "count": -1},
        {"every": "day", "count": 2, "interval": 0},
        {"every": "day", "count": 2, "interval": 13},
        {"every": "year", "count": 2},
        {"every": "week", "count": 2, "weekdays": ["someday"]},
    ],
)
def test_a_repeat_with_a_value_out_of_its_list_is_refused(app: App, repeat: dict[str, Any]) -> None:
    """Rule 7."""
    new = body("2027-03-25T10:00", "2027-03-25T11:00", repeat=repeat)
    refused(app.api.post("/events", json=new), "bad_repeat", "malformed")


@pytest.mark.parametrize("ends", [{"count": 366}, {"until": "2028-03-24"}])
def test_366_repeats_are_allowed(app: App, ends: dict[str, Any]) -> None:
    """Rule 7: 25 March 2027 to 24 March 2028 is 366 days, since 2028 has a 29 February."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat={"every": "day", **ends})
    assert days(app, "2028-03-20", "2028-04-20")[-1] == "2028-03-24"


def test_the_day_of_until_is_included_in_the_events_zone(app: App) -> None:
    """Rule 7: 22:00 in New York on the 26th is already the 27th in UTC."""
    repeat = {"every": "day", "until": "2027-03-26"}
    make(app, "2027-03-25T22:00", "2027-03-25T23:00", time_zone=NEW_YORK, repeat=repeat)
    assert days(app, "2027-03-20", "2027-04-20") == ["2027-03-25", "2027-03-26"]


def test_until_does_not_reach_into_the_next_local_day(app: App) -> None:
    """Rule 7: 00:30 in Berlin on the 27th is still the 26th in UTC."""
    repeat = {"every": "day", "until": "2027-03-26"}
    make(app, "2027-03-25T00:30", "2027-03-25T01:00", repeat=repeat)
    assert days(app, "2027-03-20", "2027-04-20") == ["2027-03-25", "2027-03-26"]


def test_until_on_the_first_day_gives_one_repeat(app: App) -> None:
    """Rule 7."""
    repeat = {"every": "day", "until": "2027-03-25"}
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat=repeat)
    assert days(app, "2027-03-20", "2027-04-20") == ["2027-03-25"]


def test_weekdays_and_interval_choose_the_days(app: App) -> None:
    """Rule 8: every second week on Monday and Wednesday, from a Wednesday."""
    repeat = {"every": "week", "interval": 2, "weekdays": ["wednesday", "monday"], "count": 4}
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", repeat=repeat)
    expected = ["2027-03-24", "2027-04-05", "2027-04-07", "2027-04-19"]
    assert days(app, "2027-03-20", "2027-05-30") == expected


def test_a_weekly_repeat_without_weekdays_falls_on_the_day_of_start(app: App) -> None:
    """Rule 8."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat={"every": "week", "count": 3})
    assert days(app, "2027-03-20", "2027-05-30") == ["2027-03-25", "2027-04-01", "2027-04-08"]


def test_every_third_day_steps_over_the_days_between(app: App) -> None:
    """Rule 7: interval."""
    repeat = {"every": "day", "interval": 3, "until": "2027-04-01"}
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat=repeat)
    assert days(app, "2027-03-20", "2027-05-30") == ["2027-03-25", "2027-03-28", "2027-03-31"]


def test_a_series_moved_to_a_day_outside_its_weekdays_is_refused(app: App) -> None:
    """Rule 8."""
    repeat = {"every": "week", "weekdays": ["monday", "thursday"], "count": 3}
    made = make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat=repeat)
    moved = change(app, "ev_1", start="2027-03-26T10:00:00", end="2027-03-26T11:00:00")
    refused(moved, "bad_repeat")
    assert read(app, "ev_1") == made


def test_a_month_without_the_day_is_skipped_and_not_counted(app: App) -> None:
    """Rule 9."""
    make(app, "2027-03-31T10:00", "2027-03-31T11:00", repeat={"every": "month", "count": 3})
    seen = days(app, "2027-03-20", "2027-06-20") + days(app, "2027-06-20", "2027-09-20")
    assert seen == ["2027-03-31", "2027-05-31", "2027-07-31"]


def test_every_second_month_skips_months_without_the_day(app: App) -> None:
    """Rule 9: after December come February, April and June, all without a 31st."""
    repeat = {"every": "month", "interval": 2, "count": 4}
    make(app, "2027-08-31T10:00", "2027-08-31T11:00", repeat=repeat)
    late = days(app, "2027-12-01", "2028-02-20") + days(app, "2028-02-20", "2028-05-20")
    assert late == ["2027-12-31"]
    assert days(app, "2028-05-20", "2028-07-31") == []
    assert days(app, "2028-08-01", "2028-09-30") == ["2028-08-31"]


def test_29_february_every_12_months_falls_in_leap_years(app: App) -> None:
    """Rule 9."""
    repeat = {"every": "month", "interval": 12, "count": 2}
    make(app, "2028-02-29T10:00", "2028-02-29T11:00", repeat=repeat)
    assert days(app, "2029-02-01", "2029-04-01") == []
    assert days(app, "2032-02-01", "2032-04-01") == ["2032-02-29"]


def test_a_monthly_repeat_in_the_skipped_hour_stays_on_its_day_after_it(app: App) -> None:
    """Rules 4 and 9."""
    make(app, "2027-02-28T02:30", "2027-02-28T03:00", repeat={"every": "month", "count": 3})
    expected = ["2027-02-28T02:30:00", "2027-03-28T03:30:00", "2027-04-28T02:30:00"]
    assert starts(listed(app, "2027-02-20", "2027-05-10")) == expected


def test_a_change_on_one_repeat_touches_that_one_only(app: App) -> None:
    """Rule 10."""
    made = daily(app)
    good(change(app, SECOND, title="Other", notes="Only here"))
    seen = listed(app, "2027-03-22", "2027-03-30")
    assert [one["title"] for one in seen] == ["Talk", "Other", "Talk"]
    assert read(app, "ev_1") == made


def test_a_change_on_the_series_touches_past_repeats_too(app: App) -> None:
    """Rule 10: the app's date is 22 March."""
    make(app, "2027-03-15T10:00", "2027-03-15T11:00", repeat={"every": "week", "count": 3})
    good(change(app, "ev_1", title="All"))
    seen = listed(app, "2027-03-01", "2027-04-30")
    assert [one["title"] for one in seen] == ["All", "All", "All"]
    good(cancel(app, "ev_1"))
    assert listed(app, "2027-03-01", "2027-04-30") == []


def test_an_id_that_names_no_repeat_is_not_found(app: App) -> None:
    """Rule 10."""
    daily(app)
    make(app, "2027-03-23T10:00", "2027-03-23T11:00")
    for event in ("ev_1_20270323T100000Z", "ev_1_20270326T090000Z", "ev_2_20270323T090000Z"):
        refused(app.api.get(f"/events/{event}"), "not_found")
        refused(change(app, event, title="X"), "not_found")
        refused(cancel(app, event), "not_found")


def test_a_moved_repeat_keeps_its_id(app: App) -> None:
    """Rule 11."""
    daily(app)
    for hour in ("14", "16"):
        when = {"start": f"2027-03-24T{hour}:00:00", "end": f"2027-03-24T{hour}:30:00"}
        moved = good(change(app, SECOND, **when))
        assert (moved["id"], moved["start"]) == (SECOND, when["start"])
        assert read(app, SECOND)["start"] == when["start"]
    refused(app.api.get("/events/ev_1_20270324T130000Z"), "not_found")
    assert SECOND in [one["id"] for one in listed(app, "2027-03-24", "2027-03-25")]


def test_a_repeat_moved_onto_the_place_of_another_leaves_both_readable(app: App) -> None:
    """Rule 11."""
    daily(app)
    good(change(app, SECOND, start="2027-03-25T10:00:00", end="2027-03-25T11:00:00"))
    seen = [one["id"] for one in listed(app, "2027-03-25", "2027-03-26")]
    assert seen == [SECOND, THIRD]


def test_one_repeat_can_have_its_own_zone(app: App) -> None:
    """Rules 10 and 11."""
    daily(app)
    moved = good(change(app, SECOND, time_zone=NEW_YORK))
    assert (moved["id"], moved["start_utc"]) == (SECOND, "2027-03-24T14:00:00Z")
    assert read(app, THIRD)["start_utc"] == "2027-03-25T09:00:00Z"


def test_a_series_change_leaves_a_field_changed_alone(app: App) -> None:
    """Rule 12: field by field."""
    daily(app, people=[BEN])
    good(change(app, SECOND, title="Own"))
    good(change(app, THIRD, notes="Own", people=[CARA], room="large"))
    good(change(app, "ev_1", title="All", notes="All", people=[], room="small"))
    second, third = read(app, SECOND), read(app, THIRD)
    assert (second["title"], second["notes"], second["room"]) == ("Own", "All", "small")
    assert second["people"] == []
    assert (third["title"], third["notes"], third["room"]) == ("All", "Own", "large")
    assert replies(third) == {CARA: "waiting"}


def test_a_series_change_of_title_keeps_a_moved_and_a_cancelled_repeat(app: App) -> None:
    """Rule 12."""
    daily(app)
    good(change(app, SECOND, start="2027-03-24T14:00:00", end="2027-03-24T15:00:00"))
    good(cancel(app, THIRD))
    changed = good(change(app, "ev_1", title="All"))
    assert changed["dropped"] == []
    second = read(app, SECOND)
    assert (second["title"], second["start"]) == ("All", "2027-03-24T14:00:00")
    assert read(app, THIRD)["status"] == "cancelled"


def test_a_room_taken_off_one_repeat_stays_off(app: App) -> None:
    """Rule 12: none is a value too."""
    daily(app, room="small")
    good(change(app, SECOND, room=None))
    good(change(app, "ev_1", room="large"))
    assert [one["room"] for one in listed(app, "2027-03-22", "2027-03-30")] == [
        "large",
        None,
        "large",
    ]


@pytest.mark.parametrize(
    "fields",
    [
        {"start": "2027-03-23T09:00:00"},
        {"end": "2027-03-23T12:00:00"},
        {"time_zone": NEW_YORK},
        {"repeat": {"every": "day", "count": 5}},
        {"repeat": None},
    ],
)
def test_a_new_time_or_repeat_for_the_series_drops_single_changes(
    app: App, fields: dict[str, Any]
) -> None:
    """Rule 13."""
    daily(app)
    good(change(app, SECOND, title="Own"))
    good(cancel(app, THIRD))
    changed = good(change(app, "ev_1", **fields))
    dropped = sorted((one["id"], one["was"]) for one in changed["dropped"])
    assert dropped == [(SECOND, "changed"), (THIRD, "cancelled")]
    expected = 1 if fields.get("repeat", DAILY) is None else fields.get("repeat", DAILY)["count"]
    seen = listed(app, "2027-03-22", "2027-03-30")
    assert [one["title"] for one in seen] == ["Talk"] * expected


def test_a_rebuilt_series_has_ids_by_its_new_times(app: App) -> None:
    """Rules 11 and 13."""
    daily(app)
    good(change(app, "ev_1", start="2027-03-23T12:00:00", end="2027-03-23T13:00:00"))
    refused(app.api.get(f"/events/{SECOND}"), "not_found")
    assert read(app, "ev_1_20270324T110000Z")["start"] == "2027-03-24T12:00:00"


def test_nothing_is_dropped_when_nothing_was_single(app: App) -> None:
    """Rule 13."""
    daily(app)
    assert good(change(app, "ev_1", end="2027-03-23T12:00:00"))["dropped"] == []


def test_a_single_event_can_start_repeating(app: App) -> None:
    """Rule 13: the event keeps its id."""
    made = make(app, "2027-03-23T10:00", "2027-03-23T11:00")
    good(change(app, made["id"], repeat=DAILY))
    assert len(listed(app, "2027-03-22", "2027-03-30")) == 3


def test_a_series_change_is_refused_when_a_dropped_cancellation_would_clash(app: App) -> None:
    """Rules 13 and 16: the cancelled repeat would come back into a room booked since."""
    daily(app, room="small")
    good(cancel(app, SECOND))
    make(app, "2027-03-24T10:00", "2027-03-24T11:00", room="small")
    refused(change(app, "ev_1", repeat={"every": "day", "count": 2}), "room_taken")
    assert read(app, SECOND)["status"] == "cancelled"
    assert len(listed(app, "2027-03-22", "2027-03-30")) == 3


@pytest.mark.parametrize("repeat", [{"every": "day", "count": 2}, None])
def test_repeat_cannot_be_changed_on_one_repeat(app: App, repeat: dict[str, Any] | None) -> None:
    """Rule 14."""
    daily(app)
    before = read(app, SECOND)
    refused(change(app, SECOND, repeat=repeat, title="X"), "bad_repeat", "malformed")
    assert read(app, SECOND) == before


def test_a_series_reads_as_a_whole_and_its_repeats_name_it(app: App) -> None:
    """Operation 2."""
    daily(app)
    series, repeat = read(app, "ev_1"), read(app, SECOND)
    assert (series["id"], series["series_id"], series["repeat"]["count"]) == ("ev_1", None, 3)
    assert (repeat["series_id"], repeat["repeat"]) == ("ev_1", None)


def test_starting_data_with_single_changes_reads_like_changes_made_by_calls(app: App) -> None:
    """Rules 11 and 12."""
    event = body("2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY, people=[ANN, CARA])
    moved = {"start": "2027-03-24T14:00:00", "end": "2027-03-24T15:00:00"}
    singles = [
        {"repeat": "2027-03-24T10:00:00", "change": moved, "replies": {CARA: "no"}},
        {"repeat": "2027-03-25T10:00:00", "cancelled": True},
    ]
    app.reset(events=[seed(BEN, event, replies={CARA: "yes"}, singles=singles)])
    assert replies(read(app, "ev_1_20270323T090000Z")) == {ANN: "waiting", CARA: "yes"}
    assert read(app, SECOND)["start"] == "2027-03-24T14:00:00"
    assert replies(read(app, SECOND)) == {ANN: "waiting", CARA: "no"}
    assert read(app, THIRD)["status"] == "cancelled"
    answer(app, "ev_1", CARA, "maybe")
    assert replies(read(app, SECOND))[CARA] == "maybe"
