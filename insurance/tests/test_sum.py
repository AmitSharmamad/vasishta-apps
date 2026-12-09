"""Rules 26 to 31: the payout, the yearly limit that several claims share, insurance years."""

import pytest
from calls import file, good, paper, read, receipt, send
from claims import CHECKED, DECIDED, at, decided, left, starting, with_cover
from conftest import SMALL, App, cover


@pytest.mark.parametrize(
    ("claimed", "receipts", "covered", "counted", "payout"),
    [
        (33900, [33900], 33900, 33900, 28900),
        (50000, [48000], 48000, 40000, 35000),
        (20000, [30000], 20000, 20000, 15000),
        (30000, [12000, 8000], 20000, 20000, 15000),
        (40000, [40000], 40000, 40000, 35000),
        (40001, [40001], 40001, 40000, 35000),
        (5001, [5001], 5001, 5001, 1),
        (10_000_000, [10_000_000, 10_000_000], 10_000_000, 40000, 35000),
    ],
)
def test_rule_26_the_sum(
    app: App, claimed: int, receipts: list[int], covered: int, counted: int, payout: int
) -> None:
    claim = decided(app, *receipts, amount_cents=claimed)
    assert claim["status"] == "approved"
    assert claim["sum"] == {
        "claimed_cents": claimed,
        "receipts_cents": sum(receipts),
        "covered_cents": covered,
        "limit_per_claim_cents": 40000,
        "year_left_cents": 60000,
        "counted_cents": counted,
        "excess_cents": 5000,
        "payout_cents": payout,
    }
    assert left(app, 1) == 60000 - counted


def test_rule_26_to_28_the_examples(app: App) -> None:
    """CLM-7288 from the starting data, then a later claim of the same year, then a third."""
    good(app.controls.post("/reset", json=starting()))
    assert left(app, 1, "POL-22964", "repair") == 9000
    papers = [receipt(48000), paper("repair_report")]
    repair = {"policy": "POL-22964", "cover": "repair", "amount_cents": 50000}
    first = file(app, *papers, **repair)
    second = file(app, *papers, **repair, event_date="2027-03-16")
    app.to(DECIDED)
    seen = read(app, first)["sum"]
    names = ("covered_cents", "year_left_cents", "counted_cents", "payout_cents")
    assert [seen[name] for name in names] == [48000, 9000, 9000, 4000]
    assert left(app, 1, "POL-22964", "repair") == 0
    assert read(app, second)["refusal"] == "year_used_up"


def test_rule_26_rejected_receipts_count_for_nothing(app: App) -> None:
    file(app, receipt(10000, "One"), receipt(9000, "Two"), paper("photo"))
    good(app.happen("reject_document", document="doc_2", problem="Dark"))
    app.to(DECIDED)
    assert read(app, "CLM-1001")["sum"]["receipts_cents"] == 10000


def test_rule_27_the_year_is_used_by_the_counted_amount(app: App) -> None:
    claim = decided(app, 20000, amount_cents=30000)
    assert (claim["sum"]["counted_cents"], claim["sum"]["payout_cents"]) == (20000, 15000)
    years = good(app.api.get("/policies/POL-1"))["covers"][0]["years"]
    assert [(one["used_cents"], one["left_cents"]) for one in years] == [(0, 60000), (20000, 40000)]


@pytest.mark.parametrize("cents", [1, 4999, 5000])
def test_rule_28_not_more_than_the_excess(app: App, cents: int) -> None:
    claim = decided(app, cents)
    assert (claim["status"], claim["refusal"]) == ("refused", "below_excess")
    assert (claim["decided_on"], claim["next"]) == ("2027-04-01", None)
    assert left(app, 1) == 60000


@pytest.mark.parametrize(
    ("limit", "status", "refusal"),
    [
        (40000, "refused", "year_used_up"),
        (40001, "refused", "below_excess"),
        (45000, "refused", "below_excess"),
        (45001, "approved", None),
    ],
)
def test_rule_28_what_the_first_claim_leaves(
    app: App, limit: int, status: str, refusal: str | None
) -> None:
    good(app.reset(policies=with_cover(limit_per_year_cents=limit)))
    file(app, receipt(40000), amount_cents=40000)
    second = file(app, receipt(40000), amount_cents=40000, event_date="2027-03-14")
    app.to(DECIDED)
    seen = read(app, second)
    assert (seen["status"], seen["refusal"]) == (status, refusal)
    assert left(app, 1) == (0 if status == "approved" else limit - 40000)


