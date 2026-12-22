"""Rules that were made exact after the first tests, and the faults those tests found."""

import json
import time
from typing import Any

import pytest
from calls import Inbox, body, file, good, inbox, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, PAID, another, filed
from conftest import SMALL, App

HALF = "\ud800"
JSON = {"Content-Type": "application/json"}


@pytest.mark.parametrize(
    ("method", "path"),
    [
        ("GET", "/policies"),
        ("GET", "/policies/POL-1"),
        ("GET", "/claims"),
        ("GET", "/claims/CLM-1001"),
        ("POST", "/claims"),
        ("POST", "/claims/CLM-1001/documents"),
        ("POST", "/claims/CLM-1001/withdraw"),
        ("POST", "/claims/CLM-1001/appeal"),
        ("POST", "/webhooks"),
        ("DELETE", "/webhooks/wh_1"),
        ("GET", "/webhook-key"),
    ],
)
def test_rule_45_an_unknown_query_or_body_field(app: App, method: str, path: str) -> None:
    file(app)
    good(app.api.post("/webhooks", json={"url": "http://a.test/x", "events": ["claim.paid"]}))
    before = app.changes()
    given: dict[str, Any] = {
        "/claims": body(event_date="2027-03-14"),
        "/claims/CLM-1001/documents": receipt(1),
        "/claims/CLM-1001/appeal": {"reason": "x"},
        "/webhooks": {"url": "http://a.test/x", "events": ["claim.paid"]},
    }
    sent = given.get(path, {}) if method == "POST" else {}
    refused(app.api.request(method, path, params={"colour": "red"}, json=sent), "malformed")
    refused(app.api.request(method, path, json={**sent, "colour": "red"}), "malformed")
    assert app.changes() == before


def test_rule_45_an_empty_object_is_no_body(app: App) -> None:
    claim = file(app)
    assert good(app.api.post(f"/claims/{claim}/withdraw", json={}))["status"] == "withdrawn"


@pytest.mark.parametrize(
    ("path", "given"),
    [
        ("/claims", body(policy=HALF)),
        ("/claims", body(cover=HALF)),
        ("/claims", {**body(), HALF: 1}),
        ("/claims/CLM-1001/documents", paper("photo", HALF)),
        ("/claims/CLM-1001/documents", {**paper("photo"), "base64": HALF}),
        ("/claims/CLM-1001/appeal", {"reason": HALF}),
        ("/claims/CLM-1001/appeal", {"reason": "x", "documents": [paper("photo", HALF)]}),
        ("/webhooks", {"url": f"http://a.test/{HALF}", "events": ["claim.paid"]}),
    ],
)
def test_rule_46_half_a_character(app: App, path: str, given: dict[str, Any]) -> None:
    file(app)
    before = app.changes()
    refused(app.api.post(path, content=json.dumps(given), headers=JSON), "malformed")
    assert app.changes() == before


@pytest.mark.parametrize(
    "given",
    [
        {"name": HALF},
        {"name": "pay", "claim": HALF},
        {"name": "webhook_delay", "release": [HALF]},
        {"name": "reject_document", "document": HALF, "problem": "x"},
    ],
)
def test_rule_46_on_the_test_controls(app: App, given: dict[str, Any]) -> None:
    refused(app.controls.post("/happen", content=json.dumps(given), headers=JSON), "malformed")


def test_rules_17_and_18_which_error(app: App) -> None:
    claim = file(app)
    refused(send(app, claim, {**paper("photo"), "file_name": "x" * 97 + ".txt"}), "malformed")
    refused(send(app, claim, {**paper("photo"), "file_name": ""}), "malformed")
    good(send(app, claim, {**paper("photo"), "file_name": "x" * 96 + ".txt"}))
    no_amount = {name: one for name, one in receipt(1).items() if name != "amount_cents"}
    refused(send(app, claim, no_amount), "bad_document")
    refused(send(app, claim, receipt(0)), "malformed")


