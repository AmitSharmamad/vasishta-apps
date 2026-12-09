"""Rules 1 to 6 and 43 to 45: filing a claim, the same request twice, and refused requests."""

from typing import Any

import pytest
from calls import body, file, good, paper, read, receipt, refused, send
from claims import at, filed
from conftest import App


def post(app: App, **changes: object) -> dict[str, Any]:
    return good(app.api.post("/claims", json=body(**changes)))


def refuse(app: App, code: str, **changes: object) -> None:
    """Refused with this code, and by rule 44 nothing is changed."""
    before = app.changes()
    refused(app.api.post("/claims", json=body(**changes)), code)
    assert app.changes() == before


def test_rule_1_a_claim_keeps_its_five_fields(app: App) -> None:
    answer = app.api.post("/claims", json=body())
    made = good(answer)
    assert answer.status_code == 201
    assert {name: made[name] for name in body()} == body()
    assert (made["id"], made["status"], made["documents"]) == ("CLM-1001", "checking", [])
    assert read(app, "CLM-1001") == made


@pytest.mark.parametrize("cents", [1, 10_000_000])
def test_rule_1_amounts_that_are_allowed(app: App, cents: int) -> None:
    assert post(app, amount_cents=cents)["amount_cents"] == cents


@pytest.mark.parametrize("text", ["x", "x" * 2000, "\U0001f600" * 2000])
def test_rule_1_descriptions_that_are_allowed(app: App, text: str) -> None:
    assert post(app, description=text)["description"] == text


@pytest.mark.parametrize(
    "wrong",
    [
        {"amount_cents": 0},
        {"amount_cents": -1},
        {"amount_cents": 10_000_001},
        {"amount_cents": "100"},
        {"amount_cents": 100.5},
        {"amount_cents": True},
        {"amount_cents": None},
        {"description": ""},
        {"description": " \n\t"},
        {"description": "x" * 2001},
        {"description": 5},
        {"event_date": "2027-02-29"},
        {"event_date": "2027-3-15"},
        {"event_date": "20270315"},
        {"event_date": "2027-03-15T00:00:00"},
        {"event_date": 20270315},
        {"policy": None},
        {"cover": 1},
        {"request_id": ""},
        {"request_id": "x" * 101},
        {"request_id": 7},
        {"status": "paid"},
    ],
)
def test_rule_1_and_45_bad_fields_are_malformed(app: App, wrong: dict[str, object]) -> None:
    refuse(app, "malformed", **wrong)


@pytest.mark.parametrize("name", list(body()))
def test_rule_1_every_field_is_needed(app: App, name: str) -> None:
    given = body()
    del given[name]
    refused(app.api.post("/claims", json=given), "malformed")
    assert app.changes() == []


def test_rule_2_the_event_is_today_or_earlier(app: App) -> None:
    refuse(app, "event_in_future", event_date="2027-03-23")
    post(app, event_date="2027-03-22")


def test_rule_2_today_is_the_day_in_berlin(app: App) -> None:
    app.to("2027-03-22T22:59:59Z")
    refuse(app, "event_in_future", event_date="2027-03-23")
    app.to("2027-03-22T23:00:00Z")
    post(app, event_date="2027-03-23")


def test_rule_3_the_last_day_of_an_ended_policy_is_insured(app: App) -> None:
    refuse(app, "outside_policy", policy="POL-2", event_date="2027-03-16")
    post(app, policy="POL-2", event_date="2027-03-15")


def test_rule_3_the_first_day_of_a_policy_is_insured(app: App) -> None:
    good(app.reset(now=at("2026-03-20T09:00:00")))
    refuse(app, "outside_policy", event_date="2026-03-09")
    post(app, event_date="2026-03-10")


def test_rule_4_the_last_day_to_file_is_included_to_midnight(app: App) -> None:
    app.to("2027-03-22T22:59:58Z")
    post(app, event_date="2027-02-20")
    refuse(app, "too_late", event_date="2027-02-19")
    app.to("2027-03-22T23:00:00Z")
    refuse(app, "too_late", event_date="2027-02-20", cover="repair")
    post(app, event_date="2027-02-21")


def test_rule_4_the_example(app: App) -> None:
    good(app.reset(now=at("2027-03-13T23:59:59")))
    post(app, event_date="2027-02-11")
    app.to("2027-03-13T23:00:00Z")
    refuse(app, "too_late", event_date="2027-02-11", cover="repair")


def test_rule_5_one_event_is_claimed_once(app: App) -> None:
    post(app)
    refuse(app, "already_claimed", amount_cents=1, description="Something else")
    post(app, cover="repair")
    post(app, policy="POL-2")
    post(app, event_date="2027-03-14")


