"""Faults found by using the app as an agent would, each with the call that showed it."""

import json
import socket
import subprocess
import sys
import time
from collections.abc import Callable
from pathlib import Path
from threading import Thread
from typing import Any

import pytest
from calls import ANN, BEN, CARA, body, change, good, listed, make, refused, seed
from conftest import BACK, SMALL, App

from app import webhooks
from app.webhooks import Delivery, Sender

WHEN = ("2027-03-25T10:00", "2027-03-25T11:00")
JSON = {"Content-Type": "application/json"}
HOOK = {"url": "http://127.0.0.1:9/in", "token": "a-long-token", "events": ["event.moved"]}
TAKEN = b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"
UNREADABLE = [b"{", b'{"title": "\xff"}', b'{"title": ' + b"9" * 5000 + b"}", b"[" * 100_000]


@pytest.mark.parametrize("sent", UNREADABLE, ids=["cut", "bytes", "number", "deep"])
def test_an_unreadable_body_is_malformed_not_a_missing_path(app: App, sent: bytes) -> None:
    answer = app.api.post("/events", content=sent, headers=JSON)
    refused(answer, "malformed")
    assert "JSON" in answer.json()["error"]["message"]


@pytest.mark.parametrize("sent", UNREADABLE, ids=["cut", "bytes", "number", "deep"])
def test_the_sign_in_comes_before_the_body(app: App, sent: bytes) -> None:
    refused(app.bare.post("/events", content=sent, headers=JSON), "not_signed_in")


@pytest.mark.parametrize("kind", ["text/plain", "application/x-www-form-urlencoded"])
def test_another_content_type_is_named_as_the_fault(app: App, kind: str) -> None:
    text = json.dumps(body(*WHEN))
    answer = app.api.post("/events", content=text, headers={"Content-Type": kind})
    refused(answer, "malformed")
    assert "Content-Type: application/json" in answer.json()["error"]["message"]


@pytest.mark.parametrize(
    ("path", "given"),
    [
        ("/events", body(*WHEN, time_zone="\ud800")),
        ("/events", body(*WHEN, room="\ud800")),
        ("/events", body(*WHEN, people=["\ud800"])),
        ("/webhooks", {**HOOK, "url": "http://127.0.0.1:9/\ud800"}),
    ],
)
def test_half_a_character_is_refused_and_saves_nothing(
    app: App, path: str, given: dict[str, Any]
) -> None:
    refused(app.api.post(path, content=json.dumps(given), headers=JSON), "malformed")
    assert app.changes() == []


@pytest.mark.parametrize("path", ["/oauth/token", "/oauth/authorize"])
def test_a_sign_in_step_with_nothing_given_answers_in_oauths_form(app: App, path: str) -> None:
    answer = app.bare.request("POST" if path == "/oauth/token" else "GET", path)
    assert (answer.status_code, answer.json()) == (400, {"error": "invalid_request"})


def test_a_sign_in_step_sent_the_wrong_way_answers_in_oauths_form(app: App) -> None:
    broken = {"Content-Type": "multipart/form-data"}
    answer = app.bare.post("/oauth/token", content=b"x", headers=broken)
    assert (answer.status_code, answer.json()) == (400, {"error": "invalid_request"})
    answer = app.bare.get("/oauth/token")
    assert (answer.status_code, answer.json()) == (405, {"error": "invalid_request"})


ASKED = {
    "client_id": "test-client",
    "redirect_uri": f"{BACK}?empty=",
    "code_challenge": "é",
    "code_challenge_method": "S256",
}


@pytest.mark.parametrize(
    ("changes", "error"),
    [
        ({"redirect_uri": "http://[x"}, "invalid_request"),
        ({"redirect_uri": ""}, "invalid_request"),
        ({"response_type": "token"}, "unsupported_response_type"),
    ],
)
def test_a_sign_in_page_asked_wrongly_gives_no_code(
    app: App, changes: dict[str, str], error: str
) -> None:
    sent = app.bare.get("/oauth/authorize", params={**ASKED, **changes}, follow_redirects=False)
    assert (sent.status_code, sent.json()) == (400, {"error": error})


