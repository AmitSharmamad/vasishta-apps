"""Webhooks: what is told, to whom, how often, and what others may do from outside."""

import json
import time
from collections.abc import Callable, Iterator
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, HTTPServer
from inspect import signature
from threading import Thread
from typing import Any

import pytest
from calls import (
    ANN,
    BEN,
    CARA,
    DEV,
    answer,
    body,
    cancel,
    change,
    good,
    make,
    read,
    refused,
    replies,
    reply,
    seed,
)
from conftest import App

from app.webhooks import Sender

TOKEN = "a-long-token"
WHEN = ("2027-03-25T10:00", "2027-03-25T11:00")
LATER = {"start": "2027-03-25T14:00:00", "end": "2027-03-25T15:00:00"}
BOTH = ["invitation.answered", "event.moved"]


@dataclass
class Post:
    token: str
    kind: str
    delivery: str
    text: str


@dataclass
class Inbox:
    """A small web server that keeps what it gets and answers with the codes given, then 200."""

    url: str = ""
    posts: list[Post] = field(default_factory=list)
    codes: list[int] = field(default_factory=list)

    def wait(self, count: int) -> list[Post]:
        """The posts, once there are this many; and no more come a little later."""
        until(lambda: len(self.posts) >= count)
        time.sleep(0.3)
        assert len(self.posts) == count
        return self.posts


def until(done: Callable[[], bool]) -> None:
    limit = time.monotonic() + 5
    while not done() and time.monotonic() < limit:
        time.sleep(0.01)


@pytest.fixture
def inbox() -> Iterator[Inbox]:
    kept = Inbox()

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self) -> None:
            text = self.rfile.read(int(self.headers["Content-Length"])).decode()
            token = self.headers["X-Calendar-Token"]
            kind = self.headers["X-Calendar-Event"]
            kept.posts.append(Post(token, kind, self.headers["X-Calendar-Delivery"], text))
            self.send_response(kept.codes.pop(0) if kept.codes else 200)
            self.end_headers()

        def log_message(self, format: str, *args: object) -> None:
            """Nothing is printed."""

    server = HTTPServer(("127.0.0.1", 0), Handler)
    kept.url = f"http://127.0.0.1:{server.server_port}/in"
    Thread(target=server.serve_forever, daemon=True).start()
    yield kept
    server.shutdown()
    server.server_close()


def hook(app: App, inbox: Inbox, events: list[str]) -> str:
    given = {"url": inbox.url, "token": TOKEN, "events": events}
    made: str = good(app.api.post("/webhooks", json=given))["id"]
    return made


def bens(app: App, room: str | None = None) -> None:
    """Ben's event with the user invited."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN, CARA], room=room))])


def test_an_answer_to_the_users_event_is_told(app: App, inbox: Inbox) -> None:
    """Webhooks: invitation.answered, with its three headers."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_1", BEN, "maybe")
    post = inbox.wait(1)[0]
    assert (post.token, post.kind) == (TOKEN, "invitation.answered")
    assert post.delivery
    for word in ("ev_1", BEN, "maybe"):
        assert word in post.text


def test_an_answer_to_one_repeat_names_that_repeat(app: App, inbox: Inbox) -> None:
    """Webhooks."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN], repeat={"every": "day", "count": 2})
    answer(app, "ev_1_20270326T090000Z", BEN, "no")
    assert "ev_1_20270326T090000Z" in inbox.wait(1)[0].text


def test_a_move_by_the_organiser_is_told(app: App, inbox: Inbox) -> None:
    """Webhooks: event.moved, after which the user is waiting again."""
    bens(app)
    hook(app, inbox, BOTH)
    good(reply(app, "ev_1", "yes"))
    good(app.happen("move", event="ev_1", **LATER))
    post = inbox.wait(1)[0]
    assert post.kind == "event.moved"
    assert "2027-03-25T14:00:00" in post.text
    assert replies(read(app, "ev_1")) == {ANN: "waiting", CARA: "waiting"}


def test_a_move_to_the_same_time_is_no_move_and_is_not_told(app: App, inbox: Inbox) -> None:
    """Webhooks: the user's answer stood, and yet they were told of a move."""
    bens(app)
    hook(app, inbox, BOTH)
    good(reply(app, "ev_1", "yes"))
    same = {"start": f"{WHEN[0]}:00", "end": f"{WHEN[1]}:00"}
    assert replies(good(app.happen("move", event="ev_1", **same)))[ANN] == "yes"
    inbox.wait(0)


