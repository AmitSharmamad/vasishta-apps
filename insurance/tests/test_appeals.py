"""Rules 32 to 41: withdrawing a claim, and the one appeal against a decision."""

from typing import Any

import pytest
from calls import body, file, good, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, PAID, decided, filed, left, statuses, with_cover
from conftest import App
from httpx import Response


def appeal(app: App, claim: str, *documents: dict[str, Any]) -> Response:
    given = {"reason": "Look again", "documents": list(documents)}
    return app.api.post(f"/claims/{claim}/appeal", json=given)


def refuse(app: App, claim: str, code: str, *documents: dict[str, Any]) -> None:
    """Refused with this code, and by rule 44 nothing is changed."""
    before = app.changes()
    refused(appeal(app, claim, *documents), code)
    assert app.changes() == before


def paid(app: App, claimed: int, *receipts: int) -> str:
    """A claim filed now and paid on Friday 2 April; an appeal then is decided on 16 April."""
    claim: str = decided(app, *receipts, amount_cents=claimed)["id"]
    app.to(PAID)
    assert read(app, claim)["status"] == "paid"
    return claim


APPEALED = "2027-04-16T06:00:00Z"


def test_rule_32_a_claim_is_withdrawn_until_the_decision(app: App) -> None:
    checking = file(app)
    waiting = file(app, event_date="2027-03-14")
    review = file(app, receipt(20000), event_date="2027-03-13")
    answer = app.api.post(f"/claims/{checking}/withdraw")
    assert (answer.status_code, answer.json()["status"]) == (200, "withdrawn")
    app.to(CHECKED)
    for claim in (waiting, review):
        seen = good(app.api.post(f"/claims/{claim}/withdraw"))
        assert (seen["status"], seen["next"]) == ("withdrawn", None)
    app.to("2027-06-01T12:00:00Z")
    for claim in (checking, waiting, review):
        seen = read(app, claim)
        assert (seen["status"], statuses(seen)[-1], seen["payments"]) == (
            "withdrawn",
            "withdrawn",
            [],
        )
        refused(app.api.post(f"/claims/{claim}/withdraw"), "claim_closed")


def test_rule_32_a_decided_claim_is_not_withdrawn(app: App) -> None:
    claim = decided(app, 20000)["id"]
    refused(app.api.post(f"/claims/{claim}/withdraw"), "claim_closed")
    app.to(PAID)
    refused(app.api.post(f"/claims/{claim}/withdraw"), "claim_closed")
    good(appeal(app, claim))
    refused(app.api.post(f"/claims/{claim}/withdraw"), "claim_closed")
    refused(app.api.post("/claims/CLM-9/withdraw"), "not_found")


def test_rule_32_a_refused_claim_is_not_withdrawn(app: App) -> None:
    claim = decided(app, 5000)["id"]
    refused(app.api.post(f"/claims/{claim}/withdraw"), "claim_closed")


def test_rule_33_the_event_is_claimed_again(app: App) -> None:
    first = file(app, receipt(20000), event_date="2027-02-20")
    good(app.api.post(f"/claims/{first}/withdraw"))
    again = good(app.api.post("/claims", json=body(event_date="2027-02-20")))
    assert (again["id"], again["documents"]) == ("CLM-1002", [])
    good(send(app, again["id"], receipt(20000)))
    good(app.api.post(f"/claims/{again['id']}/withdraw"))
    app.to("2027-03-22T23:00:00Z")
    refused(app.api.post("/claims", json=body(event_date="2027-02-20")), "too_late")


@pytest.mark.parametrize(
    ("receipts", "until", "last", "after"),
    [
        ([20000], "2027-04-29", "2027-04-29T21:59:59Z", "2027-04-29T22:00:00Z"),
        ([5000], "2027-04-29", "2027-04-29T21:59:59Z", "2027-04-29T22:00:00Z"),
        ([], "2027-05-23", "2027-05-23T21:59:59Z", "2027-05-23T22:00:00Z"),
    ],
)
def test_rule_34_the_last_day_to_appeal(
    app: App, receipts: list[int], until: str, last: str, after: str
) -> None:
    """A claim approved and one refused on 1 April, and one refused by rule 13 on 25 April."""
    papers = [receipt(cents) for cents in receipts]
    first, second = file(app, *papers), file(app, *papers, event_date="2027-03-14")
    app.to(last)
    assert read(app, first)["appeal_until"] == until
    seen = good(appeal(app, first))
    assert (seen["status"], seen["appeal"]["made_on"]) == ("appealed", until)
    app.to(after)
    refuse(app, second, "appeal_too_late")


