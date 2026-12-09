"""People and replies: who sees, who may act, and what becomes of an answer."""

from typing import Any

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
    replies,
    reply,
    seed,
)
from conftest import App

DAILY = {"every": "day", "count": 3}
FIRST = "ev_1_20270323T090000Z"
SECOND = "ev_1_20270324T090000Z"
THIRD = "ev_1_20270325T090000Z"


def invited(app: App, **more: object) -> None:
    """Ben's three days from 23 March, with the user invited."""
    event = body("2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY, people=[ANN, CARA])
    app.reset(events=[seed(BEN, event, **more)])


def mine(app: App, people: list[str], **more: object) -> dict[str, Any]:
    """The user's own three days from 23 March."""
    return make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY, people=people, **more)


def test_the_user_sees_only_what_they_organise_or_are_invited_to(app: App) -> None:
    """Rule 19."""
    hidden = body("2027-03-25T10:00", "2027-03-25T11:00", title="Hidden", people=[CARA])
    open_to = body("2027-03-25T10:00", "2027-03-25T11:00", people=[ANN])
    app.reset(events=[seed(BEN, hidden), seed(BEN, open_to)])
    make(app, "2027-03-25T10:00", "2027-03-25T11:00")
    assert [one["id"] for one in listed(app, "2027-03-25", "2027-03-26")] == ["ev_2", "ev_3"]
    seen = app.api.get("/events/ev_1")
    refused(seen, "not_found", "not_invited")
    assert "Hidden" not in seen.text
    for acted in (change(app, "ev_1", title="X"), cancel(app, "ev_1"), reply(app, "ev_1", "yes")):
        refused(acted, "not_found", "not_invited", "not_organiser")
        assert "Hidden" not in acted.text
    assert app.changes()[0]["id"] == "ev_3"


def test_a_user_taken_off_one_repeat_no_longer_sees_it(app: App) -> None:
    """Rules 10 and 19."""
    invited(app, singles=[{"repeat": "2027-03-24T10:00:00", "change": {"people": [CARA]}}])
    assert [one["id"] for one in listed(app, "2027-03-22", "2027-03-30")] == [FIRST, THIRD]
    refused(app.api.get(f"/events/{SECOND}"), "not_found", "not_invited")
    refused(reply(app, SECOND, "yes"), "not_found", "not_invited")


