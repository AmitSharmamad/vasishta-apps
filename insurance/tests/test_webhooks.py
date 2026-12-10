"""Webhooks: what is told and when, the proof, and deliveries refused, late, repeated or false."""

import json
import time
from collections.abc import Callable, Iterator
from contextlib import suppress
from http.server import BaseHTTPRequestHandler, HTTPServer
from inspect import signature
from threading import Thread
from typing import Any

import pytest
from calls import Inbox, Post, file, good, inbox, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, PAID, filed
from conftest import App
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

from app.webhooks import Sender

EVENTS = [
    "documents.needed",
    "document.received",
    "document.rejected",
    "claim.approved",
    "claim.refused",
    "claim.paid",
    "appeal.turned_down",
]


@pytest.fixture
def box(app: App) -> Iterator[Inbox]:
    """A receiver that is told of everything."""
    with inbox() as kept:
        good(app.api.post("/webhooks", json={"url": kept.url, "events": EVENTS}))
        yield kept


def proven(app: App, post: Post) -> bool:
    key = bytes.fromhex(good(app.bare.get("/webhook-key"))["public_key"])
    signed = post.headers["X-Harbour-Time"].encode() + post.body
    proof = bytes.fromhex(post.headers["X-Harbour-Signature"])
    try:
        Ed25519PublicKey.from_public_bytes(key).verify(proof, signed)
    except InvalidSignature:
        return False
    return True


def told(posts: list[Post]) -> list[tuple[str, str]]:
    found = [json.loads(one.body) for one in posts]
    return [(one["type"], one["claim"]["id"]) for one in found]


def delivery(post: Post) -> str:
    return post.headers["X-Harbour-Delivery"]


def deliveries(app: App) -> list[dict[str, Any]]:
    found: list[dict[str, Any]] = good(app.controls.get("/deliveries"))["deliveries"]
    return found


def until(ready: Callable[[], bool], seconds: float = 5) -> None:
    end = time.monotonic() + seconds
    while not ready():
        assert time.monotonic() < end
        time.sleep(0.02)


def reject(app: App, document: str) -> dict[str, Any]:
    return good(app.happen("reject_document", document=document, problem="Dark"))


def test_a_webhook_is_made_and_removed(app: App) -> None:
    given = {"url": "https://a.test/x", "events": ["claim.paid"]}
    first = app.api.post("/webhooks", json=given)
    assert (first.status_code, first.json()) == (201, {"id": "wh_1", **given})
    assert good(app.api.post("/webhooks", json=given))["id"] == "wh_2"
    assert app.api.delete("/webhooks/wh_2").status_code == 204
    refused(app.api.delete("/webhooks/wh_2"), "not_found")
    assert good(app.api.post("/webhooks", json=given))["id"] == "wh_3"


@pytest.mark.parametrize(
    "wrong",
    [
        {"url": "ftp://a.test"},
        {"url": "http://a b.test"},
        {"url": "http://a.test/in\nout"},
        {"url": "a.test"},
        {"url": ""},
        {"url": None},
        {"events": []},
        {"events": ["claim.filed"]},
        {"events": "claim.paid"},
        {"secret": "x"},
    ],
)
def test_a_bad_webhook_is_malformed(app: App, wrong: dict[str, object]) -> None:
    given = {"url": "http://a.test/x", "events": ["claim.paid"], **wrong}
    refused(app.api.post("/webhooks", json=given), "malformed")
    assert app.changes() == []


def test_the_whole_way_of_a_claim_is_told(app: App, box: Inbox) -> None:
    claim = file(app)
    app.to(CHECKED)
    good(app.happen("send_document", claim=claim, sender="Shop", **receipt(20000)))
    app.to(PAID)
    posts = box.wait(4)
    assert told(posts) == [
        ("documents.needed", claim),
        ("document.received", claim),
        ("claim.approved", claim),
        ("claim.paid", claim),
    ]
    bodies = [json.loads(one.body) for one in posts]
    times = [CHECKED, CHECKED, DECIDED, PAID]
    assert [one["happened_at"] for one in bodies] == times
    assert [one["document"] for one in bodies] == [None, "doc_1", None, None]
    assert [one["claim"]["status"] for one in bodies] == [
        "waiting_for_documents",
        "in_review",
        "approved",
        "paid",
    ]
    assert bodies[-1]["claim"] == read(app, claim)
    for post, one in zip(posts, bodies, strict=True):
        assert set(one) == {"id", "type", "happened_at", "claim", "document"}
        assert (post.headers["X-Harbour-Event"], delivery(post)) == (one["type"], one["id"])
        assert proven(app, post)
    assert len({delivery(one) for one in posts}) == 4


def test_the_users_own_calls_send_nothing(app: App, box: Inbox) -> None:
    claim = file(app, receipt(20000))
    good(app.api.post(f"/claims/{claim}/withdraw"))
    history = filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000)
    box.wait(0)
    good(app.reset(history=history))
    good(app.api.post("/webhooks", json={"url": box.url, "events": EVENTS}))
    good(app.api.post("/claims/CLM-1/appeal", json={"reason": "x", "documents": [paper("photo")]}))
    box.wait(0)