def test_rule_35_bad_or_too_many(app: App) -> None:
    claim = file(app, receipt(20000), *(paper("photo", f"Photo {one}") for one in range(8)))
    app.to(PAID)
    bad, fine = paper("photo", " "), paper("photo", "New")
    path = f"/claims/{claim}/appeal"
    for documents, code in (([bad, fine], "bad_document"), ([fine, bad], "too_many_documents")):
        refused(app.api.post(path, json={"reason": "x", "documents": documents}), code)


@pytest.mark.parametrize("new", [[], [receipt(10000, "New")]], ids=["turned down", "accepted"])
def test_rule_39_decided_on_after_an_appeal(app: App, new: list[dict[str, Any]]) -> None:
    claim = file(app, receipt(10000))
    app.to(PAID)
    good(app.api.post(f"/claims/{claim}/appeal", json={"reason": "x", "documents": new}))
    assert read(app, claim)["decided_on"] == "2027-04-01"
    app.to("2027-04-16T06:00:00Z")
    seen = read(app, claim)
    assert seen["decided_on"] == seen["appeal"]["decided_on"] == "2027-04-16"


def test_rule_28_the_sum_of_a_refused_claim(app: App) -> None:
    small, missing = file(app, receipt(5000)), file(app, event_date="2027-03-14")
    app.to("2027-04-24T22:00:00Z")
    worked = read(app, small)["sum"]
    assert (worked["counted_cents"], worked["payout_cents"]) == (5000, 0)
    assert (read(app, missing)["refusal"], read(app, missing)["sum"]) == ("documents_missing", None)


def test_rule_34_appeal_until_stays_after_the_day_has_passed(app: App) -> None:
    claim = file(app, receipt(20000))
    times = [CHECKED, DECIDED, PAID, "2027-04-29T21:59:59Z", "2027-04-29T22:00:00Z"]
    seen = []
    for one in times:
        app.to(one)
        seen.append(read(app, claim)["appeal_until"])
    assert seen == [None, None, "2027-04-29", "2027-04-29", "2027-04-29"]


def test_a_plain_reset_gives_the_apps_own_data(app: App) -> None:
    good(app.reset(history=filed("2027-03-18T09:00:00", "CLM-1", "2027-03-17", 20000)))
    with another(app.path) as again:
        assert read(again, "CLM-1")["status"] == "checking"
        good(again.controls.post("/reset"))
        assert good(again.api.get("/claims"))["claims"] == []
    good(app.controls.post("/reset"))
    assert good(app.api.get("/claims"))["claims"] == []


def hook(app: App, box: Inbox) -> str:
    given = {"url": box.url, "events": ["documents.needed"]}
    found: str = good(app.api.post("/webhooks", json=given))["id"]
    return found


def test_deleting_a_webhook_stops_what_is_held(app: App) -> None:
    with inbox() as gone, inbox() as stays:
        first = hook(app, gone)
        hook(app, stays)
        good(app.happen("webhook_delay"))
        file(app)
        app.to(CHECKED)
        assert app.api.delete(f"/webhooks/{first}").status_code == 204
        seen = good(app.controls.get("/deliveries"))
        assert [one["status"] for one in seen["deliveries"]] == ["given_up", "held"]
        refused(
            app.happen("webhook_delay", release=[seen["deliveries"][0]["id"]]),
            "not_found",
        )
        good(app.happen("webhook_delay", release=[]))
        stays.wait(1)
        gone.wait(0)


