"""Rules 16 to 25: what a document is, what is refused, and in which order."""

import base64
import json
from hashlib import sha256
from typing import Any

import pytest
from calls import file, good, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, PAID, filed
from conftest import App

PNG = b"\x89PNG\r\n\x1a\n"
JPEG = b"\xff\xd8\xff"
PDF = b"%PDF-"
KINDS = [
    "cancellation_notice",
    "loss_report",
    "medical_report",
    "repair_report",
    "damage_report",
    "photo",
]


def coded(name: str, content: bytes) -> dict[str, Any]:
    return {"kind": "photo", "file_name": name, "base64": base64.b64encode(content).decode()}


def refuse(app: App, claim: str, document: dict[str, Any], code: str = "bad_document") -> None:
    """Refused with this code, and by rule 44 nothing is changed."""
    before = app.changes()
    refused(send(app, claim, document), code)
    assert app.changes() == before


@pytest.mark.parametrize("cents", [1, 10_000_000])
def test_rule_16_a_receipt_has_its_total(app: App, cents: int) -> None:
    answer = send(app, file(app), receipt(cents))
    assert answer.status_code == 201
    assert good(answer)["documents"][0]["amount_cents"] == cents


@pytest.mark.parametrize("cents", [0, -5, 10_000_001, "5", 1.5])
def test_rule_16_a_total_out_of_range(app: App, cents: object) -> None:
    refuse(app, file(app), {**receipt(1), "amount_cents": cents}, "malformed")


def test_rule_16_an_unknown_kind(app: App) -> None:
    refuse(app, file(app), paper("letter"), "malformed")


@pytest.mark.parametrize("kind", KINDS)
def test_rule_17_only_a_receipt_has_an_amount(app: App, kind: str) -> None:
    claim = file(app)
    refuse(app, claim, {**paper(kind), "amount_cents": 100})
    assert good(send(app, claim, paper(kind)))["documents"][0]["amount_cents"] is None


@pytest.mark.parametrize(
    ("name", "content"),
    [
        ("a.pdf", PDF),
        ("a.PDF", PDF + b"1.7"),
        ("a.jpg", JPEG),
        ("a.JpG", JPEG),
        ("a.jpeg", JPEG + b"x"),
        ("a.JPEG", JPEG),
        ("a.png", PNG),
        ("a.PNG", PNG + b"x"),
        ("a.txt", b"x"),
        ("a.TXT", "Straße".encode()),
        ("x" * 96 + ".txt", b"x"),
    ],
)
def test_rule_18_to_21_files_that_are_taken(app: App, name: str, content: bytes) -> None:
    seen = good(send(app, file(app), coded(name, content)))["documents"][0]
    assert (seen["file_name"], seen["size_bytes"]) == (name, len(content))
    assert seen["sha256"] == sha256(content).hexdigest()


@pytest.mark.parametrize("name", ["a", "a.docx", "a.pdf.exe", "txt", "a.txt ", "a.gif"])
def test_rule_18_other_endings_are_refused(app: App, name: str) -> None:
    refuse(app, file(app), {**paper("photo"), "file_name": name})


def test_rule_18_a_name_that_is_too_long_is_refused(app: App) -> None:
    """The code is left open: RULES.md names both malformed and bad_document for it."""
    claim = file(app)
    answer = send(app, claim, {**paper("photo"), "file_name": "x" * 97 + ".txt"})
    assert answer.status_code in (400, 422)
    assert read(app, claim)["documents"] == []


@pytest.mark.parametrize(
    "document",
    [
        {"kind": "photo", "file_name": "a.txt"},
        {**coded("a.txt", b"a"), "text": "a"},
        {"kind": "photo", "file_name": "a.pdf", "text": "%PDF-1.7"},
        {"kind": "photo", "file_name": "a.jpg", "base64": "_9j_"},
        {"kind": "photo", "file_name": "a.pdf", "base64": "JVBERi0"},
        {"kind": "photo", "file_name": "a.jpg", "base64": "/9j/\n"},
        {"kind": "photo", "file_name": "a.jpg", "base64": "/9\nj/"},
        {"kind": "photo", "file_name": "a.jpg", "base64": " /9j/"},
        {"kind": "photo", "file_name": "a.jpg", "base64": "/9j/é"},
    ],
)
def test_rule_19_the_content_is_in_one_field(app: App, document: dict[str, Any]) -> None:
    refuse(app, file(app), document)


@pytest.mark.parametrize(
    ("name", "content"),
    [
        ("a.pdf", b"%PDF"),
        ("a.pdf", b" %PDF-1.7"),
        ("a.pdf", JPEG),
        ("a.jpg", b"\xff\xd8"),
        ("a.jpeg", PNG),
        ("a.png", PNG[:7]),
        ("a.png", JPEG),
        ("a.txt", b"\xff\xfe"),
        ("a.txt", b" \n\t"),
        ("a.txt", b""),
        ("a.pdf", b""),
    ],
)
def test_rule_20_a_file_is_what_its_name_says(app: App, name: str, content: bytes) -> None:
    refuse(app, file(app), coded(name, content))