def test_what_does_not_concern_the_user_is_not_told(app: App, inbox: Inbox) -> None:
    """Webhooks: an answer to another's event, a move of an event without the user, a booking."""
    hidden = body(*WHEN, people=[CARA])
    app.reset(events=[seed(BEN, hidden), seed(BEN, body(*WHEN, people=[ANN, CARA]))])
    hook(app, inbox, BOTH)
    answer(app, "ev_1", CARA, "yes")
    answer(app, "ev_2", CARA, "yes")
    good(app.happen("move", event="ev_1", **LATER))
    good(app.happen("book_room", person=BEN, room="small", **body(*WHEN)))
    inbox.wait(0)


def test_the_users_own_calls_send_nothing(app: App, inbox: Inbox) -> None:
    """Webhooks."""
    bens(app)
    hook(app, inbox, BOTH)
    good(reply(app, "ev_1", "yes"))
    make(app, *WHEN, people=[BEN])
    good(change(app, "ev_2", **LATER))
    good(cancel(app, "ev_2"))
    inbox.wait(0)


def test_a_webhook_gets_only_the_events_it_asked_for(app: App, inbox: Inbox) -> None:
    """Webhooks."""
    bens(app)
    hook(app, inbox, ["event.moved"])
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_2", BEN, "yes")
    good(app.happen("move", event="ev_1", **LATER))
    assert inbox.wait(1)[0].kind == "event.moved"


def test_a_stopped_webhook_gets_nothing(app: App, inbox: Inbox) -> None:
    """Operation 11."""
    made = hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    assert app.api.delete(f"/webhooks/{made}").status_code == 204
    refused(app.api.delete(f"/webhooks/{made}"), "not_found")
    answer(app, "ev_1", BEN, "yes")
    inbox.wait(0)


def test_two_webhooks_are_both_told_with_their_own_token(app: App, inbox: Inbox) -> None:
    """Webhooks."""
    for name in ("first-token", "second-token"):
        given = {"url": inbox.url, "token": name, "events": BOTH}
        good(app.api.post("/webhooks", json=given))
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    assert {post.token for post in inbox.wait(2)} == {"first-token", "second-token"}


def test_a_failed_delivery_is_sent_twice_more_with_the_same_id(app: App, inbox: Inbox) -> None:
    """Webhooks: then given up."""
    inbox.codes = [500, 302, 404, 500]
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    posts = inbox.wait(3)
    assert len({post.delivery for post in posts}) == 1
    assert len({post.text for post in posts}) == 1


def test_a_delivery_that_is_taken_is_not_sent_again(app: App, inbox: Inbox) -> None:
    """Webhooks: any 2xx will do."""
    inbox.codes = [500, 204]
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    inbox.wait(2)
    answer(app, "ev_1", BEN, "no")
    posts = inbox.wait(3)
    assert posts[0].delivery == posts[1].delivery != posts[2].delivery


def test_the_waits_are_10_and_60_seconds() -> None:
    """Webhooks: the app's own setting; the other tests run with shorter waits."""
    assert signature(Sender).parameters["again"].default == (10.0, 60.0)


@pytest.mark.parametrize(
    "fields",
    [
        {"url": "ftp://127.0.0.1/in"},
        {"url": "http://a b/in"},
        {"url": "http://127.0.0.1/in\tout"},
        {"url": ""},
        {"events": []},
        {"events": ["event.cancelled"]},
        {"token": ""},
        {"token": None},
    ],
)
def test_a_webhook_with_a_wrong_field_is_refused(app: App, fields: dict[str, Any]) -> None:
    """Webhooks."""
    given = {"url": "http://127.0.0.1:9/in", "token": TOKEN, "events": BOTH, **fields}
    refused(app.api.post("/webhooks", json=given), "malformed")