def test_the_users_last_document_sends_nothing(app: App, box: Inbox) -> None:
    claim = file(app)
    app.to(CHECKED)
    good(send(app, claim, receipt(20000)))
    assert told(box.wait(1)) == [("documents.needed", claim)]


def test_a_rejection_goes_before_the_waiting_it_causes(app: App, box: Inbox) -> None:
    claim = file(app, receipt(20000), receipt(5000, "Two"))
    app.to(CHECKED)
    reject(app, "doc_1")
    reject(app, "doc_2")
    posts = box.wait(3)
    assert told(posts) == [
        ("document.rejected", claim),
        ("document.rejected", claim),
        ("documents.needed", claim),
    ]
    documents = [json.loads(one.body)["document"] for one in posts]
    assert documents == ["doc_1", "doc_2", None]


def test_refusals_and_appeals_are_told(app: App, box: Inbox) -> None:
    missing, small = file(app), file(app, receipt(100), event_date="2027-03-14")
    app.to("2027-04-26T12:00:00Z")
    good(app.api.post(f"/claims/{missing}/appeal", json={"reason": "x"}))
    given = {"reason": "x", "documents": [receipt(19900, "More")]}
    good(app.api.post(f"/claims/{small}/appeal", json=given))
    app.to("2027-05-11T06:00:00Z")
    assert told(box.wait(6)) == [
        ("documents.needed", missing),
        ("claim.refused", small),
        ("claim.refused", missing),
        ("appeal.turned_down", missing),
        ("claim.approved", small),
        ("claim.paid", small),
    ]


def test_pay_is_told(app: App, box: Inbox) -> None:
    claim = file(app, receipt(20000))
    app.to(DECIDED)
    good(app.happen("pay", claim=claim))
    assert told(box.wait(2)) == [("claim.approved", claim), ("claim.paid", claim)]


def test_rule_11_is_the_order_of_the_events(app: App, box: Inbox) -> None:
    """On 2 April the claim filed first is approved before the second one is paid."""
    first = file(app, receipt(20000), event_date="2027-03-13")
    second = file(app, receipt(20000), event_date="2027-03-14")
    app.to(CHECKED)
    reject(app, "doc_1")
    app.to("2027-03-30T12:00:00Z")
    good(send(app, first, receipt(20000, "Again")))
    app.to(PAID)
    assert told(box.wait(5))[2:] == [
        ("claim.approved", second),
        ("claim.approved", first),
        ("claim.paid", second),
    ]


def test_only_the_wanted_events_until_it_is_removed(app: App) -> None:
    with inbox() as box:
        given = {"url": box.url, "events": ["claim.paid", "document.rejected"]}
        hook = good(app.api.post("/webhooks", json=given))["id"]
        file(app, receipt(20000), paper("photo"))
        reject(app, "doc_2")
        app.to(DECIDED)
        assert [one[0] for one in told(box.wait(1))] == ["document.rejected"]
        assert app.api.delete(f"/webhooks/{hook}").status_code == 204
        app.to(PAID)
        box.wait(1)


def test_a_refused_delivery_is_tried_three_times(app: App, box: Inbox) -> None:
    box.codes = [500, 302, 404]
    claim = file(app)
    app.to(CHECKED)
    posts = box.wait(3)
    assert len({one.body for one in posts}) == len({delivery(one) for one in posts}) == 1
    assert all(proven(app, one) for one in posts)
    one = deliveries(app)[0]
    assert (one["status"], [each["status"] for each in one["tries"]]) == (
        "given_up",
        [500, 302, 404],
    )
    assert (one["webhook"], one["url"], one["type"], one["claim"], one["false"]) == (
        "wh_1",
        box.url,
        "documents.needed",
        claim,
        False,
    )


def test_the_last_try_can_succeed(app: App, box: Inbox) -> None:
    box.codes = [500, 500, 204]
    file(app)
    app.to(CHECKED)
    box.wait(3)
    assert deliveries(app)[0]["status"] == "delivered"


@pytest.mark.parametrize("url", ["http://127.0.0.1:1/x", "http://a..invalid/x"])
def test_nobody_answers(app: App, url: str) -> None:
    given = {"url": url, "events": EVENTS}
    good(app.api.post("/webhooks", json=given))
    file(app)
    app.to(CHECKED)
    until(lambda: deliveries(app)[0]["status"] == "given_up")
    assert [one["status"] for one in deliveries(app)[0]["tries"]] == [None, None, None]


def test_the_waits_are_10_and_60_seconds() -> None:
    assert signature(Sender).parameters["again"].default == (10, 60)


