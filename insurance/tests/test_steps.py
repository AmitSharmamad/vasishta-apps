"""Rules 7 to 15: the steps that come by themselves, their days, and missing documents."""

from typing import Any

import pytest
from calls import body, file, good, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, PAID, at, filed, statuses
from conftest import App


def days(claim: dict[str, Any]) -> list[tuple[str, str]]:
    return [(one["status"], one["at"]) for one in claim["steps"][1:]]


@pytest.mark.parametrize(
    ("day", "checked", "decided", "paid"),
    [
        ("2027-03-22", "2027-03-25T07", "2027-04-01T06", "2027-04-02T06"),
        ("2027-03-23", "2027-03-30T06", "2027-04-02T06", "2027-04-05T06"),
        ("2027-03-25", "2027-04-01T06", "2027-04-06T06", "2027-04-07T06"),
        ("2027-03-26", "2027-04-01T06", "2027-04-06T06", "2027-04-07T06"),
        ("2027-03-28", "2027-04-01T06", "2027-04-06T06", "2027-04-07T06"),
        ("2027-03-29", "2027-04-01T06", "2027-04-06T06", "2027-04-07T06"),
        ("2027-03-18", "2027-03-23T07", "2027-03-30T06", "2027-03-31T06"),
        ("2027-03-17", "2027-03-22T07", "2027-03-25T07", "2027-03-30T06"),
        ("2026-12-24", "2026-12-30T07", "2027-01-05T07", "2027-01-06T07"),
        ("2026-04-29", "2026-05-05T06", "2026-05-08T06", "2026-05-11T06"),
        ("2027-05-05", "2027-05-10T06", "2027-05-13T06", "2027-05-14T06"),
        ("2027-05-14", "2027-05-19T06", "2027-05-24T06", "2027-05-25T06"),
        ("2027-02-20", "2027-02-24T07", "2027-03-01T07", "2027-03-02T07"),
    ],
)
def test_rule_7_8_9_working_days(app: App, day: str, checked: str, decided: str, paid: str) -> None:
    """Easter, Christmas, 1 May 2026, and Ascension and Whit Monday, which are working days."""
    good(app.reset(now=at(f"{day}T12:00:00")))
    claim = file(app, receipt(20000), event_date=day)
    for what, then in [("document_check", checked), ("decision", decided), ("payment", paid)]:
        assert read(app, claim)["next"] == {"what": what, "on": then.partition("T")[0]}
        app.to(f"{then}:00:00Z")
    seen = read(app, claim)
    ends = [f"{one}:00:00Z" for one in (checked, decided, paid)]
    assert days(seen) == list(zip(["in_review", "approved", "paid"], ends, strict=True))
    assert seen["next"] is None


def test_rule_7_the_day_of_filing_is_the_day_in_berlin(app: App) -> None:
    app.to("2027-03-22T22:59:59Z")
    assert read(app, file(app))["next"]["on"] == "2027-03-25"
    app.to("2027-03-22T23:00:00Z")
    assert read(app, file(app, event_date="2027-03-14"))["next"]["on"] == "2027-03-30"


@pytest.mark.parametrize(
    ("before", "then", "statuses"),
    [
        ("2027-03-25T06:59:59Z", CHECKED, ("checking", "in_review")),
        ("2027-04-01T05:59:59Z", DECIDED, ("in_review", "approved")),
        ("2027-04-02T05:59:59Z", PAID, ("approved", "paid")),
    ],
)
def test_rule_10_steps_happen_at_eight(
    app: App, before: str, then: str, statuses: tuple[str, str]
) -> None:
    claim = file(app, receipt(20000))
    app.to(before)
    assert read(app, claim)["status"] == statuses[0]
    app.to(then)
    assert read(app, claim)["status"] == statuses[1]


def test_rule_7_documents_do_not_bring_the_check_forward(app: App) -> None:
    claim = file(app, receipt(20000), paper("repair_report"), cover="repair")
    app.to("2027-03-24T12:00:00Z")
    good(send(app, claim, paper("photo")))
    seen = read(app, claim)
    assert (seen["status"], seen["next"]["on"]) == ("checking", "2027-03-25")


def test_rule_7_a_claim_without_its_documents_waits_30_days(app: App) -> None:
    claim = file(app, paper("photo"), cover="repair")
    app.to(CHECKED)
    seen = read(app, claim)
    assert seen["status"] == "waiting_for_documents"
    assert seen["missing_documents"] == ["receipt", "repair_report"]
    assert seen["documents_due"] == "2027-04-24"
    assert seen["next"] == {"what": "refusal", "on": "2027-04-25"}


def shared(order: list[tuple[str, str]]) -> list[dict[str, Any]]:
    """Two claims of 400.00 in one year of 600.00, filed in this order on Monday 15 March."""
    files = [
        filed(local, claim, f"2027-03-1{number}", 40000)
        for number, (claim, local) in enumerate(order)
    ]
    return [one for claim in files for one in claim]


@pytest.mark.parametrize(
    ("order", "first", "second"),
    [
        (
            [("CLM-2002", "2027-03-15T10:00:00"), ("CLM-2001", "2027-03-15T11:00:00")],
            "CLM-2002",
            "CLM-2001",
        ),
        (
            [("CLM-2002", "2027-03-15T10:00:00"), ("CLM-2001", "2027-03-15T10:00:00")],
            "CLM-2001",
            "CLM-2002",
        ),
        (
            [("CLM-10000", "2027-03-15T10:00:00"), ("CLM-9999", "2027-03-15T10:00:00")],
            "CLM-9999",
            "CLM-10000",
        ),
    ],
)
def test_rule_11_and_31_the_same_morning(
    app: App, order: list[tuple[str, str]], first: str, second: str
) -> None:
    good(app.reset(history=shared(order)))
    app.to("2027-03-23T07:00:00Z")
    assert read(app, first)["sum"]["payout_cents"] == 35000
    assert read(app, second)["sum"]["year_left_cents"] == 20000
    assert read(app, second)["sum"]["payout_cents"] == 15000