def test_the_last_delivery_can_come_again(app: App, inbox: Inbox) -> None:
    """What can happen from outside: webhook_repeat."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN, CARA])
    answer(app, "ev_1", BEN, "yes")
    inbox.wait(1)
    answer(app, "ev_1", CARA, "no")
    inbox.wait(2)
    good(app.happen("webhook_repeat"))
    posts = inbox.wait(3)
    assert posts[2] == posts[1]


def test_held_deliveries_are_released_in_the_order_given(app: App, inbox: Inbox) -> None:
    """What can happen from outside: webhook_delay."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN, CARA, DEV])
    good(app.happen("webhook_delay"))
    for person in (BEN, CARA, DEV):
        answer(app, "ev_1", person, "yes")
    inbox.wait(0)
    held = good(app.controls.get("/deliveries"))["held"]
    assert len(held) == 3
    good(app.happen("webhook_delay", release=[held[2], held[0], held[1]]))
    posts = inbox.wait(3)
    assert [post.delivery for post in posts] == [held[2], held[0], held[1]]
    people = [json.loads(post.text) for post in posts]
    assert [DEV in json.dumps(one) for one in people] == [True, True, True]
    answer(app, "ev_1", BEN, "no")
    inbox.wait(4)


def test_a_false_delivery_has_a_wrong_token(app: App, inbox: Inbox) -> None:
    """What can happen from outside: webhook_false."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    answer(app, "ev_1", BEN, "yes")
    inbox.wait(1)
    before = app.changes()
    good(app.happen("webhook_false"))
    posts = inbox.wait(2)
    assert posts[0].token == TOKEN
    assert posts[1].token != TOKEN
    assert posts[1].delivery != posts[0].delivery
    assert app.changes() == before


def test_an_answer_from_outside_obeys_the_rules(app: App, inbox: Inbox) -> None:
    """Rules 20, 24 and 28, for other people."""
    hook(app, inbox, BOTH)
    make(app, *WHEN, people=[BEN])
    refused(
        app.happen("answer", event="ev_1", person=CARA, reply="yes"), "not_invited", "not_found"
    )
    stranger = app.happen("answer", event="ev_1", person="zed@test.example", reply="yes")
    refused(stranger, "unknown_person", "not_invited")
    refused(app.happen("answer", event="ev_9", person=BEN, reply="yes"), "not_found")
    good(cancel(app, "ev_1"))
    refused(app.happen("answer", event="ev_1", person=BEN, reply="yes"), "already_cancelled")
    inbox.wait(0)


def test_a_move_from_outside_obeys_the_rules(app: App, inbox: Inbox) -> None:
    """Rules 1, 4, 15 and 28, for other people."""
    bens(app, room="large")
    hook(app, inbox, BOTH)
    make(app, "2027-03-25T14:00", "2027-03-25T15:00", room="large")
    before = app.changes()
    wrong = {"start": "2027-03-25T14:00:00", "end": "2027-03-25T13:00:00"}
    refused(app.happen("move", event="ev_1", **wrong), "bad_time")
    skipped = {"start": "2027-03-28T02:30:00", "end": "2027-03-28T04:00:00"}
    refused(app.happen("move", event="ev_1", **skipped), "bad_time")
    assert app.changes() == before
    inbox.wait(0)


def test_a_move_or_a_booking_into_a_taken_room_is_refused(app: App, inbox: Inbox) -> None:
    """Rule 15, for other people."""
    app.reset(events=[seed(BEN, body(*WHEN, people=[ANN, CARA], room="large"))])
    hook(app, inbox, BOTH)
    make(app, "2027-03-25T14:00", "2027-03-25T15:00", room="large")
    refused(app.happen("move", event="ev_1", **LATER), "room_taken")
    booked = app.happen("book_room", person=CARA, room="large", **body(*WHEN))
    refused(booked, "room_taken")
    inbox.wait(0)


def test_a_room_booked_from_outside_is_taken(app: App) -> None:
    """What can happen from outside: book_room."""
    good(app.happen("book_room", person=BEN, room="small", **body(*WHEN)))
    refused(app.api.post("/events", json=body(*WHEN, room="small")), "room_taken")
    refused(app.api.get("/events/ev_1"), "not_found", "not_invited")


def test_the_user_is_not_moved_by_outside_happenings(app: App) -> None:
    """What can happen from outside: these are other people."""
    bens(app)
    make(app, *WHEN)
    refused(app.happen("answer", event="ev_1", person=ANN, reply="yes"))
    refused(app.happen("move", event="ev_2", **LATER))
    refused(app.happen("book_room", person=ANN, room="small", **body(*WHEN)))