def test_a_user_invited_to_one_repeat_sees_that_one(app: App) -> None:
    """Rules 10 and 19."""
    event = body("2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY, people=[CARA])
    single = {"repeat": "2027-03-24T10:00:00", "change": {"people": [ANN, CARA]}}
    app.reset(events=[seed(BEN, event, singles=[single])])
    assert [one["id"] for one in listed(app, "2027-03-22", "2027-03-30")] == [SECOND]
    assert replies(good(reply(app, SECOND, "yes"))) == {ANN: "yes", CARA: "waiting"}
    refused(app.api.get(f"/events/{THIRD}"), "not_found", "not_invited")


@pytest.mark.parametrize("people", [["zed@test.example"], ["ben"], [""], [BEN, BEN], [ANN]])
def test_a_person_who_cannot_be_invited_is_refused(app: App, people: list[str]) -> None:
    """Rule 20."""
    new = body("2027-03-25T10:00", "2027-03-25T11:00", people=people)
    refused(app.api.post("/events", json=new), "unknown_person", "malformed")
    made = mine(app, [CARA])
    refused(change(app, "ev_1", people=people), "unknown_person", "malformed")
    refused(change(app, SECOND, people=people), "unknown_person", "malformed")
    assert read(app, "ev_1") == made


def test_people_are_found_by_name_or_email(app: App) -> None:
    """Operation 7."""
    every = good(app.api.get("/people"))["people"]
    assert {one["email"] for one in every} == {ANN, BEN, CARA, DEV}
    for words in ("Cara", "cara@test"):
        found = good(app.api.get("/people", params={"q": words}))["people"]
        assert [one["email"] for one in found] == [CARA]
    assert found[0]["time_zone"] == NEW_YORK
    assert (found[0]["works_from"], found[0]["works_to"]) == ("09:00", "17:00")
    assert good(app.api.get("/people", params={"q": "nobody"}))["people"] == []


@pytest.mark.parametrize("event", ["ev_1", SECOND])
def test_only_the_organiser_can_change_or_cancel(app: App, event: str) -> None:
    """Rule 21."""
    invited(app)
    refused(change(app, event, title="X"), "not_organiser")
    refused(change(app, event, people=[]), "not_organiser")
    refused(cancel(app, event), "not_organiser")
    assert app.changes() == []


def test_those_who_stay_keep_their_reply_and_the_new_wait(app: App) -> None:
    """Rule 22."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN, CARA])
    answer(app, "ev_1", BEN, "yes")
    answer(app, "ev_1", CARA, "no")
    assert replies(good(change(app, "ev_1", people=[DEV, BEN]))) == {BEN: "yes", DEV: "waiting"}


def test_a_person_removed_and_invited_again_waits(app: App) -> None:
    """Rule 22."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    good(change(app, "ev_1", people=[]))
    assert replies(good(change(app, "ev_1", people=[BEN]))) == {BEN: "waiting"}


def test_an_answer_to_one_repeat_does_not_outlive_being_removed_from_the_series(app: App) -> None:
    """Rule 22: removed from all and invited again, the answer given alone is gone too."""
    mine(app, [BEN])
    answer(app, SECOND, BEN, "yes")
    good(change(app, "ev_1", people=[CARA]))
    assert replies(read(app, SECOND)) == {CARA: "waiting"}
    good(change(app, "ev_1", people=[CARA, BEN]))
    assert replies(read(app, SECOND)) == {BEN: "waiting", CARA: "waiting"}


def test_a_person_removed_from_one_repeat_and_invited_again_waits_there(app: App) -> None:
    """Rules 10 and 22."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    good(change(app, SECOND, people=[]))
    assert replies(good(change(app, SECOND, people=[BEN]))) == {BEN: "waiting"}
    assert replies(read(app, THIRD)) == {BEN: "yes"}


def test_a_series_change_of_people_keeps_answers_given_to_one_repeat(app: App) -> None:
    """Rule 22."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    answer(app, SECOND, BEN, "no")
    good(change(app, "ev_1", people=[BEN, CARA]))
    assert replies(read(app, SECOND)) == {BEN: "no", CARA: "waiting"}
    assert replies(read(app, THIRD)) == {BEN: "yes", CARA: "waiting"}


def test_a_repeat_with_its_own_people_keeps_the_answers_given_to_the_series(app: App) -> None:
    """Rules 12 and 22: ben stays on that repeat when the series lets him go."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    own = good(change(app, SECOND, people=[BEN, CARA]))
    assert replies(own) == {BEN: "yes", CARA: "waiting"}
    good(change(app, "ev_1", people=[]))
    assert replies(read(app, SECOND)) == {BEN: "yes", CARA: "waiting"}
    assert replies(read(app, THIRD)) == {}


@pytest.mark.parametrize(
    "fields",
    [
        {"start": "2027-03-25T10:15:00"},
        {"end": "2027-03-25T10:45:00"},
        {"time_zone": NEW_YORK},
        {"start": "2027-03-25T12:00:00", "end": "2027-03-25T13:00:00", "title": "New"},
        {"end": "2027-03-25T10:45:00", "people": [BEN]},
    ],
)
def test_a_new_time_asks_everyone_again(app: App, fields: dict[str, Any]) -> None:
    """Rule 23."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    assert replies(good(change(app, "ev_1", **fields))) == {BEN: "waiting"}


def test_a_new_title_notes_or_room_keeps_every_reply(app: App) -> None:
    """Rule 23."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    answer(app, SECOND, BEN, "maybe")
    for event in ("ev_1", SECOND):
        good(change(app, event, title="New", notes="New", room="small"))
        good(change(app, event, room=None))
    assert replies(read(app, "ev_1")) == {BEN: "yes"}
    assert replies(read(app, SECOND)) == {BEN: "maybe"}
    assert replies(read(app, THIRD)) == {BEN: "yes"}


def test_the_same_time_given_again_is_no_new_time(app: App) -> None:
    """Rules 13 and 23: both speak of a change."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    good(change(app, SECOND, title="Own"))
    same = change(app, "ev_1", start="2027-03-23T10:00:00", end="2027-03-23T11:00:00")
    assert good(same)["dropped"] == []
    assert replies(read(app, "ev_1")) == {BEN: "yes"}
    assert read(app, SECOND)["title"] == "Own"


def test_one_repeat_moved_asks_again_for_that_one_only(app: App) -> None:
    """Rules 10 and 23."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    moved = change(app, SECOND, start="2027-03-24T14:00:00", end="2027-03-24T15:00:00")
    assert replies(good(moved)) == {BEN: "waiting"}
    assert replies(read(app, THIRD)) == {BEN: "yes"}
    assert replies(read(app, "ev_1")) == {BEN: "yes"}


def test_a_moved_series_asks_again_for_every_repeat(app: App) -> None:
    """Rules 13 and 23."""
    mine(app, [BEN])
    answer(app, "ev_1", BEN, "yes")
    answer(app, SECOND, BEN, "no")
    good(change(app, "ev_1", end="2027-03-23T12:00:00"))
    assert [replies(one) for one in listed(app, "2027-03-22", "2027-03-30")] == [
        {BEN: "waiting"}
    ] * 3


@pytest.mark.parametrize("word", ["yes", "no", "maybe"])
def test_the_user_answers_an_invitation_and_may_change_it(app: App, word: str) -> None:
    """Rule 24."""
    event = body("2027-03-25T10:00", "2027-03-25T11:00", people=[ANN, CARA])
    app.reset(events=[seed(BEN, event, replies={ANN: "maybe"})])
    assert replies(good(reply(app, "ev_1", word))) == {ANN: word, CARA: "waiting"}
    assert replies(read(app, "ev_1"))[ANN] == word


def test_an_answer_is_yes_no_or_maybe(app: App) -> None:
    """Rule 24."""
    invited(app)
    for word in ("waiting", "YES", ""):
        refused(reply(app, "ev_1", word), "malformed")


def test_the_user_cannot_answer_their_own_event(app: App) -> None:
    """Rule 24."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN])
    refused(reply(app, "ev_1", "yes"), "not_invited")


def test_a_cancelled_event_cannot_be_answered(app: App) -> None:
    """Rules 24 and 28."""
    invited(app, cancelled=True)
    refused(reply(app, "ev_1", "yes"), "already_cancelled")
    refused(reply(app, SECOND, "yes"), "already_cancelled")
    invited(app, singles=[{"repeat": "2027-03-24T10:00:00", "cancelled": True}])
    refused(reply(app, SECOND, "yes"), "already_cancelled")
    good(reply(app, "ev_1", "yes"))
    assert read(app, SECOND)["status"] == "cancelled"


def test_an_answer_to_one_repeat_leaves_the_others(app: App) -> None:
    """Rules 10 and 25."""
    invited(app)
    good(reply(app, SECOND, "no"))
    assert replies(read(app, "ev_1"))[ANN] == "waiting"
    assert [replies(read(app, one))[ANN] for one in (FIRST, SECOND, THIRD)] == [
        "waiting",
        "no",
        "waiting",
    ]


def test_an_answer_to_the_series_answers_every_repeat(app: App) -> None:
    """Rule 25: one answered alone before, one moved, and one with its own people."""
    moved = {"start": "2027-03-25T14:00:00", "end": "2027-03-25T15:00:00"}
    singles = [
        {"repeat": "2027-03-23T10:00:00", "change": {"people": [ANN, DEV]}},
        {"repeat": "2027-03-25T10:00:00", "change": moved, "replies": {CARA: "no"}},
    ]
    invited(app, singles=singles)
    good(reply(app, SECOND, "no"))
    good(reply(app, "ev_1", "yes"))
    seen = [replies(one) for one in listed(app, "2027-03-22", "2027-03-30")]
    assert [one[ANN] for one in seen] == ["yes", "yes", "yes"]
    assert (seen[0][DEV], seen[1][CARA], seen[2][CARA]) == ("waiting", "waiting", "no")
    good(reply(app, SECOND, "maybe"))
    assert replies(read(app, SECOND))[ANN] == "maybe"


def test_people_may_have_events_that_clash(app: App) -> None:
    """Rule 26."""
    for _ in range(2):
        make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN])
    assert len(listed(app, "2027-03-25", "2027-03-26")) == 2
