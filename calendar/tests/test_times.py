"""Times: length, clashes, the two clock changes, and what a range lists."""

import pytest
from calls import BEN, BERLIN, NEW_YORK, body, change, good, listed, make, read, refused, starts
from conftest import App


@pytest.mark.parametrize(
    ("start", "end"),
    [
        ("2027-03-25T10:00", "2027-03-25T10:00"),
        ("2027-03-25T10:00", "2027-03-25T09:00"),
        ("2027-03-25T10:00", "2027-03-26T10:01"),
    ],
)
def test_an_event_that_ends_too_early_or_lasts_too_long_is_refused(
    app: App, start: str, end: str
) -> None:
    """Rule 1."""
    refused(app.api.post("/events", json=body(start, end)), "bad_time")


def test_an_event_may_last_exactly_24_hours_or_one_minute(app: App) -> None:
    """Rule 1."""
    make(app, "2027-03-25T10:00", "2027-03-26T10:00")
    make(app, "2027-03-25T10:00", "2027-03-25T10:01")


def test_a_change_of_one_side_alone_is_held_to_the_length(app: App) -> None:
    """Rule 1."""
    made = make(app, "2027-03-25T10:00", "2027-03-25T11:00")
    refused(change(app, made["id"], start="2027-03-25T11:00:00"), "bad_time")
    refused(change(app, made["id"], end="2027-03-26T10:01:00"), "bad_time")
    assert read(app, made["id"]) == made


def test_one_repeat_changed_alone_is_held_to_the_length(app: App) -> None:
    """Rule 1."""
    make(app, "2027-03-22T10:00", "2027-03-22T11:00", repeat={"every": "day", "count": 3})
    refused(change(app, "ev_1_20270323T090000Z", end="2027-03-23T09:00:00"), "bad_time")


def test_events_that_only_touch_do_not_clash(app: App) -> None:
    """Rule 2."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small")
    make(app, "2027-03-25T09:00", "2027-03-25T10:00", room="small")
    make(app, "2027-03-25T11:00", "2027-03-25T12:00", room="small")


@pytest.mark.parametrize(
    ("start", "end"),
    [
        ("2027-03-25T09:00", "2027-03-25T10:01"),
        ("2027-03-25T10:59", "2027-03-25T12:00"),
        ("2027-03-25T10:15", "2027-03-25T10:30"),
        ("2027-03-25T09:00", "2027-03-25T12:00"),
        ("2027-03-24T12:00", "2027-03-25T12:00"),
    ],
)
def test_events_that_share_any_time_clash(app: App, start: str, end: str) -> None:
    """Rule 2."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", room="small")
    refused(app.api.post("/events", json=body(start, end, room="small")), "room_taken")


def test_clashes_are_found_between_time_zones(app: App) -> None:
    """Rule 2: New York is five hours behind Berlin in this week."""
    make(app, "2027-03-25T15:00", "2027-03-25T16:00", room="small")
    same = body("2027-03-25T10:00", "2027-03-25T11:00", time_zone=NEW_YORK, room="small")
    refused(app.api.post("/events", json=same), "room_taken")
    make(app, "2027-03-25T11:00", "2027-03-25T12:00", time_zone=NEW_YORK, room="small")


def test_a_repeat_keeps_its_local_time_over_both_clock_changes(app: App) -> None:
    """Rule 3."""
    weekly = {"every": "week", "count": 2}
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat=weekly)
    make(app, "2027-10-28T10:00", "2027-10-28T11:00", repeat=weekly)
    spring = listed(app, "2027-03-22", "2027-04-10")
    autumn = listed(app, "2027-10-20", "2027-11-10")
    assert starts(spring) == ["2027-03-25T10:00:00", "2027-04-01T10:00:00"]
    assert [one["start_utc"] for one in spring] == ["2027-03-25T09:00:00Z", "2027-04-01T08:00:00Z"]
    assert [one["id"] for one in spring] == ["ev_1_20270325T090000Z", "ev_1_20270401T080000Z"]
    assert starts(autumn) == ["2027-10-28T10:00:00", "2027-11-04T10:00:00"]
    assert [one["end_utc"] for one in autumn] == ["2027-10-28T09:00:00Z", "2027-11-04T10:00:00Z"]


@pytest.mark.parametrize(
    ("start", "end"),
    [
        ("2027-03-28T02:00", "2027-03-28T04:00"),
        ("2027-03-28T02:59", "2027-03-28T04:00"),
        ("2027-03-28T01:00", "2027-03-28T02:30"),
        ("2027-03-28T02:15", "2027-03-28T02:45"),
    ],
)
def test_a_new_time_in_the_skipped_hour_is_refused(app: App, start: str, end: str) -> None:
    """Rule 4."""
    refused(app.api.post("/events", json=body(start, end)), "bad_time")
    daily = {"every": "day", "count": 2}
    refused(app.api.post("/events", json=body(start, end, repeat=daily)), "bad_time")


def test_times_beside_the_skipped_hour_are_taken(app: App) -> None:
    """Rule 4: 01:59 and 03:00 are one minute apart."""
    made = make(app, "2027-03-28T01:59", "2027-03-28T03:00")
    assert (made["start_utc"], made["end_utc"]) == ("2027-03-28T00:59:00Z", "2027-03-28T01:00:00Z")