def test_deleting_a_webhook_stops_its_retries(app: App, monkeypatch: pytest.MonkeyPatch) -> None:
    waits: list[float] = []
    with inbox() as box:
        name = hook(app, box)
        box.codes = [500, 500, 500]
        real = time.sleep

        def slow(seconds: float) -> None:
            """The first wait for another try lasts until the webhook is gone."""
            if seconds == 0.05:
                waits.append(seconds)
                real(0.5)
            else:
                real(seconds)

        monkeypatch.setattr("app.webhooks.time.sleep", slow)
        file(app)
        app.to(CHECKED)
        while not waits:
            real(0.01)
        assert app.api.delete(f"/webhooks/{name}").status_code == 204
        real(0.6)
        box.wait(1)
        assert good(app.controls.get("/deliveries"))["deliveries"][0]["status"] == "given_up"


def test_the_body_of_a_false_delivery_keeps_its_id(app: App) -> None:
    with inbox() as box:
        hook(app, box)
        file(app)
        app.to(CHECKED)
        box.wait(1)
        good(app.happen("webhook_false"))
        first, second = box.wait(2)
    assert first.body == second.body
    assert json.loads(second.body)["id"] == first.headers["X-Harbour-Delivery"]
    assert second.headers["X-Harbour-Delivery"] != first.headers["X-Harbour-Delivery"]


@pytest.mark.parametrize("kind", [None, "application/x-www-form-urlencoded", "text/plain"])
def test_rule_47_a_body_needs_its_content_type(app: App, kind: str | None) -> None:
    claim = file(app)
    before = app.changes()
    headers = {"Content-Type": kind} if kind else {}
    api, controls = app.api, app.controls
    hooked = {"url": "http://a.test/x", "events": ["claim.paid"]}
    for client, method, path, given in (
        (api, "POST", "/claims", body(event_date="2027-03-14")),
        (api, "POST", f"/claims/{claim}/documents", receipt(1)),
        (api, "POST", f"/claims/{claim}/appeal", {"reason": "x"}),
        (api, "POST", "/webhooks", hooked),
        (controls, "POST", "/reset", SMALL),
        (controls, "PUT", "/time", {"now": CHECKED}),
        (controls, "POST", "/happen", {"name": "webhook_delay"}),
    ):
        answer = client.request(method, path, content=json.dumps(given), headers=headers)
        refused(answer, "malformed")
        assert "Content-Type: application/json" in answer.json()["error"]["message"]
    assert app.changes() == before


@pytest.mark.parametrize("kind", [None, "application/geo+json"])
@pytest.mark.parametrize("sent", ["amount_cents=3", "[" * 100_000], ids=["form", "too_deep"])
def test_rule_47_names_the_header_also_when_the_body_is_not_json(
    app: App, kind: str | None, sent: str
) -> None:
    headers = {"Content-Type": kind} if kind else {}
    for client, path in ((app.api, "/claims"), (app.controls, "/reset")):
        answer = client.post(path, content=sent, headers=headers)
        refused(answer, "malformed")
        assert "Content-Type: application/json" in answer.json()["error"]["message"]


def test_rule_47_a_type_with_a_charset(app: App) -> None:
    headers = {"Content-Type": "application/json; charset=utf-8"}
    good(app.api.post("/claims", content=json.dumps(body()), headers=headers))


@pytest.mark.parametrize("kind", ["application/json", "application/x-www-form-urlencoded"])
def test_rule_47_a_body_where_none_is_taken(app: App, kind: str) -> None:
    claim = file(app)
    good(app.api.post("/webhooks", json={"url": "http://a.test/x", "events": ["claim.paid"]}))
    before = app.changes()
    for client, method, path in (
        (app.api, "DELETE", "/webhooks/wh_1"),
        (app.api, "POST", f"/claims/{claim}/withdraw"),
        (app.api, "GET", "/claims"),
        (app.controls, "GET", "/health"),
        (app.controls, "GET", "/changes"),
        (app.controls, "GET", "/deliveries"),
    ):
        for sent in ('{"reason": "x"}', "reason=x", "[]", "null"):
            answer = client.request(method, path, content=sent, headers={"Content-Type": kind})
            refused(answer, "malformed")
    assert app.changes() == before