def test_rule_5_the_status_of_the_other_claim_does_not_matter(app: App) -> None:
    good(app.reset(history=filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000)))
    assert read(app, "CLM-1")["status"] == "paid"
    refuse(app, "already_claimed", event_date="2027-03-08")
    good(app.api.post("/claims/CLM-1/appeal", json={"reason": "More"}))
    refuse(app, "already_claimed", event_date="2027-03-08")


def test_rule_5_a_refused_claim_blocks_and_a_withdrawn_one_does_not(app: App) -> None:
    good(app.reset(history=filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 5000)))
    assert read(app, "CLM-1")["status"] == "refused"
    refuse(app, "already_claimed", event_date="2027-03-08")
    claim = file(app)
    good(app.api.post(f"/claims/{claim}/withdraw"))
    file(app)
    refuse(app, "already_claimed")


def test_rule_6_the_first_broken_rule_is_the_error(app: App) -> None:
    post(app, event_date="2027-02-20", request_id="one")
    refuse(app, "request_id_used", request_id="one", policy="POL-9", event_date="2027-02-20")
    refuse(app, "unknown_policy", policy="POL-9", cover="none", event_date="2028-01-01")
    refuse(app, "unknown_cover", cover="none", event_date="2028-01-01")
    refuse(app, "event_in_future", policy="POL-2", event_date="2027-03-23")
    refuse(app, "outside_policy", event_date="2025-01-01")
    app.to("2027-03-22T23:00:00Z")
    refuse(app, "too_late", event_date="2027-02-20")


def test_rule_43_the_same_request_gives_the_first_claim_as_it_is_now(app: App) -> None:
    first = post(app, request_id="one", event_date="2027-02-20")
    good(send(app, first["id"], receipt(100)))
    app.to("2027-05-03T07:00:00Z")
    before = app.changes()
    again = post(app, request_id="one", event_date="2027-02-20")
    assert again == read(app, first["id"])
    assert again["status"] == "refused"
    assert app.changes() == before


def test_rule_43_the_same_request_after_a_withdrawal_makes_nothing(app: App) -> None:
    first = post(app, request_id="one")
    good(app.api.post(f"/claims/{first['id']}/withdraw"))
    assert post(app, request_id="one")["status"] == "withdrawn"
    assert len(app.changes()) == 1


@pytest.mark.parametrize(
    "other",
    [
        {"policy": "POL-2"},
        {"cover": "repair"},
        {"event_date": "2027-03-14"},
        {"amount_cents": 20001},
        {"description": "It broke."},
    ],
)
def test_rule_43_the_same_id_with_another_field(app: App, other: dict[str, object]) -> None:
    post(app, request_id="one")
    refuse(app, "request_id_used", request_id="one", **other)


def test_rule_43_the_id_of_a_refused_request_is_free(app: App) -> None:
    long = "x" * 100
    refuse(app, "unknown_cover", request_id=long, cover="none")
    post(app, request_id=long)
    refuse(app, "request_id_used", request_id=long, cover="repair")


def test_claims_are_counted_from_the_highest_number(app: App) -> None:
    history = [
        *filed("2027-03-18T09:00:00", "CLM-7305", "2027-03-08"),
        *filed("2027-03-19T09:00:00", "CLM-7288", "2027-03-09"),
    ]
    good(app.reset(history=history))
    refuse(app, "unknown_cover", cover="none")
    assert file(app) == "CLM-7306"
    good(app.api.post("/claims/CLM-7306/withdraw"))
    assert file(app) == "CLM-7307"


def test_documents_are_counted_over_all_claims_without_gaps(app: App) -> None:
    first, second = file(app), file(app, event_date="2027-03-14")
    good(send(app, first, receipt(100)))
    refused(send(app, first, receipt(100)), "already_sent")
    seen = good(send(app, second, paper("photo")))
    assert [one["id"] for one in seen["documents"]] == ["doc_2"]


def test_rule_45_unknown_body_fields_and_filters_are_refused(app: App) -> None:
    claim = file(app)
    refused(send(app, claim, {**receipt(1), "note": "x"}), "malformed")
    refused(app.api.get("/claims", params={"cover": "plain"}), "malformed")
    refused(app.api.post("/webhooks", json={"url": "http://a.test", "x": 1}), "malformed")
    good(app.api.post(f"/claims/{claim}/withdraw"))


def test_rule_45_a_field_of_a_withdrawal_is_refused(app: App) -> None:
    claim = file(app)
    refused(app.api.post(f"/claims/{claim}/withdraw", json={"reason": "x"}), "malformed")


@pytest.mark.parametrize("path", ["/policies", "/policies/POL-1", "/claims/CLM-1001"])
def test_rule_45_a_filter_is_refused_where_there_are_none(app: App, path: str) -> None:
    file(app)
    refused(app.api.get(path, params={"status": "active"}), "malformed")