def test_the_skipped_hour_is_the_one_of_the_events_own_zone(app: App) -> None:
    """Rule 4: New York skipped its hour on 14 March, not on the 28th."""
    made = make(app, "2027-03-28T02:30", "2027-03-28T03:30", time_zone=NEW_YORK)
    assert made["start_utc"] == "2027-03-28T06:30:00Z"
    early = body("2027-03-14T02:30", "2027-03-14T03:30", time_zone=NEW_YORK)
    refused(app.api.post("/events", json=early), "bad_time")


def test_a_changed_time_in_the_skipped_hour_is_refused(app: App) -> None:
    """Rule 4."""
    one = make(app, "2027-03-28T01:00", "2027-03-28T04:00")
    refused(change(app, one["id"], start="2027-03-28T02:30:00"), "bad_time")
    refused(change(app, one["id"], end="2027-03-28T02:30:00"), "bad_time")
    make(app, "2027-03-27T01:00", "2027-03-27T04:00", repeat={"every": "day", "count": 3})
    repeat = "ev_2_20270328T000000Z"
    refused(change(app, repeat, start="2027-03-28T02:30:00"), "bad_time")
    refused(change(app, repeat, end="2027-03-28T02:30:00"), "bad_time")


def test_a_repeat_that_starts_in_the_skipped_hour_moves_forward_whole(app: App) -> None:
    """Rule 4."""
    make(app, "2027-03-27T02:30", "2027-03-27T03:15", repeat={"every": "day", "count": 3})
    seen = listed(app, "2027-03-26", "2027-03-31")
    assert starts(seen) == ["2027-03-27T02:30:00", "2027-03-28T03:30:00", "2027-03-29T02:30:00"]
    assert seen[1]["end"] == "2027-03-28T04:15:00"
    assert seen[1]["start_utc"] == "2027-03-28T01:30:00Z"
    assert seen[1]["end_utc"] == "2027-03-28T02:15:00Z"
    assert seen[1]["id"] == "ev_1_20270328T013000Z"
    assert read(app, seen[1]["id"]) == seen[1]


def test_a_repeat_whose_end_alone_is_skipped_moves_only_its_end(app: App) -> None:
    """Rule 4."""
    make(app, "2027-03-27T01:45", "2027-03-27T02:15", repeat={"every": "day", "count": 2})
    moved = listed(app, "2027-03-26", "2027-03-31")[1]
    assert (moved["start"], moved["end"]) == ("2027-03-28T01:45:00", "2027-03-28T03:15:00")
    assert moved["end_utc"] == "2027-03-28T01:15:00Z"


def test_a_repeat_that_spans_the_skipped_hour_keeps_both_local_times(app: App) -> None:
    """Rule 4: only a start or an end inside the hour moves."""
    make(app, "2027-03-27T01:00", "2027-03-27T03:00", repeat={"every": "day", "count": 2})
    seen = listed(app, "2027-03-26", "2027-03-31")[1]
    assert (seen["start"], seen["end"]) == ("2027-03-28T01:00:00", "2027-03-28T03:00:00")


def test_a_repeat_the_skip_moved_can_be_renamed_and_moved(app: App) -> None:
    """Rule 4: the title is not a new time."""
    make(app, "2027-03-27T02:30", "2027-03-27T03:15", repeat={"every": "day", "count": 3})
    repeat = "ev_1_20270328T013000Z"
    named = good(change(app, repeat, title="Night"))
    assert (named["title"], named["start"]) == ("Night", "2027-03-28T03:30:00")
    moved = good(change(app, repeat, end="2027-03-28T05:00:00"))
    assert (moved["start"], moved["end"]) == ("2027-03-28T03:30:00", "2027-03-28T05:00:00")


def test_a_time_that_happens_twice_is_the_first(app: App) -> None:
    """Rule 5."""
    made = make(app, "2027-10-31T02:30", "2027-10-31T03:30")
    assert (made["start_utc"], made["end_utc"]) == ("2027-10-31T00:30:00Z", "2027-10-31T02:30:00Z")
    late = make(app, "2027-10-31T01:30", "2027-10-31T02:15")
    assert late["end_utc"] == "2027-10-31T00:15:00Z"


def test_a_repeat_on_the_time_that_happens_twice_is_the_first(app: App) -> None:
    """Rule 5."""
    make(app, "2027-10-30T02:30", "2027-10-30T02:45", repeat={"every": "day", "count": 3})
    seen = [one["start_utc"] for one in listed(app, "2027-10-29", "2027-11-03")]
    assert seen == ["2027-10-30T00:30:00Z", "2027-10-31T00:30:00Z", "2027-11-01T01:30:00Z"]


