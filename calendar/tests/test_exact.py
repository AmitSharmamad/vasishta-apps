"""What RULES.md was made exact about after the first tests."""

import copy
import socket
import time
from pathlib import Path
from threading import Thread

import pytest
from calls import BEN, answer, change, good, make, read, refused
from conftest import SMALL, App

from app import webhooks
from app.store import Store
from app.webhooks import Delivery, Sender

THURSDAY = ("2027-03-25T10:00", "2027-03-25T11:00")
FRIDAY = {"start": "2027-03-26T10:00:00", "end": "2027-03-26T11:00:00"}
NOBODY = "http://127.0.0.1:9/x"


def one(url: str, hook: str = "wh_1") -> Delivery:
    return Delivery("d1", hook, url, "a-long-token", "event.moved", b"{}")


def test_rule_8_one_weekday_moves_with_the_start(app: App) -> None:
    made = make(app, *THURSDAY, repeat={"every": "week", "count": 3})
    assert good(change(app, made["id"], **FRIDAY))["repeat"]["weekdays"] == ["friday"]


def test_rule_6_the_same_start_goes_by_number(app: App) -> None:
    made = [make(app, *THURSDAY)["id"] for _ in range(11)]
    query = {"from": "2027-03-25T00:00:00+01:00", "to": "2027-03-26T00:00:00+01:00"}
    assert [event["id"] for event in good(app.api.get("/events", params=query))["events"]] == made


@pytest.mark.parametrize(("year", "status"), [(1970, 422), (1971, 201), (2998, 201), (2999, 422)])
def test_rule_1_years(app: App, year: int, status: int) -> None:
    given = {
        "title": "Talk",
        "start": f"{year}-06-01T10:00:00",
        "end": f"{year}-06-01T11:00:00",
        "time_zone": "Europe/Berlin",
    }
    assert app.api.post("/events", json=given).status_code == status


def test_rule_36_a_change_that_names_nothing_and_a_field_given_twice(app: App) -> None:
    made = make(app, *THURSDAY)
    refused(change(app, made["id"]), "malformed")
    refused(app.api.get("/people?q=ben&q=cara"), "malformed")
    good(app.api.post(f"/events/{made['id']}/cancel", json={}))


def test_rule_23_a_new_repeat_alone_keeps_the_replies(app: App) -> None:
    made = make(app, *THURSDAY, people=[BEN], repeat={"every": "week", "count": 3})
    answer(app, made["id"], BEN, "yes")
    good(change(app, made["id"], repeat={"every": "week", "count": 4}))
    assert read(app, made["id"])["people"] == [{"email": BEN, "reply": "yes"}]


def test_a_plain_reset_gives_the_apps_own_data_also_after_a_restart(tmp_path: Path) -> None:
    path, other = tmp_path / "kept.db", {**copy.deepcopy(SMALL), "rooms": []}
    store = Store(path, copy.deepcopy(SMALL))
    store.reset(other)
    store.file.close()
    again = Store(path, copy.deepcopy(SMALL))
    assert not again.book.rooms
    again.reset(None)
    assert len(again.book.rooms) == len(SMALL["rooms"])
    again.file.close()


@pytest.mark.parametrize("url", ["http://a..invalid/x", "http://[/x", "http://", NOBODY])
def test_no_address_breaks_the_sender(url: str) -> None:
    sender = Sender(again=(0.01, 0.01))
    sender.start(one(url))
    time.sleep(1)
    assert [tried["status"] for tried in sender.log] == [None, None, None]


def test_deleting_a_webhook_stops_what_is_held_and_tried_again(app: App) -> None:
    given = {"url": NOBODY, "token": "a-long-token", "events": ["invitation.answered"]}
    hook = good(app.api.post("/webhooks", json=given))["id"]
    made = make(app, *THURSDAY, people=[BEN])
    app.happen("webhook_delay")
    answer(app, made["id"], BEN, "yes")
    assert app.controls.get("/deliveries").json()["held"]
    assert app.api.delete(f"/webhooks/{hook}").status_code == 204
    assert app.controls.get("/deliveries").json()["held"] == []

    sender = Sender(again=(0.5, 0.5))
    sender.start(one(NOBODY, hook))
    time.sleep(0.2)
    sender.stop(hook)
    time.sleep(0.8)
    assert len(sender.log) == 1


def test_a_released_delivery_that_fails_is_tried_again() -> None:
    sender = Sender(again=(0.01, 0.01))
    sender.hold()
    sender.start(one(NOBODY))
    sender.release([])
    time.sleep(0.5)
    assert len(sender.log) == 3


def drip(server: socket.socket) -> None:
    """An answer that starts at once and never quite ends."""
    caller, _ = server.accept()
    with caller:
        caller.recv(65536)
        caller.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n")
        for _ in range(100):
            time.sleep(0.02)
            try:
                caller.sendall(b"x")
            except OSError:
                return


def test_the_limit_is_for_the_whole_answer(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(webhooks, "ANSWER_S", 0.3)
    with socket.create_server(("127.0.0.1", 0)) as server:
        Thread(target=drip, args=(server,), daemon=True).start()
        sender = Sender(again=())
        assert not sender.post(one(f"http://127.0.0.1:{server.getsockname()[1]}/"))
    assert sender.log[0]["status"] is None
