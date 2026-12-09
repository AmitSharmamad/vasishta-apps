"""Faults found by using the running app and by trying to break it."""

import os
import socket
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import pytest
from calls import body, file, good, inbox, read, receipt, refused
from claims import CHECKED, STARTING, with_cover
from conftest import SMALL, App

#: The real main program, without its two ports.
MAIN = """
import asyncio, uvicorn
async def serve(self): pass
uvicorn.Server.serve = serve
from app.main import serve
asyncio.run(serve())
"""


def test_rule_45_a_filter_given_twice_is_not_ignored(app: App) -> None:
    file(app)
    for query in ("status=checking&status=paid", "q=x&q=", "page=1&page=1"):
        refused(app.api.get(f"/claims?{query}"), "malformed")
    assert len(good(app.api.get("/claims?status=checking&q=broke&page=1"))["claims"]) == 1


@pytest.mark.parametrize("host", ["x/openapi.json?", "x/webhook-key?", "x/webhook-key#", "["])
def test_the_host_header_does_not_stand_in_for_the_sign_in(app: App, host: str) -> None:
    refused(app.bare.get("/policies", headers={"Host": host}), "not_signed_in")
    sent = app.bare.post("/claims", json=body(), headers={"Host": host})
    refused(sent, "not_signed_in")
    assert app.changes() == []


def test_an_address_with_a_slash_at_its_end_is_not_there(app: App) -> None:
    claim = file(app)
    for method, path in (
        ("GET", "/claims/"),
        ("GET", f"/claims/{claim}/"),
        ("POST", f"/claims/{claim}/withdraw/"),
    ):
        answer = app.api.request(method, path, follow_redirects=False)
        assert answer.status_code == 404
        refused(answer, "not_found")
    refused(app.controls.post("/reset/", follow_redirects=False), "not_found")
    assert read(app, claim)["status"] == "checking"


def test_a_body_that_is_not_json_says_where(app: App) -> None:
    headers = {"Content-Type": "application/json"}
    answer = app.api.post("/claims", content='{"policy": "POL-1",}', headers=headers)
    refused(answer, "malformed")
    message = answer.json()["error"]["message"]
    assert "not readable JSON" in message
    assert "at character 18" in message


def test_a_repeat_and_a_false_one_wait_for_those_in_line(app: App) -> None:
    """Asked for at once after the time moved, while the first tries are still going out."""
    with inbox() as box:
        given = {"url": box.url, "events": ["documents.needed"]}
        good(app.api.post("/webhooks", json=given))
        for day in range(10, 20):
            file(app, event_date=f"2027-03-{day}")
        app.to(CHECKED)
        good(app.happen("webhook_repeat"))
        good(app.happen("webhook_false"))
        posts = [one.headers["X-Harbour-Delivery"] for one in box.wait(12)]
    made = [one["id"] for one in good(app.controls.get("/deliveries"))["deliveries"]]
    assert posts == [*made[:10], made[9], made[10]]


def test_a_delivery_goes_straight_to_its_address(app: App, monkeypatch: pytest.MonkeyPatch) -> None:
    for name in ("HTTP_PROXY", "http_proxy", "ALL_PROXY"):
        monkeypatch.setenv(name, "http://127.0.0.1:1")
    for name in ("NO_PROXY", "no_proxy"):
        monkeypatch.delenv(name, raising=False)
    with inbox() as box:
        given = {"url": box.url, "events": ["documents.needed"]}
        good(app.api.post("/webhooks", json=given))
        file(app)
        app.to(CHECKED)
        box.wait(1)


@pytest.mark.parametrize(
    "now", ["9999-12-31T23:30:00Z", "9999-12-31T23:59:59-05:00", "0001-01-01T00:00:00+05:00"]
)
def test_a_time_at_the_end_of_all_days(app: App, now: str) -> None:
    refused(app.controls.put("/time", json={"now": now}), "bad_time")
    good(app.api.get("/policies"))


def test_a_policy_without_an_end_is_refused(app: App) -> None:
    claim = file(app, receipt(20000))
    policies = with_cover()
    policies[0]["ends"] = "9999-12-31"
    refused(app.reset(policies=policies), "malformed")
    assert read(app, claim)["status"] == "checking"
    assert good(app.api.get("/policies/POL-1"))["ends"] == SMALL["policies"][0]["ends"]


def test_the_starting_data_is_read_the_same_on_every_machine(tmp_path: Path) -> None:
    given = {
        "INSURANCE_ADDRESS": "http://127.0.0.1:4107",
        "INSURANCE_DATA": str(STARTING),
        "INSURANCE_FILE": str(tmp_path / "insurance.db"),
        "INSURANCE_USERNAME": "ann",
        "INSURANCE_PASSWORD": "test-password",
    }
    strict = ["-X", "warn_default_encoding", "-W", "always::EncodingWarning"]
    done = subprocess.run(
        [sys.executable, *strict, "-c", MAIN],
        env={**os.environ, **given},
        capture_output=True,
        check=False,
    )
    warned = done.stderr.decode()
    assert done.returncode == 0, warned
    assert "main.py" not in warned


def test_a_reset_stops_what_waits_behind_a_slow_address(app: App) -> None:
    """Also a repeat in line; and what comes after the reset does not wait for the slow one."""
    with (
        socket.create_server(("127.0.0.1", 0)) as silent,
        inbox() as box,
        ThreadPoolExecutor() as at,
    ):
        silent.settimeout(5)
        slow = f"http://127.0.0.1:{silent.getsockname()[1]}/"
        good(app.api.post("/webhooks", json={"url": slow, "events": ["documents.needed"]}))
        file(app)
        app.to(CHECKED)
        under_way, _ = silent.accept()
        repeat = at.submit(app.happen, "webhook_repeat")
        with pytest.raises(TimeoutError):
            repeat.result(0.5)
        good(app.reset())
        refused(repeat.result(5), "not_found")
        good(app.api.post("/webhooks", json={"url": box.url, "events": ["documents.needed"]}))
        file(app)
        app.to(CHECKED)
        box.wait(1)
        under_way.close()
        silent.settimeout(0.5)
        with pytest.raises(TimeoutError):
            silent.accept()


def test_a_query_that_is_not_utf_8_is_not_an_empty_list(app: App) -> None:
    claim = file(app, description="The café flooded")
    for query in ("q=caf%E9", "q=%ED%A0%80", "policy=%FF"):
        refused(app.api.get(f"/claims?{query}"), "malformed")
    assert good(app.api.get("/claims?q=CAF%C3%89"))["claims"][0]["id"] == claim


def test_rule_45_a_query_on_the_controls_is_not_ignored(app: App) -> None:
    claim = file(app)
    refused(app.controls.post("/reset?user=ann"), "malformed")
    refused(app.controls.get(f"/changes?claim={claim}"), "malformed")
    assert read(app, claim)["status"] == "checking"


@pytest.mark.parametrize("days", [9_999_999, 10**12])
def test_a_cover_with_hardly_any_deadline(app: App, days: int) -> None:
    good(app.reset(policies=with_cover(filing_days=days)))
    file(app, event_date="2026-03-10")