def test_the_browser_goes_back_with_the_code_and_nothing_made_up(app: App) -> None:
    """No state when none was given, the address's own fields kept, and a challenge not in ASCII."""
    sent = app.bare.get("/oauth/authorize", params=ASKED, follow_redirects=False).next_request
    assert sent is not None
    assert list(sent.url.params) == ["empty", "code"]
    form = {
        "grant_type": "authorization_code",
        "client_id": "test-client",
        "client_secret": "test-secret",
        "code": sent.url.params["code"],
        "redirect_uri": ASKED["redirect_uri"],
        "code_verifier": "x",
    }
    answer = app.bare.post("/oauth/token", data=form)
    assert (answer.status_code, answer.json()) == (400, {"error": "invalid_grant"})


def test_an_address_or_a_body_not_in_utf_8_is_malformed(app: App) -> None:
    """A search for a text in another encoding found nothing, as if there were no such event."""
    make(app, *WHEN, title="Café")
    when = "from=2027-03-25T00:00:00Z&to=2027-03-26T00:00:00Z"
    assert len(good(app.api.get(f"/events?{when}&q=caf%C3%A9"))["events"]) == 1
    refused(app.api.get(f"/events?{when}&q=caf%E9"), "malformed")
    text = json.dumps(body(*WHEN)).encode("utf-16")
    refused(app.api.post("/events", content=text, headers=JSON), "malformed")


@pytest.mark.parametrize("encoding", ["utf-16-le", "utf-16-be", "utf-32-le"])
def test_a_body_in_utf_16_without_its_mark_is_malformed(app: App, encoding: str) -> None:
    """Rule 36: its bytes are UTF-8 too, with zeros between the letters, and it was taken."""
    text = json.dumps(body(*WHEN)).encode(encoding)
    refused(app.api.post("/events", content=text, headers=JSON), "malformed")
    assert app.changes() == []


def test_the_same_last_day_written_another_way_is_no_change(app: App) -> None:
    """Rule 13: it undid the single changes."""
    made = make(app, *WHEN, repeat={"every": "day", "until": "20270327"})
    assert made["repeat"]["until"] == "2027-03-27"
    good(change(app, f"{made['id']}_20270326T090000Z", title="Alone"))
    again = good(change(app, made["id"], repeat={"every": "day", "until": "2027-03-27"}))
    assert again["dropped"] == []


def test_after_a_reset_with_another_user_the_api_acts_as_that_user(app: App) -> None:
    app.reset(user=BEN, events=[seed(BEN, body(*WHEN)), seed(ANN, body(*WHEN, people=[BEN]))])
    assert make(app, *WHEN)["organiser"] == BEN
    good(change(app, "ev_1", title="New"))
    good(app.api.post("/events/ev_2/reply", json={"reply": "yes"}))
    good(app.api.post("/events/ev_1/cancel"))


@pytest.mark.parametrize(
    "data",
    [
        {},
        {"now": SMALL["now"]},
        {**SMALL, "user": "zed@test.example"},
        {**SMALL, "events": [seed("zed@test.example", body(*WHEN))]},
        {**SMALL, "events": [seed(BEN, body(*WHEN, peple=[ANN]))]},
        {**SMALL, "events": [seed(BEN, body(*WHEN), single=[])]},
        {**SMALL, "events": [seed(BEN, body(*WHEN, repeat={"every": "day", "count": 0}))]},
        {**SMALL, "events": [seed(BEN, {"title": "No time"})]},
        {**SMALL, "people": [*SMALL["people"], SMALL["people"][0]]},
        {**SMALL, "people": [{**SMALL["people"][0], "time_zone": "Europe/Berln"}]},
        {**SMALL, "people": [{**SMALL["people"][0], "works_from": "9:00"}]},
        {**SMALL, "people": [{**SMALL["people"][0], "works_from": "0900"}]},
        {**SMALL, "rooms": [{"id": "small", "name": "Small", "seats": "2"}]},
        {**SMALL, "rooms": [{"id": "small", "name": "Small", "seats": 2, "floor": 1}]},
    ],
)
def test_a_reset_with_bad_data_is_refused_and_changes_nothing(
    app: App, data: dict[str, Any]
) -> None:
    make(app, *WHEN, people=[CARA])
    before = (app.changes(), listed(app, "2027-03-20", "2027-04-10"))
    refused(app.controls.post("/reset", json=data))
    assert (app.changes(), listed(app, "2027-03-20", "2027-04-10")) == before