def test_rule_28_no_excess(app: App) -> None:
    good(app.reset(policies=with_cover(excess_cents=0, limit_per_year_cents=1)))
    file(app, receipt(1))
    second = file(app, receipt(1), event_date="2027-03-14")
    app.to(DECIDED)
    assert read(app, "CLM-1001")["sum"]["payout_cents"] == 1
    assert read(app, second)["refusal"] == "year_used_up"


def test_rule_28_year_used_up_wins_over_below_excess(app: App) -> None:
    good(app.reset(policies=with_cover(limit_per_year_cents=40000)))
    file(app, receipt(40000), amount_cents=40000)
    small = file(app, receipt(100), event_date="2027-03-14")
    app.to(DECIDED)
    assert read(app, small)["refusal"] == "year_used_up"


def test_rule_29_years(app: App) -> None:
    policies = [
        {"id": name, "name": name, "starts": starts, "ends": ends, "covers": [cover("plain")]}
        for name, starts, ends in [
            ("A", "2027-03-01", "2029-06-30"),
            ("B", "2026-01-01", "2027-12-31"),
            ("C", "2026-03-10", "2027-03-10"),
            ("D", "2027-03-01", "2027-03-01"),
        ]
    ]
    good(app.reset(policies=policies))

    def years(name: str) -> list[tuple[str, str]]:
        found = good(app.api.get(f"/policies/{name}"))["covers"][0]["years"]
        return [(one["first_day"], one["last_day"]) for one in found]

    assert years("A") == [
        ("2027-03-01", "2028-02-29"),
        ("2028-03-01", "2029-02-28"),
        ("2029-03-01", "2029-06-30"),
    ]
    assert years("B") == [("2026-01-01", "2026-12-31"), ("2027-01-01", "2027-12-31")]
    assert years("C") == [("2026-03-10", "2027-03-09"), ("2027-03-10", "2027-03-10")]
    assert years("D") == [("2027-03-01", "2027-03-01")]


def test_rule_30_a_claim_belongs_to_the_year_of_its_event(app: App) -> None:
    old = file(app, receipt(40000), amount_cents=40000, event_date="2027-03-09")
    new = file(app, receipt(40000), amount_cents=40000, event_date="2027-03-10")
    app.to(DECIDED)
    assert [read(app, one)["sum"]["payout_cents"] for one in (old, new)] == [35000, 35000]
    assert [left(app, 0), left(app, 1)] == [20000, 20000]


def test_rule_30_each_cover_and_policy_has_its_own_year(app: App) -> None:
    file(app, receipt(40000), amount_cents=40000)
    file(app, receipt(30000), paper("repair_report"), amount_cents=30000, cover="repair")
    file(app, receipt(20000), policy="POL-2")
    app.to(DECIDED)
    assert left(app, 1) == 20000
    assert left(app, 1, name="repair") == 30000
    assert left(app, 1, "POL-2") == 40000


def test_rule_31_a_waiting_claim_holds_nothing_back(app: App) -> None:
    first = file(app, amount_cents=40000)
    second = file(app, receipt(40000), amount_cents=40000, event_date="2027-03-14")
    app.to(CHECKED)
    app.to("2027-03-30T12:00:00Z")
    good(send(app, first, receipt(40000)))
    app.to("2027-04-02T06:00:00Z")
    assert read(app, second)["sum"]["payout_cents"] == 35000
    assert read(app, first)["sum"]["year_left_cents"] == 20000
    assert read(app, first)["sum"]["payout_cents"] == 15000


def test_rule_31_three_claims_share_a_year(app: App) -> None:
    claims = [
        file(app, receipt(25000), amount_cents=25000, event_date=f"2027-03-1{day}")
        for day in (2, 3, 4)
    ]
    app.to(DECIDED)
    assert [read(app, one)["sum"]["counted_cents"] for one in claims] == [25000, 25000, 10000]
    assert left(app, 1) == 0


def test_rule_30_an_ended_policy_still_pays(app: App) -> None:
    claim = file(app, receipt(20000), policy="POL-2")
    app.to("2027-04-02T06:00:00Z")
    assert read(app, claim)["payments"] == [{"paid_on": "2027-04-02", "cents": 15000}]


def test_the_policies_are_listed_with_their_covers(app: App) -> None:
    good(app.reset(now=at("2027-03-22T09:00:00")))
    listed = good(app.api.get("/policies"))["policies"]
    assert [(one["id"], one["status"]) for one in listed] == [
        ("POL-1", "active"),
        ("POL-2", "ended"),
    ]
    assert listed[0]["covers"] == [
        {"id": "plain", "name": "Plain"},
        {"id": "repair", "name": "Repair"},
    ]
    one = good(app.api.get("/policies/POL-1"))["covers"][1]
    given = SMALL["policies"][0]["covers"][1]
    assert {name: one[name] for name in given} == given