def test_a_range_is_92_days_at_most(app: App) -> None:
    """Rule 6: 1 March to 1 June is 92 days."""
    exact = {"from": "2027-03-01T00:00:00Z", "to": "2027-06-01T00:00:00Z"}
    good(app.api.get("/events", params=exact))
    over = {**exact, "to": "2027-06-01T00:00:01Z"}
    refused(app.api.get("/events", params=over), "bad_range")
    offsets = {"from": "2027-03-01T00:00:00+02:00", "to": "2027-06-01T00:00:00+01:00"}
    refused(app.api.get("/events", params=offsets), "bad_range")


def test_a_range_that_runs_backwards_is_refused(app: App) -> None:
    """Rule 6."""
    when = {"from": "2027-03-26T00:00:00Z", "to": "2027-03-25T00:00:00Z"}
    refused(app.api.get("/events", params=when), "bad_range")


@pytest.mark.parametrize("side", ["from", "to"])
def test_a_range_without_an_offset_is_refused(app: App, side: str) -> None:
    """Rule 6."""
    when = {"from": "2027-03-25T00:00:00Z", "to": "2027-03-26T00:00:00Z"}
    when[side] = when[side].removesuffix("Z")
    refused(app.api.get("/events", params=when))


def test_an_event_is_listed_when_it_shares_any_time_with_the_range(app: App) -> None:
    """Rule 6."""
    for start, end in (("09", "10"), ("09", "11"), ("10", "11"), ("11", "12"), ("08", "13")):
        make(app, f"2027-03-25T{start}:00", f"2027-03-25T{end}:00")
    when = {"from": "2027-03-25T10:00:00+01:00", "to": "2027-03-25T11:00:00+01:00"}
    seen = good(app.api.get("/events", params=when))["events"]
    assert [one["id"] for one in seen] == ["ev_5", "ev_2", "ev_3"]


def test_the_list_is_earliest_first_then_by_id(app: App) -> None:
    """Rule 6: earliest by the true time, not the local one."""
    make(app, "2027-03-25T12:00", "2027-03-25T13:00")
    make(app, "2027-03-25T08:00", "2027-03-25T09:00", time_zone=NEW_YORK)
    make(app, "2027-03-25T12:00", "2027-03-25T12:30")
    seen = [one["id"] for one in listed(app, "2027-03-25", "2027-03-26")]
    assert seen == ["ev_1", "ev_3", "ev_2"]


def test_a_list_has_50_to_a_page(app: App) -> None:
    """Rule 6."""
    make(app, "2027-04-01T10:00", "2027-04-01T11:00", repeat={"every": "day", "count": 51})
    when = {"from": "2027-04-01T00:00:00Z", "to": "2027-06-30T00:00:00Z"}
    first = good(app.api.get("/events", params=when))
    second = good(app.api.get("/events", params={**when, "page": 2}))
    third = good(app.api.get("/events", params={**when, "page": 3}))
    assert (len(first["events"]), first["page"], first["more"]) == (50, 1, True)
    assert (starts(second["events"]), second["page"]) == (["2027-05-21T10:00:00"], 2)
    assert second["more"] is False
    assert (third["events"], third["more"]) == ([], False)
    refused(app.api.get("/events", params={**when, "page": 0}))


def test_exactly_50_events_have_no_next_page(app: App) -> None:
    """Rule 6."""
    make(app, "2027-04-01T10:00", "2027-04-01T11:00", repeat={"every": "day", "count": 50})
    when = {"from": "2027-04-01T00:00:00Z", "to": "2027-06-30T00:00:00Z"}
    seen = good(app.api.get("/events", params=when))
    assert (len(seen["events"]), seen["more"]) == (50, False)


def test_a_moved_repeat_is_listed_where_it_is_now(app: App) -> None:
    """Rule 6: far from its first time, and no longer there."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", repeat={"every": "day", "count": 2})
    repeat = "ev_1_20270326T090000Z"
    good(change(app, repeat, start="2028-01-10T10:00:00", end="2028-01-10T11:00:00"))
    assert starts(listed(app, "2027-03-20", "2027-04-01")) == ["2027-03-25T10:00:00"]
    assert [one["id"] for one in listed(app, "2028-01-10", "2028-01-11")] == [repeat]


def test_the_search_looks_in_title_and_notes(app: App) -> None:
    """Operation 1."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", title="Budget")
    make(app, "2027-03-25T11:00", "2027-03-25T12:00", notes="about the Budget")
    make(app, "2027-03-25T12:00", "2027-03-25T13:00", title="Lunch", people=[BEN])
    daily = {"every": "day", "count": 2}
    make(app, "2027-03-25T14:00", "2027-03-25T15:00", title="Plain", repeat=daily)
    good(change(app, "ev_4_20270326T130000Z", title="Budget again"))
    seen = [one["id"] for one in listed(app, "2027-03-25", "2027-03-28", q="Budget")]
    assert seen == ["ev_1", "ev_2", "ev_4_20270326T130000Z"]


def test_utc_times_follow_a_changed_zone(app: App) -> None:
    """An event: start_utc is the same time in UTC."""
    made = make(app, "2027-03-25T10:00", "2027-03-25T11:00", time_zone=BERLIN)
    moved = good(change(app, made["id"], time_zone=NEW_YORK))
    assert (moved["start"], moved["start_utc"]) == ("2027-03-25T10:00:00", "2027-03-25T14:00:00Z")