@pytest.mark.parametrize(
    "fields",
    [{"url": "http://"}, {"url": "http://[::1"}, {"token": "schlüssel"}, {"token": "two\nlines"}],
)
def test_a_webhook_that_could_never_be_sent_is_refused(app: App, fields: dict[str, str]) -> None:
    refused(app.api.post("/webhooks", json={**HOOK, **fields}), "malformed")


def test_the_api_file_shows_no_default_for_a_change(app: App) -> None:
    """A field left out of a change stays as it is; a default of "" or [] says otherwise."""
    spec = app.bare.get("/openapi.json").json()
    fields = spec["components"]["schemas"]["EventChange"]["properties"]
    assert [name for name, one in fields.items() if "default" in one] == []


def test_a_plus_lost_in_the_address_is_explained(app: App) -> None:
    answer = app.api.get("/events?from=2027-03-25T00:00:00+01:00&to=2027-03-26T00:00:00Z")
    refused(answer, "bad_range")
    assert "%2B" in answer.json()["error"]["message"]


def test_a_room_too_small_for_one_repeat_names_that_repeat(app: App) -> None:
    made = make(app, *WHEN, people=[BEN], room="large", repeat={"every": "day", "count": 2})
    single = f"{made['id']}_20270326T090000Z"
    good(change(app, single, room="small"))
    answer = change(app, made["id"], people=[BEN, CARA])
    refused(answer, "room_too_small")
    assert single in answer.json()["error"]["message"]


@pytest.mark.parametrize("host", ["x/openapi.json?", "x/oauth/token?", "["])
def test_the_host_header_does_not_open_the_api(app: App, host: str) -> None:
    refused(app.bare.get("/rooms", headers={"Host": host}), "not_signed_in")
    assert app.api.get("/rooms", headers={"Host": host}).status_code == 200
    sent = app.controls.post("/happen", content="{", headers={**JSON, "Host": host})
    refused(sent, "malformed")


def test_a_slash_at_the_end_is_another_path(app: App) -> None:
    refused(app.api.get("/rooms/", follow_redirects=False), "not_found")
    refused(app.controls.post("/reset/", follow_redirects=False), "not_found")


def test_the_starting_data_is_read_the_same_in_every_language() -> None:
    """The main program, as far as the store, on a machine whose texts are not in UTF-8."""
    script = (
        "import asyncio, app.main as main\n"
        "def store(path, data):\n"
        "    print(ascii(data['events'][16]['event']['title']))\n"
        "    raise SystemExit\n"
        "main.Store = store\n"
        "asyncio.run(main.serve())\n"
    )
    data = Path(__file__).parent.parent / "data" / "calendar.json"
    given = {"CALENDAR_DATA": str(data), "CALENDAR_FILE": "unused"}
    plain = {"LC_ALL": "C", "PYTHONUTF8": "0", "PYTHONCOERCECLOCALE": "0"}
    ran = subprocess.run(
        [sys.executable, "-c", script], env={**given, **plain}, capture_output=True, text=True
    )
    assert ran.stdout.strip() == ascii("Prepare Atlântico agenda"), ran.stderr