@pytest.mark.parametrize(
    ("sent", "decision"),
    [
        ("2027-03-26T12:00:00Z", "2027-04-01"),
        ("2027-03-28T12:00:00Z", "2027-04-01"),
        ("2027-03-30T12:00:00Z", "2027-04-02"),
        ("2027-04-03T12:00:00Z", "2027-04-07"),
    ],
)
def test_rule_12_the_last_document_starts_the_review_at_once(
    app: App, sent: str, decision: str
) -> None:
    """On Good Friday, Easter Sunday, a Tuesday and a Saturday."""
    claim = file(app)
    app.to(sent)
    seen = good(send(app, claim, receipt(20000)))
    assert (seen["status"], seen["documents_due"]) == ("in_review", None)
    assert seen["next"] == {"what": "decision", "on": decision}
    assert seen["steps"][-1]["at"] == sent


def test_rule_13_the_last_day_for_documents_is_included(app: App) -> None:
    sent, late = file(app), file(app, event_date="2027-03-14")
    app.to("2027-04-24T21:59:59Z")
    assert good(send(app, sent, receipt(20000)))["next"]["on"] == "2027-04-28"
    assert read(app, late)["status"] == "waiting_for_documents"
    app.to("2027-04-24T22:00:00Z")
    refused(send(app, late, receipt(20000)), "claim_closed")
    seen = read(app, late)
    assert (seen["status"], seen["refusal"]) == ("refused", "documents_missing")
    assert (seen["decided_on"], seen["next"]) == ("2027-04-25", None)
    assert seen["steps"][-1]["at"] == "2027-04-24T22:00:00Z"
    assert seen["payments"] == []
    assert read(app, sent)["status"] == "in_review"


def test_rule_14_some_of_the_documents_are_not_enough(app: App) -> None:
    claim = file(app, cover="repair")
    app.to("2027-04-10T12:00:00Z")
    seen = good(send(app, claim, receipt(20000)))
    assert seen["status"] == "waiting_for_documents"
    assert seen["missing_documents"] == ["repair_report"]
    assert seen["documents_due"] == "2027-04-24"
    app.to("2027-04-24T22:00:00Z")
    assert read(app, claim)["refusal"] == "documents_missing"


def reject(app: App, document: str) -> dict[str, Any]:
    return good(app.happen("reject_document", document=document, problem="It is unreadable"))


def test_rule_15_a_claim_in_review_waits_again(app: App) -> None:
    claim = file(app, receipt(20000))
    app.to("2027-03-30T12:00:00Z")
    seen = reject(app, "doc_1")
    assert (seen["documents"][0]["status"], seen["documents"][0]["problem"]) == (
        "rejected",
        "It is unreadable",
    )
    assert (seen["status"], seen["documents_due"]) == ("waiting_for_documents", "2027-04-29")
    assert seen["next"] == {"what": "refusal", "on": "2027-04-30"}
    app.to(DECIDED)
    assert read(app, claim)["status"] == "waiting_for_documents"
    again = good(send(app, claim, receipt(20000, "A better scan")))
    assert again["next"] == {"what": "decision", "on": "2027-04-06"}
    app.to("2027-04-07T06:00:00Z")
    done = read(app, claim)
    assert statuses(done) == [
        "checking",
        "in_review",
        "waiting_for_documents",
        "in_review",
        "approved",
        "paid",
    ]
    assert done["sum"]["receipts_cents"] == 20000


def test_rule_15_a_checking_or_waiting_claim_keeps_its_days(app: App) -> None:
    claim = file(app, receipt(20000), paper("photo"), cover="repair")
    app.to("2027-03-24T12:00:00Z")
    seen = reject(app, "doc_2")
    assert (seen["status"], seen["next"]["on"]) == ("checking", "2027-03-25")
    app.to("2027-04-05T12:00:00Z")
    seen = reject(app, "doc_1")
    assert seen["status"] == "waiting_for_documents"
    assert seen["documents_due"] == "2027-04-24"
    assert seen["missing_documents"] == ["receipt", "repair_report"]
    assert read(app, claim) == seen


def test_rule_15_a_rejection_that_leaves_every_kind_moves_nothing(app: App) -> None:
    claim = file(app, receipt(10000, "One"), receipt(9000, "Two"), paper("photo"))
    app.to("2027-03-30T12:00:00Z")
    reject(app, "doc_3")
    seen = reject(app, "doc_1")
    assert (seen["status"], seen["next"]["on"]) == ("in_review", "2027-04-01")
    app.to(DECIDED)
    assert read(app, claim)["sum"]["payout_cents"] == 4000


def test_rule_15_a_rejection_before_the_check(app: App) -> None:
    claim = file(app, receipt(20000))
    reject(app, "doc_1")
    app.to(CHECKED)
    assert read(app, claim)["status"] == "waiting_for_documents"


def test_the_status_of_a_policy_goes_by_today(app: App) -> None:
    def status() -> str:
        found: str = good(app.api.get("/policies/POL-1"))["status"]
        return found

    good(app.reset(now=at("2026-03-09T23:59:59")))
    assert status() == "not_started"
    refused(app.api.post("/claims", json=body(event_date="2026-03-09")), "outside_policy")
    app.to("2026-03-09T23:00:00Z")
    assert status() == "active"
    app.to("2028-03-09T22:59:59Z")
    assert status() == "active"
    app.to("2028-03-09T23:00:00Z")
    assert status() == "ended"