def test_rule_20_the_largest_file(app: App) -> None:
    claim = file(app)
    refuse(app, claim, coded("a.pdf", PDF + b"x" * 1_999_996))
    refuse(app, claim, paper("photo", "é" * 1_000_000 + "x"))
    good(send(app, claim, coded("a.pdf", PDF + b"x" * 1_999_995)))
    seen = good(send(app, claim, paper("photo", "é" * 1_000_000)))
    assert [one["size_bytes"] for one in seen["documents"]] == [2_000_000, 2_000_000]


def test_rule_20_a_text_that_is_not_utf_8_is_refused(app: App) -> None:
    claim = file(app)
    sent = json.dumps(paper("photo", "\ud800")).encode()
    headers = {"Content-Type": "application/json"}
    answer = app.api.post(f"/claims/{claim}/documents", content=sent, headers=headers)
    assert answer.status_code in (400, 422)
    assert read(app, claim)["documents"] == []


def test_rule_21_the_content_is_not_kept_or_read(app: App) -> None:
    claim = file(app, receipt(20000, "Total 999.00 EUR"))
    assert "999.00" not in app.controls.get("/changes").text
    app.to(DECIDED)
    assert read(app, claim)["sum"]["receipts_cents"] == 20000


def test_rule_22_the_same_content_is_taken_once(app: App) -> None:
    claim = file(app, receipt(100, "Same"))
    refuse(app, claim, receipt(100, "Same"), "already_sent")
    refuse(app, claim, paper("photo", "Same"), "already_sent")
    refuse(app, claim, coded("other.txt", b"Same"), "already_sent")
    good(app.happen("reject_document", document="doc_1", problem="Dark"))
    refuse(app, claim, receipt(100, "Same"), "already_sent")
    good(send(app, claim, receipt(100, "same")))
    file(app, receipt(100, "Same"), event_date="2027-03-14")


def full(app: App, **changes: object) -> str:
    """A claim with 10 documents, the first one rejected."""
    claim = file(app, *(receipt(100, f"Receipt {one}") for one in range(10)), **changes)
    good(app.happen("reject_document", document="doc_1", problem="Dark"))
    return claim


def test_rule_23_a_claim_holds_ten(app: App) -> None:
    claim = full(app)
    assert len(read(app, claim)["documents"]) == 10
    refuse(app, claim, receipt(100), "too_many_documents")
    sent = app.happen("send_document", claim=claim, sender="Shop", **receipt(100))
    refused(sent, "too_many_documents")


def test_rule_24_documents_are_taken_until_the_decision(app: App) -> None:
    claim, waiting = file(app, receipt(10000)), file(app, event_date="2027-03-14")
    app.to(CHECKED)
    good(send(app, waiting, paper("photo")))
    app.to("2027-03-31T12:00:00Z")
    seen = good(send(app, claim, receipt(5000, "Another")))
    assert (seen["status"], seen["next"]["on"]) == ("in_review", "2027-04-01")
    app.to(DECIDED)
    assert read(app, claim)["sum"]["receipts_cents"] == 15000
    refuse(app, claim, paper("photo"), "claim_closed")
    app.to(PAID)
    refuse(app, claim, paper("photo"), "claim_closed")
    good(app.api.post(f"/claims/{claim}/appeal", json={"reason": "More"}))
    refuse(app, claim, paper("photo"), "claim_closed")


def test_rule_24_a_refused_or_withdrawn_claim_takes_none(app: App) -> None:
    good(app.reset(history=filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 5000)))
    refuse(app, "CLM-1", paper("photo"), "claim_closed")
    claim = file(app)
    good(app.api.post(f"/claims/{claim}/withdraw"))
    refuse(app, claim, paper("photo"), "claim_closed")


def test_rule_25_the_first_broken_rule_is_the_error(app: App) -> None:
    wrong = {**paper("photo", "Receipt 2"), "amount_cents": 5}
    claim = full(app)
    refuse(app, "CLM-9", wrong, "not_found")
    refuse(app, claim, wrong, "too_many_documents")
    refuse(app, claim, receipt(5, "Receipt 2"), "too_many_documents")
    good(app.api.post(f"/claims/{claim}/withdraw"))
    refuse(app, claim, wrong, "claim_closed")
    refuse(app, file(app, receipt(5, "Receipt 2")), wrong, "bad_document")


def test_somebody_else_sends_a_document(app: App) -> None:
    claim = file(app)
    app.to(CHECKED)
    sent = app.happen("send_document", claim=claim, sender="Handy Klinik", **receipt(20000))
    seen = good(sent)
    assert seen["status"] == "in_review"
    assert seen["documents"][0]["sent_by"] == "Handy Klinik"
    again = app.happen("send_document", claim=claim, sender="Shop", **receipt(20000))
    refused(again, "already_sent")
    wrong = {**paper("photo"), "amount_cents": 1}
    refused(app.happen("send_document", claim=claim, sender="Shop", **wrong), "bad_document")
    refused(app.happen("send_document", claim="CLM-9", sender="S", **receipt(1)), "not_found")