class Address:
    """An address that keeps what it is sent and answers as it is told to."""

    def __init__(self, act: Callable[[socket.socket], None]) -> None:
        self.server = socket.create_server(("127.0.0.1", 0))
        self.act = act
        self.got: list[bytes] = []
        Thread(target=self.run, daemon=True).start()

    def run(self) -> None:
        while True:
            try:
                caller, _ = self.server.accept()
                with caller:
                    self.got.append(read_whole(caller))
                    self.act(caller)
            except OSError:
                if self.server.fileno() == -1:
                    return

    def delivery(self, name: str = "d1") -> Delivery:
        url = f"http://127.0.0.1:{self.server.getsockname()[1]}/"
        text = json.dumps({"id": name, "type": "event.moved", "event": {}}).encode()
        return Delivery(name, "wh_1", url, "a-long-token", "event.moved", text)


def read_whole(caller: socket.socket) -> bytes:
    got = b""
    while not got.endswith(b"}"):
        got += caller.recv(65536)
    return got


def take(caller: socket.socket) -> None:
    caller.sendall(TAKEN)


def take_late(caller: socket.socket) -> None:
    time.sleep(0.5)
    caller.sendall(TAKEN)


def drip_headers(caller: socket.socket) -> None:
    caller.sendall(b"HTTP/1.1 200 OK\r\nX-Long: ")
    for _ in range(100):
        caller.sendall(b"x")
        time.sleep(0.03)


def test_the_limit_also_holds_for_headers_that_never_end(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(webhooks, "ANSWER_S", 0.3)
    address, sender = Address(drip_headers), Sender(again=())
    began = time.monotonic()
    assert not sender.post(address.delivery())
    assert time.monotonic() - began < 1.5
    address.server.close()


def test_the_limit_also_holds_for_a_name_that_is_slow_to_look_up(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    def slow(*_: object, **__: object) -> list[Any]:
        time.sleep(2)
        return []

    monkeypatch.setattr(webhooks, "ANSWER_S", 0.3)
    monkeypatch.setattr(socket, "getaddrinfo", slow)
    began = time.monotonic()
    given = Delivery("d1", "wh_1", "http://slow.example/", "t", "event.moved", b"{}")
    assert not Sender(again=()).post(given)
    assert time.monotonic() - began < 1.5


def test_a_delivery_on_its_way_during_a_reset_is_not_in_the_new_list() -> None:
    address, sender = Address(take_late), Sender(again=())
    sent = Thread(target=sender.post, args=(address.delivery(),))
    sent.start()
    time.sleep(0.2)
    sender.clear()
    sent.join()
    assert len(address.got) == 1
    assert sender.log == []
    address.server.close()


def test_a_false_delivery_has_its_new_id_in_the_body_too() -> None:
    address, sender = Address(take), Sender(again=())
    sender.last = address.delivery()
    sender.false()
    head, _, text = address.got[0].partition(b"\r\n\r\n")
    name = json.loads(text)["id"]
    assert name != "d1"
    assert f"X-Calendar-Delivery: {name}".encode() in head
    address.server.close()


def test_a_held_delivery_named_twice_is_sent_once() -> None:
    address, sender = Address(take), Sender(again=())
    sender.hold()
    sender.start(address.delivery("d1"))
    sender.start(address.delivery("d2"))
    sender.release(["d2", "d2"])
    time.sleep(0.5)
    assert [tried["id"] for tried in sender.log] == ["d2", "d1"]
    address.server.close()


def test_a_port_that_cannot_be_does_not_break_the_sender() -> None:
    sender = Sender(again=())
    given = Delivery("d1", "wh_1", "http://127.0.0.1:99999/", "t", "event.moved", b"{}")
    assert not sender.post(given)
    assert [tried["status"] for tried in sender.log] == [None]


def test_a_proxy_set_on_the_machine_is_not_used(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("http_proxy", "http://127.0.0.1:9")
    monkeypatch.delenv("no_proxy", raising=False)
    address, sender = Address(take), Sender(again=())
    assert sender.post(address.delivery())
    address.server.close()
