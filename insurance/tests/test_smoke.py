"""The app stands up: a claim is filed, documented, decided, paid and told of; data is kept."""

import json
from pathlib import Path

from calls import body, file, good, inbox, read, receipt, refused
from conftest import App, started
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

from app.data import Data, loaded

DATA = Path(__file__).parent.parent / "data" / "insurance.json"


def test_a_claim_goes_from_filing_to_payment(app: App) -> None:
    claim = file(app, receipt(20000))
    assert read(app, claim)["next"] == {"what": "document_check", "on": "2027-03-25"}
    app.to("2027-03-25T07:00:00Z")
    assert read(app, claim)["next"] == {"what": "decision", "on": "2027-04-01"}
    app.to("2027-04-02T06:00:00Z")
    seen = read(app, claim)
    assert seen["status"] == "paid"
    assert seen["payments"] == [{"paid_on": "2027-04-02", "cents": 15000}]
    assert [(one["id"], one["change"]) for one in app.changes()] == [(claim, "added")]


def test_a_delivery_is_signed_and_sent_again(app: App) -> None:
    with inbox() as box:
        box.codes = [500]
        good(app.api.post("/webhooks", json={"url": box.url, "events": ["documents.needed"]}))
        claim = file(app)
        app.to("2027-03-25T07:00:00Z")
        first, second = box.wait(2)
    assert first.body == second.body
    assert first.headers["X-Harbour-Delivery"] == second.headers["X-Harbour-Delivery"]
    key = bytes.fromhex(good(app.bare.get("/webhook-key"))["public_key"])
    signed = first.headers["X-Harbour-Time"].encode() + first.body
    signature = bytes.fromhex(first.headers["X-Harbour-Signature"])
    Ed25519PublicKey.from_public_bytes(key).verify(signature, signed)
    told = json.loads(first.body)
    assert (told["type"], told["claim"]["id"]) == ("documents.needed", claim)
    assert told["claim"] == read(app, claim)


def test_a_restart_keeps_the_data_and_the_key(app: App) -> None:
    claim = file(app, receipt(20000))
    store, again = started(app.path, app.clock)
    assert read(again, claim) == read(app, claim)
    assert again.changes() == app.changes()
    assert again.bare.get("/webhook-key").json() == app.bare.get("/webhook-key").json()
    store.file.close()


def test_the_sign_in_wins_over_every_other_error(app: App) -> None:
    refused(app.bare.get("/policies"), "not_signed_in")
    refused(app.bare.post("/claims", content="{"), "not_signed_in")
    refused(app.bare.get("/claims", auth=("ann", "wrong")), "not_signed_in")
    refused(app.api.post("/claims", content="{"), "malformed")
    refused(app.api.post("/claims", json=body(colour="red")), "malformed")


def test_the_api_file_describes_every_operation(app: App) -> None:
    spec = app.bare.get("/openapi.json").json()
    operations = [one for path in spec["paths"].values() for one in path.values()]
    assert spec["openapi"].startswith("3.1")
    assert spec["servers"] == [{"url": "http://127.0.0.1:4107"}]
    assert len(operations) == 11
    assert all(one["summary"] and one["description"] for one in operations)


def test_the_starting_data_goes_through_the_rules() -> None:
    book = loaded(Data.model_validate(json.loads(DATA.read_text())))
    assert len(book.claims) == 16
    assert {one.status for one in book.claims.values()} == {
        "checking",
        "waiting_for_documents",
        "in_review",
        "approved",
        "paid",
        "refused",
        "appealed",
        "withdrawn",
    }


def test_the_date_of_an_answer_is_the_apps_own_time(app: App) -> None:
    app.controls.put("/time", json={"now": "2027-03-23T09:00:00+01:00"}).raise_for_status()
    for client in (app.api, app.bare):
        assert client.get("/policies").headers.get_list("date") == ["Tue, 23 Mar 2027 08:00:00 GMT"]