def test_rule_34_one_appeal_only(app: App) -> None:
    claim = paid(app, 20000, 20000)
    good(appeal(app, claim))
    refuse(app, claim, "already_appealed")
    app.to(APPEALED)
    assert read(app, claim)["appeal"]["result"] == "turned_down"
    refuse(app, claim, "already_appealed")


@pytest.mark.parametrize("reason", ["x", "x" * 2000])
def test_rule_35_reasons_that_are_allowed(app: App, reason: str) -> None:
    claim = paid(app, 20000, 20000)
    answer = app.api.post(f"/claims/{claim}/appeal", json={"reason": reason})
    assert answer.status_code == 200
    assert good(answer)["appeal"]["reason"] == reason


def test_rule_35_bad_appeals_are_malformed(app: App) -> None:
    claim = paid(app, 20000, 20000)
    eleven = [receipt(1, f"New {one}") for one in range(11)]
    for given in (
        {},
        {"reason": ""},
        {"reason": " \n"},
        {"reason": "x" * 2001},
        {"reason": "x", "amount_cents": 5},
        {"reason": "x", "documents": eleven},
        {"reason": "x", "documents": [{**receipt(1), "colour": "red"}]},
    ):
        refused(app.api.post(f"/claims/{claim}/appeal", json=given), "malformed")
    assert read(app, claim)["status"] == "paid"


def test_rule_35_one_refused_document_refuses_the_appeal(app: App) -> None:
    claim = paid(app, 30000, 20000)
    new, wrong = receipt(10000, "New"), {**paper("photo"), "amount_cents": 1}
    refuse(app, claim, "bad_document", new, wrong)
    refuse(app, claim, "already_sent", new, receipt(10000, "Receipt 0"))
    refuse(app, claim, "already_sent", new, new)
    seen = good(appeal(app, claim, new, paper("photo")))
    assert [(one["id"], one["with_appeal"]) for one in seen["documents"]] == [
        ("doc_1", False),
        ("doc_2", True),
        ("doc_3", True),
    ]


def test_rule_35_and_23_ten_documents_with_those_of_the_appeal(app: App) -> None:
    claim = paid(app, 30000, *[2000] * 8)
    new = [receipt(1000, f"New {one}") for one in range(3)]
    refuse(app, claim, "too_many_documents", *new)
    assert len(good(appeal(app, claim, *new[:2]))["documents"]) == 10


def test_rule_36_ten_working_days_over_easter(app: App) -> None:
    good(app.reset(history=filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000)))
    seen = good(appeal(app, "CLM-1"))
    assert seen["next"] == {"what": "appeal_decision", "on": "2027-04-07"}
    refused(send(app, "CLM-1", paper("photo")), "claim_closed")
    refused(app.api.post("/claims/CLM-1/withdraw"), "claim_closed")
    app.to("2027-04-07T05:59:59Z")
    assert read(app, "CLM-1")["status"] == "appealed"
    app.to("2027-04-07T06:00:00Z")
    seen = read(app, "CLM-1")
    assert (seen["status"], seen["next"]) == ("paid", None)
    assert (seen["appeal"]["result"], seen["appeal"]["decided_on"]) == (
        "turned_down",
        "2027-04-07",
    )


