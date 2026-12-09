"""Sign-in, addresses, methods, and the status of every error code."""

import base64
import json

import pytest
from calls import body, file, good, paper, receipt, refused, send
from claims import CHECKED, DECIDED, PAID
from conftest import App

PATHS = ["/policies", "/policies/POL-1", "/claims", "/claims/CLM-1", "/webhooks/wh_1", "/none", "/"]


def basic(text: str) -> str:
    return "Basic " + base64.b64encode(text.encode()).decode()


@pytest.mark.parametrize(
    "header",
    [
        None,
        "",
        "Basic",
        "Basic !!!",
        "Bearer test-password",
        basic("ann:wrong"),
        basic("ben:test-password"),
        basic("ann:"),
        basic("ann"),
        basic("ann:test-password "),
        basic("Ann:test-password"),
        basic(":"),
        basic("änn:test"),
    ],
)
def test_a_missing_or_wrong_sign_in_gets_401_everywhere(app: App, header: str | None) -> None:
    headers = {} if header is None else {"Authorization": header}
    for path in PATHS:
        for method in ("GET", "POST", "DELETE", "PATCH"):
            answer = app.bare.request(method, path, headers=headers)
            assert answer.status_code == 401
            refused(answer, "not_signed_in")


def test_the_right_sign_in(app: App) -> None:
    headers = {"Authorization": basic("ann:test-password")}
    assert app.bare.get("/policies", headers=headers).status_code == 200


def test_two_addresses_need_no_sign_in(app: App) -> None:
    assert app.bare.get("/openapi.json").status_code == 200
    key = good(app.bare.get("/webhook-key"))
    assert key["algorithm"] == "ed25519"
    assert len(bytes.fromhex(key["public_key"])) == 32


def test_the_sign_in_wins_and_changes_nothing(app: App) -> None:
    claim = file(app)
    before = app.changes()
    refused(app.bare.post("/claims", json=body(event_date="2027-03-14")), "not_signed_in")
    refused(app.bare.post(f"/claims/{claim}/withdraw"), "not_signed_in")
    assert app.changes() == before


@pytest.mark.parametrize(
    ("method", "path"),
    [
        ("DELETE", "/policies"),
        ("POST", "/policies/POL-1"),
        ("PUT", "/claims"),
        ("PATCH", "/claims/CLM-1"),
        ("GET", "/claims/CLM-1/documents"),
        ("GET", "/claims/CLM-1/withdraw"),
        ("DELETE", "/claims/CLM-1/appeal"),
        ("GET", "/webhooks"),
        ("GET", "/webhooks/wh_1"),
        ("POST", "/webhook-key"),
    ],
)
def test_a_known_address_with_another_method_gets_405(app: App, method: str, path: str) -> None:
    answer = app.api.request(method, path)
    assert answer.status_code == 405
    refused(answer, "malformed")


@pytest.mark.parametrize("path", ["/none", "/", "/claims/CLM-9", "/policies/POL-9", "/claims/1"])
def test_what_is_not_there_gets_404(app: App, path: str) -> None:
    answer = app.api.get(path)
    assert answer.status_code == 404
    refused(answer, "not_found")


@pytest.mark.parametrize("sent", ["", "{", "[]", "null", "5", '"x"', "\xff"])
def test_a_body_that_is_not_an_object_is_malformed(app: App, sent: str) -> None:
    headers = {"Content-Type": "application/json"}
    for path in ("/claims", "/webhooks", "/claims/CLM-9/documents", "/claims/CLM-9/appeal"):
        answer = app.api.post(path, content=sent.encode("latin-1"), headers=headers)
        assert answer.status_code == 400
        refused(answer, "malformed")


def test_malformed_wins_over_the_other_orders(app: App) -> None:
    refused(send(app, "CLM-9", {**receipt(1), "kind": "letter"}), "malformed")
    refused(app.api.post("/claims/CLM-9/appeal", json={"reason": ""}), "malformed")
    refused(app.api.post("/claims", json=body(policy="POL-9", amount_cents=0)), "malformed")


def test_the_status_of_each_code(app: App) -> None:
    claim = file(app, receipt(20000), event_date="2027-02-20", request_id="one")
    small = file(app, receipt(10))
    full = file(app, *(paper("photo", f"Photo {one}") for one in range(10)), cover="repair")
    sends = f"/claims/{claim}/documents"
    asked = [
        ("/claims", body(request_id="one"), 409, "request_id_used"),
        ("/claims", body(), 409, "already_claimed"),
        (sends, receipt(20000), 409, "already_sent"),
        (f"/claims/{claim}/appeal", {"reason": "x"}, 409, "not_decided"),
        ("/claims", body(policy="x"), 422, "unknown_policy"),
        ("/claims", body(cover="x"), 422, "unknown_cover"),
        ("/claims", body(event_date="2028-01-01"), 422, "event_in_future"),
        ("/claims", body(event_date="2025-01-01"), 422, "outside_policy"),
        ("/claims", body(event_date="2027-01-01"), 422, "too_late"),
        (sends, paper("photo", " "), 422, "bad_document"),
        (f"/claims/{full}/documents", receipt(1), 422, "too_many_documents"),
    ]
    later = [
        (sends, receipt(1), 409, "claim_closed"),
        (f"/claims/{claim}/appeal", {"reason": "x"}, 409, "already_appealed"),
        (f"/claims/{small}/appeal", {"reason": "x"}, 422, "appeal_too_late"),
    ]

    def check(wanted: list[tuple[str, dict[str, object], int, str]]) -> None:
        for path, given, status, code in wanted:
            answer = app.api.post(path, json=given)
            refused(answer, code)
            assert answer.status_code == status

    check(asked)
    for time in (CHECKED, DECIDED, PAID):
        app.to(time)
    good(app.api.post(f"/claims/{claim}/appeal", json={"reason": "x"}))
    app.to("2027-06-01T12:00:00Z")
    check(later)
    back = app.controls.put("/time", json={"now": "2027-05-01T12:00:00Z"})
    refused(back, "bad_time")
    assert back.status_code == 422


@pytest.mark.parametrize("name", ["policy", "cover", "description", "request_id"])
def test_half_a_character_never_breaks_the_claims(app: App, name: str) -> None:
    """JSON can hold half of a pair, which no answer in UTF-8 can give back."""
    sent = json.dumps(body(**{name: "\ud800"}))
    headers = {"Content-Type": "application/json"}
    assert app.api.post("/claims", content=sent, headers=headers).status_code in (400, 422)
    assert app.api.get("/claims").status_code == 200
    assert app.changes() == []


def test_half_a_character_in_a_file_name(app: App) -> None:
    claim = file(app)
    sent = json.dumps({**paper("photo"), "file_name": "\ud800.txt"})
    headers = {"Content-Type": "application/json"}
    answer = app.api.post(f"/claims/{claim}/documents", content=sent, headers=headers)
    assert answer.status_code in (400, 422)
    assert app.api.get(f"/claims/{claim}").status_code == 200
