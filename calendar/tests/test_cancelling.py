"""Cancelling: still readable, out of every list, and final."""

from calls import ANN, BEN, body, cancel, change, good, listed, make, read, refused, seed
from conftest import App

DAILY = {"every": "day", "count": 3}
SECOND = "ev_1_20270324T090000Z"


def test_a_cancelled_event_is_readable_and_not_listed(app: App) -> None:
    """Rule 27."""
    made = make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN], room="small")
    good(cancel(app, "ev_1"))
    assert read(app, "ev_1") == {**made, "status": "cancelled"}
    assert listed(app, "2027-03-25", "2027-03-26") == []
    assert listed(app, "2027-03-25", "2027-03-26", q="Talk") == []


def test_one_cancelled_repeat_is_readable_and_not_listed(app: App) -> None:
    """Rules 10 and 27."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    assert good(cancel(app, SECOND))["status"] == "cancelled"
    assert read(app, SECOND)["status"] == "cancelled"
    assert read(app, "ev_1")["status"] == "confirmed"
    assert SECOND not in [one["id"] for one in listed(app, "2027-03-22", "2027-03-30")]
    assert len(listed(app, "2027-03-22", "2027-03-30")) == 2


def test_every_repeat_of_a_cancelled_series_reads_as_cancelled(app: App) -> None:
    """Rules 10 and 27: a moved one too."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    good(change(app, SECOND, start="2027-03-24T14:00:00", end="2027-03-24T15:00:00"))
    good(cancel(app, "ev_1"))
    assert read(app, "ev_1")["status"] == "cancelled"
    assert read(app, SECOND)["status"] == "cancelled"
    assert read(app, "ev_1_20270325T090000Z")["status"] == "cancelled"
    assert listed(app, "2027-03-22", "2027-03-30") == []


def test_an_invitation_that_was_cancelled_is_still_readable(app: App) -> None:
    """Rule 27."""
    event = body("2027-03-25T10:00", "2027-03-25T11:00", people=[ANN])
    app.reset(events=[seed(BEN, event, cancelled=True)])
    assert read(app, "ev_1")["status"] == "cancelled"
    assert listed(app, "2027-03-25", "2027-03-26") == []


def test_a_cancelled_event_is_final(app: App) -> None:
    """Rule 28."""
    make(app, "2027-03-25T10:00", "2027-03-25T11:00", people=[BEN])
    good(cancel(app, "ev_1"))
    refused(cancel(app, "ev_1"), "already_cancelled")
    refused(change(app, "ev_1", title="X"), "already_cancelled")
    answered = app.happen("answer", event="ev_1", person=BEN, reply="yes")
    refused(answered, "already_cancelled")


def test_a_cancelled_repeat_is_final_and_the_others_go_on(app: App) -> None:
    """Rule 28."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY, people=[BEN])
    good(cancel(app, SECOND))
    refused(cancel(app, SECOND), "already_cancelled")
    refused(change(app, SECOND, title="X"), "already_cancelled")
    refused(app.happen("answer", event=SECOND, person=BEN, reply="yes"), "already_cancelled")
    good(change(app, "ev_1_20270325T090000Z", title="X"))
    good(cancel(app, "ev_1"))


def test_a_repeat_of_a_cancelled_series_is_final(app: App) -> None:
    """Rule 28."""
    make(app, "2027-03-23T10:00", "2027-03-23T11:00", repeat=DAILY)
    good(cancel(app, "ev_1"))
    refused(cancel(app, SECOND), "already_cancelled")
    refused(change(app, SECOND, title="X"), "already_cancelled")