def test_rule_38_a_higher_payout_is_paid_up(app: App) -> None:
    claim = paid(app, 30000, 20000)
    good(appeal(app, claim, receipt(15000, "New")))
    assert left(app, 1) == 40000
    app.to(APPEALED)
    seen = read(app, claim)
    assert (seen["status"], seen["appeal"]["result"]) == ("approved", "accepted")
    assert (seen["sum"]["year_left_cents"], seen["sum"]["counted_cents"]) == (60000, 30000)
    assert seen["next"] == {"what": "payment", "on": "2027-04-19"}
    assert left(app, 1) == 30000
    refuse(app, claim, "already_appealed")
    app.to("2027-04-19T06:00:00Z")
    seen = read(app, claim)
    assert seen["payments"] == [
        {"paid_on": "2027-04-02", "cents": 15000},
        {"paid_on": "2027-04-19", "cents": 10000},
    ]
    assert (seen["status"], seen["sum"]["payout_cents"]) == ("paid", 25000)
    refuse(app, claim, "already_appealed")


def test_rule_38_one_cent_more_is_higher(app: App) -> None:
    claim = paid(app, 30000, 20000)
    good(appeal(app, claim, receipt(1, "New")))
    app.to("2027-04-19T06:00:00Z")
    assert [one["cents"] for one in read(app, claim)["payments"]] == [15000, 1]


def test_rule_39_the_same_payout_is_turned_down(app: App) -> None:
    claim = paid(app, 20000, 20000)
    before = read(app, claim)
    good(appeal(app, claim, receipt(15000, "New")))
    app.to(APPEALED)
    seen = read(app, claim)
    assert (seen["status"], seen["appeal"]["result"]) == ("paid", "turned_down")
    assert (seen["sum"], seen["payments"]) == (before["sum"], before["payments"])
    assert left(app, 1) == 40000


@pytest.mark.parametrize(("other", "payout"), [(20000, 35000), (30000, 25000)])
def test_rule_37_what_the_claim_used_is_left_for_it(app: App, other: int, payout: int) -> None:
    """300.00 used by the claim itself; with the other claim 100.00 or nothing is left."""
    second = file(app, receipt(other), amount_cents=other, event_date="2027-03-14")
    claim = paid(app, 40000, 30000)
    assert read(app, second)["status"] == "paid"
    good(appeal(app, claim, receipt(10000, "New")))
    app.to("2027-04-19T06:00:00Z")
    seen = read(app, claim)
    assert seen["status"] == "paid"
    assert seen["sum"]["payout_cents"] == sum(one["cents"] for one in seen["payments"]) == payout
    assert left(app, 1) == 0


def test_rule_37_a_refused_claim_finds_what_is_left_now(app: App) -> None:
    """The year is used up while the first claim waits for its documents."""
    good(app.reset(policies=with_cover(limit_per_year_cents=40000)))
    first = file(app, amount_cents=40000)
    file(app, receipt(40000), amount_cents=40000, event_date="2027-03-14")
    app.to("2027-04-26T12:00:00Z")
    good(appeal(app, first, receipt(40000)))
    app.to("2027-05-10T06:00:00Z")
    seen = read(app, first)
    assert (seen["status"], seen["refusal"]) == ("refused", "year_used_up")
    assert seen["appeal"]["result"] == "turned_down"


@pytest.mark.parametrize(
    ("documents", "refusal"),
    [
        ([], "documents_missing"),
        ([receipt(20000)], "documents_missing"),
        ([paper("repair_report")], "documents_missing"),
        ([receipt(5000), paper("repair_report")], "below_excess"),
    ],
)
def test_rule_39_the_refusal_that_holds_now(
    app: App, documents: list[dict[str, Any]], refusal: str
) -> None:
    claim = file(app, cover="repair")
    app.to("2027-04-26T12:00:00Z")
    assert good(appeal(app, claim, *documents))["next"]["on"] == "2027-05-10"
    app.to("2027-05-10T06:00:00Z")
    seen = read(app, claim)
    assert (seen["status"], seen["refusal"]) == ("refused", refusal)
    assert (seen["appeal"]["result"], seen["payments"]) == ("turned_down", [])