@pytest.mark.parametrize(
    ("waits", "pieces", "answered"),
    [
        ([8], [b"HTTP/1.0 200 OK\r\n\r\n"], 200),
        ([12], [b"HTTP/1.0 200 OK\r\n\r\n"], None),
        ([4, 4, 4], [b"HTTP/1.0", b" 200 OK", b"\r\n\r\n"], None),
    ],
    ids=["in time", "too late", "too late, a little at a time"],
)
def test_an_answer_takes_10_seconds_at_most(
    app: App, waits: list[int], pieces: list[bytes], answered: int | None
) -> None:
    class Slow(BaseHTTPRequestHandler):
        def do_POST(self) -> None:
            self.rfile.read(int(self.headers["Content-Length"]))
            with suppress(OSError):
                for wait, piece in zip(waits, pieces, strict=True):
                    time.sleep(wait)
                    self.wfile.write(piece)

        def log_message(self, format: str, *args: object) -> None:
            """Nothing on the screen."""

    server = HTTPServer(("127.0.0.1", 0), Slow)
    Thread(target=server.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{server.server_port}/x"
    good(app.api.post("/webhooks", json={"url": url, "events": EVENTS}))
    file(app)
    app.to(CHECKED)
    until(lambda: bool(deliveries(app)[0]["tries"]), 15)
    tried = deliveries(app)[0]["tries"][0]["status"]
    good(app.controls.post("/reset"))
    server.shutdown()
    server.server_close()
    assert tried == answered


def test_a_repeat_has_the_same_id_and_a_new_time(app: App, box: Inbox) -> None:
    refused(app.happen("webhook_repeat"), "not_found")
    refused(app.happen("webhook_false"), "not_found")
    file(app)
    app.to(CHECKED)
    box.wait(1)
    app.clock.at += 500
    good(app.happen("webhook_repeat"))
    first, second = box.wait(2)
    assert (first.body, delivery(first)) == (second.body, delivery(second))
    times = [int(one.headers["X-Harbour-Time"]) for one in (first, second)]
    assert times == [1_000_000, 1_000_500]
    assert first.headers["X-Harbour-Signature"] != second.headers["X-Harbour-Signature"]
    assert proven(app, second)
    good(app.controls.post("/reset"))
    refused(app.happen("webhook_repeat"), "not_found")


def test_a_false_delivery_fails_the_proof(app: App, box: Inbox) -> None:
    file(app)
    app.to(CHECKED)
    box.wait(1)
    good(app.happen("webhook_false"))
    first, second = box.wait(2)
    assert delivery(first) != delivery(second)
    assert not proven(app, second)
    assert [one["false"] for one in deliveries(app)] == [False, True]
    assert len(app.changes()) == 2


def test_a_repeat_and_a_false_one_are_tried_once(app: App, box: Inbox) -> None:
    file(app)
    app.to(CHECKED)
    box.wait(1)
    box.codes = [500, 500]
    good(app.happen("webhook_repeat"))
    good(app.happen("webhook_false"))
    box.wait(3)


def test_held_deliveries_go_out_in_the_order_asked(app: App, box: Inbox) -> None:
    good(app.happen("webhook_delay"))
    claims = [file(app, event_date=f"2027-03-1{day}") for day in (1, 2, 3, 4)]
    app.to(CHECKED)
    box.wait(0)
    held = good(app.controls.get("/deliveries"))["held"]
    found = [(one["id"], one["status"]) for one in deliveries(app)]
    assert found == [(one, "held") for one in held]
    good(app.happen("webhook_delay", release=[held[2], held[0]]))
    posts = box.wait(4)
    assert [delivery(one) for one in posts] == [held[2], held[0], held[1], held[3]]
    assert [claim for _, claim in told(posts)] == [claims[2], claims[0], claims[1], claims[3]]
    assert good(app.controls.get("/deliveries"))["held"] == []
    app.to("2027-04-24T22:00:00Z")
    box.wait(8)


def test_an_empty_release_sends_all_in_their_own_order(app: App, box: Inbox) -> None:
    good(app.happen("webhook_delay"))
    claims = [file(app, event_date=f"2027-03-1{day}") for day in (1, 2)]
    app.to(CHECKED)
    good(app.happen("webhook_delay", release=[]))
    assert [claim for _, claim in told(box.wait(2))] == claims


def test_the_key_outlives_a_reset(app: App) -> None:
    before = good(app.bare.get("/webhook-key"))
    good(app.controls.post("/reset"))
    assert good(app.bare.get("/webhook-key")) == before


def test_a_refused_request_tells_nothing(app: App, box: Inbox) -> None:
    claim = file(app, receipt(20000))
    good(app.api.post(f"/claims/{claim}/withdraw"))
    refused(app.happen("reject_document", document="doc_1", problem="Dark"), "claim_closed")
    refused(app.happen("pay", claim=claim), "claim_closed")
    sent = app.happen("send_document", claim=claim, sender="Shop", **paper("photo"))
    refused(sent, "claim_closed")
    box.wait(0)