def test_rule_38_a_refused_claim_is_approved_and_paid(app: App) -> None:
    claim = file(app, receipt(20000), cover="repair")
    app.to("2027-04-26T12:00:00Z")
    good(appeal(app, claim, paper("repair_report")))
    app.to("2027-05-10T06:00:00Z")
    seen = read(app, claim)
    assert (seen["status"], seen["refusal"]) == ("approved", None)
    assert seen["next"] == {"what": "payment", "on": "2027-05-11"}
    app.to("2027-05-11T06:00:00Z")
    seen = read(app, claim)
    assert seen["payments"] == [{"paid_on": "2027-05-11", "cents": 15000}]
    assert statuses(seen) == [
        "checking",
        "waiting_for_documents",
        "refused",
        "appealed",
        "approved",
        "paid",
    ]


def test_rule_37_a_document_rejected_before_still_counts_for_nothing(app: App) -> None:
    claim = file(app, receipt(20000, "Dark"), receipt(6000, "Clear"))
    good(app.happen("reject_document", document="doc_1", problem="Dark"))
    app.to(PAID)
    good(appeal(app, claim))
    app.to(APPEALED)
    assert read(app, claim)["sum"]["payout_cents"] == 1000


def test_only_a_document_of_the_appeal_is_rejected_then(app: App) -> None:
    claim = paid(app, 30000, 20000)
    refused(app.happen("reject_document", document="doc_1", problem="Dark"), "claim_closed")
    good(appeal(app, claim, receipt(10000, "New")))
    refused(app.happen("reject_document", document="doc_1", problem="Dark"), "claim_closed")
    seen = good(app.happen("reject_document", document="doc_2", problem="Dark"))
    assert (seen["status"], seen["next"]["on"]) == ("appealed", "2027-04-16")
    refused(app.happen("reject_document", document="doc_2", problem="Dark"), "claim_closed")
    app.to(APPEALED)
    assert read(app, claim)["appeal"]["result"] == "turned_down"


def test_a_document_is_rejected_once_and_must_be_there(app: App) -> None:
    file(app, receipt(20000))
    good(app.happen("reject_document", document="doc_1", problem="Dark"))
    refused(app.happen("reject_document", document="doc_1", problem="Dark"), "claim_closed")
    refused(app.happen("reject_document", document="doc_9", problem="Dark"), "not_found")


def test_pay_makes_the_payment_today(app: App) -> None:
    claim = file(app, receipt(20000))
    refused(app.happen("pay", claim=claim), "claim_closed")
    refused(app.happen("pay", claim="CLM-9"), "not_found")
    app.to("2027-04-01T12:00:00Z")
    seen = good(app.happen("pay", claim=claim))
    assert (seen["status"], seen["next"]) == ("paid", None)
    assert seen["payments"] == [{"paid_on": "2027-04-01", "cents": 15000}]
    refused(app.happen("pay", claim=claim), "claim_closed")
    app.to("2027-04-05T12:00:00Z")
    assert read(app, claim)["payments"] == seen["payments"]


def test_pay_after_an_appeal_pays_the_rest(app: App) -> None:
    claim = paid(app, 30000, 20000)
    good(appeal(app, claim, receipt(10000, "New")))
    app.to(APPEALED)
    seen = good(app.happen("pay", claim=claim))
    assert [one["cents"] for one in seen["payments"]] == [15000, 10000]


def test_rule_41_the_first_broken_rule_is_the_error(app: App) -> None:
    wrong = {**paper("photo"), "amount_cents": 1}
    refuse(app, "CLM-9", "not_found", wrong)
    withdrawn = file(app, event_date="2027-03-12")
    good(app.api.post(f"/claims/{withdrawn}/withdraw"))
    refuse(app, withdrawn, "claim_closed", wrong)
    claim, waiting = file(app, receipt(20000)), file(app, event_date="2027-03-14")
    refuse(app, claim, "not_decided", wrong)
    app.to(CHECKED)
    refuse(app, claim, "not_decided", wrong)
    refuse(app, waiting, "not_decided", wrong)
    app.to(DECIDED)
    refuse(app, claim, "not_decided", wrong)
    app.to(PAID)
    good(appeal(app, claim))
    app.to("2027-07-01T12:00:00Z")
    refuse(app, claim, "already_appealed", wrong)
    refuse(app, waiting, "appeal_too_late", wrong)
