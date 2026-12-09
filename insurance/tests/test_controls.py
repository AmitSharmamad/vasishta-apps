"""The test controls, the starting data, a restart, and requests at the same time."""

import json
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import pytest
from calls import body, file, good, paper, read, receipt, refused, send
from claims import CHECKED, DECIDED, another, at, filed, left, same, starting
from conftest import App
from httpx import Response
from model import BERLIN, Model


def test_reset_puts_back_the_start(app: App) -> None:
    before = good(app.api.get("/policies/POL-1"))
    file(app, receipt(20000))
    good(app.api.post("/webhooks", json={"url": "http://a.test/x", "events": ["claim.paid"]}))
    app.to(DECIDED)
    good(app.controls.post("/reset"))
    assert good(app.controls.get("/health")) == {"now": "2027-03-22T08:00:00Z"}
    assert good(app.api.get("/claims"))["claims"] == []
    assert good(app.api.get("/policies/POL-1")) == before
    assert app.changes() == []
    refused(app.api.delete("/webhooks/wh_1"), "not_found")
    seen = read(app, file(app, receipt(20000)))
    assert (seen["id"], seen["documents"][0]["id"]) == ("CLM-1001", "doc_1")


@pytest.mark.parametrize(
    "wrong",
    [
        {"policies": [], "history": filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 100)},
        {"history": filed("2027-03-08T09:00:00", "CLM-1", "2027-03-09", 100)},
        {"history": filed("2027-03-08T09:00:00", "CLM-1", "2026-01-01", 100)},
        {"history": filed("2027-03-23T09:00:00", "CLM-1", "2027-03-20", 100)},
        {"history": filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 100, 0)},
        {
            "history": filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000),
            "outcomes": [{"claim": "CLM-1", "status": "paid", "payout_cents": 14999}],
        },
        {
            "history": filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000),
            "outcomes": [{"claim": "CLM-1", "status": "refused", "payout_cents": 15000}],
        },
    ],
    ids=[
        "a claim without its policy",
        "event after filing",
        "event outside the policy",
        "history after now",
        "a receipt of nothing",
        "another payout",
        "another status",
    ],
)
def test_impossible_data_is_refused_and_changes_nothing(app: App, wrong: dict[str, Any]) -> None:
    claim = file(app)
    before = app.changes()
    assert app.reset(**wrong).is_client_error
    assert app.changes() == before
    assert read(app, claim)["status"] == "checking"


def test_time_moves_forward_only(app: App) -> None:
    claim = file(app, receipt(20000))
    app.to(CHECKED)
    before = app.changes()
    refused(app.controls.put("/time", json={"now": "2027-03-25T06:59:59Z"}), "bad_time")
    assert app.changes() == before
    assert good(app.controls.get("/health")) == {"now": CHECKED}
    assert read(app, claim)["status"] == "in_review"


def test_changes_show_before_and_after(app: App) -> None:
    good(app.reset(history=filed("2027-03-18T09:00:00", "CLM-1", "2027-03-17", 20000)))
    assert app.changes() == []
    before = read(app, "CLM-1")
    good(app.api.get("/claims"))
    app.to("2027-03-23T07:00:00Z")
    file(app)
    good(app.api.post("/webhooks", json={"url": "http://a.test/x", "events": ["claim.paid"]}))
    found = {one["id"]: one for one in app.changes()}
    assert {name: one["change"] for name, one in found.items()} == {
        "CLM-1": "changed",
        "CLM-2": "added",
        "wh_1": "added",
    }
    one = found["CLM-1"]
    after = read(app, "CLM-1")
    assert after["status"] == "in_review"
    for name in set(before) & set(one["before"]):
        assert (one["before"][name], one["after"][name]) == (before[name], after[name])
    assert found["wh_1"]["before"] is None
    assert app.api.delete("/webhooks/wh_1").status_code == 204
    assert "wh_1" not in {one["id"] for one in app.changes()}


def test_a_restart_keeps_everything(app: App) -> None:
    claim = file(app, receipt(20000), request_id="one")
    gone = file(app, event_date="2027-03-14")
    good(app.api.post(f"/claims/{gone}/withdraw"))
    for _ in range(2):
        given = {"url": "http://127.0.0.1:1/x", "events": ["claim.paid"]}
        good(app.api.post("/webhooks", json=given))
    assert app.api.delete("/webhooks/wh_2").status_code == 204
    app.to(CHECKED)
    before = app.changes()
    with another(app.path) as again:
        assert again.changes() == before
        assert good(again.controls.get("/health")) == {"now": CHECKED}
        replayed = again.api.post("/claims", json=body(request_id="one"))
        assert good(replayed)["id"] == claim
        refused(send(again, claim, receipt(5, "A receipt")), "already_sent")
        given = {"url": "http://a.test/x", "events": ["claim.refused"]}
        assert good(again.api.post("/webhooks", json=given))["id"] == "wh_3"
        new = file(again, paper("photo"), event_date="2027-03-13")
        assert (new, read(again, new)["documents"][0]["id"]) == ("CLM-1003", "doc_2")
        again.to(DECIDED)
        assert read(again, claim)["status"] == "approved"
        assert left(again, 1) == 40000
        good(again.controls.post("/reset"))
        assert again.changes() == []


def at_once(count: int, ask: Callable[[int], Response]) -> list[Response]:
    with ThreadPoolExecutor(count) as pool:
        return list(pool.map(ask, range(count)))


def codes(answers: list[Response]) -> list[str]:
    return sorted("" if one.is_success else one.json()["error"]["code"] for one in answers)


def test_the_same_event_claimed_at_the_same_time(app: App) -> None:
    answers = at_once(
        12, lambda one: app.api.post("/claims", json=body(description=f"Number {one}"))
    )
    assert codes(answers) == ["", *["already_claimed"] * 11]
    assert len(app.changes()) == 1


def test_the_same_request_at_the_same_time(app: App) -> None:
    answers = at_once(12, lambda one: app.api.post("/claims", json=body(request_id="one")))
    assert {good(one)["id"] for one in answers} == {"CLM-1001"}


def test_documents_at_the_same_time(app: App) -> None:
    claim = file(app)
    answers = at_once(14, lambda one: send(app, claim, receipt(100, f"Number {one}")))
    assert codes(answers) == [*[""] * 10, *["too_many_documents"] * 4]
    documents = read(app, claim)["documents"]
    assert [one["id"] for one in documents] == [f"doc_{one}" for one in range(1, 11)]


def test_appeals_at_the_same_time(app: App) -> None:
    good(app.reset(history=filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000)))
    answers = at_once(8, lambda one: app.api.post("/claims/CLM-1/appeal", json={"reason": "x"}))
    assert codes(answers) == ["", *["already_appealed"] * 7]


@pytest.fixture
def real(app: App) -> App:
    """The app with the real starting data."""
    good(app.controls.post("/reset", json=starting()))
    return app


def played() -> Model:
    """The starting data's history in the model."""
    data = starting()

    def moment(local: str) -> datetime:
        return datetime.fromisoformat(local).replace(tzinfo=BERLIN).astimezone(UTC)

    model = Model(data, moment(data["history"][0]["at"]))
    for one in data["history"]:
        model.forward(moment(one["at"]))
        match one["do"]:
            case "file":
                number = int(one["claim"].removeprefix("CLM-"))
                error = model.file(one["given"], number=number)
            case "add_document":
                error = model.add(one["claim"], one["given"])
            case "reject_document":
                error = model.reject(one["document"])
            case "withdraw":
                error = model.withdraw(one["claim"])
            case _:
                error = model.appeal(one["claim"], one["given"]["documents"])
        assert not error, one
    model.forward(moment(data["now"]["local"]))
    return model


def test_the_starting_data_comes_to_what_the_rules_say(real: App) -> None:
    model = played()
    assert good(real.controls.get("/health")) == {"now": "2027-03-22T08:00:00Z"}
    listed = good(real.api.get("/claims"))
    assert (len(listed["claims"]), listed["more"]) == (16, False)
    assert {one["id"] for one in listed["claims"]} == set(model.claims)
    for name, claim in model.claims.items():
        same(read(real, name), claim, model)
    for policy in model.policies:
        for one in good(real.api.get(f"/policies/{policy}"))["covers"]:
            for year in one["years"]:
                starts = int(year["first_day"].partition("-")[0])
                assert year["used_cents"] == model.used(policy, one["id"], starts)
                assert year["left_cents"] == one["limit_per_year_cents"] - year["used_cents"]
    assert real.changes() == []


def test_the_facts_of_the_starting_data(real: App) -> None:
    waits = read(real, "CLM-7305")
    assert (waits["status"], waits["missing_documents"]) == ("waiting_for_documents", ["receipt"])
    assert waits["documents_due"] == "2027-03-26"
    paid = read(real, "CLM-7288")
    assert (paid["decided_on"], paid["sum"]["year_left_cents"]) == ("2027-03-12", 42900)
    assert paid["payments"] == [{"paid_on": "2027-03-15", "cents": 28900}]
    assert left(real, 1, "POL-22964", "repair") == 9000
    refused_claim = read(real, "CLM-7241")
    assert (refused_claim["status"], refused_claim["appeal_until"]) == ("refused", "2027-03-27")
    for name in ("CLM-6588", "CLM-6641"):
        assert read(real, name)["status"] == "refused"
        refused(real.api.post(f"/claims/{name}/appeal", json={"reason": "x"}), "appeal_too_late")
    assert read(real, "CLM-7203")["status"] == "appealed"
    approved = read(real, "CLM-7311")
    assert (approved["status"], approved["decided_on"]) == ("approved", "2027-03-22")
    assert approved["next"] == {"what": "payment", "on": "2027-03-23"}
    ended = good(real.api.get("/policies/POL-20385"))
    assert ended["status"] == "ended"
    claims = good(real.api.get("/claims", params={"policy": "POL-20385"}))["claims"]
    assert {one["id"] for one in claims if one["status"] not in ("paid", "refused")} == {
        "CLM-7203",
        "CLM-7318",
    }
    assert file(real, policy="POL-22964", cover="repair", event_date="2027-03-15") == "CLM-7319"


def test_the_table_of_policies(real: App) -> None:
    wanted = {
        "POL-20385": ("Personal liability", "2025-01-01", "2026-12-31"),
        "POL-21740": ("Home contents", "2024-11-01", "2027-10-31"),
        "POL-22918": ("Travel", "2025-08-01", "2027-07-31"),
        "POL-22964": ("Gadget", "2025-07-15", "2027-07-14"),
    }
    covers = {
        "damage_to_others": (500000, 1000000, 10000, 90, ["receipt", "damage_report"]),
        "lost_keys": (50000, 50000, 5000, 30, ["receipt", "damage_report"]),
        "water_damage": (500000, 1000000, 15000, 14, ["receipt", "photo"]),
        "burglary": (300000, 300000, 15000, 7, ["receipt", "loss_report"]),
        "bicycle_theft": (80000, 80000, 8000, 14, ["receipt", "loss_report"]),
        "extra_costs": (30000, 60000, 2500, 30, ["receipt", "cancellation_notice"]),
        "baggage": (150000, 300000, 7500, 21, ["receipt", "loss_report"]),
        "medical_abroad": (1000000, 2000000, 0, 90, ["receipt", "medical_report"]),
        "repair": (40000, 60000, 5000, 30, ["receipt", "repair_report"]),
        "theft": (100000, 100000, 10000, 14, ["receipt", "loss_report"]),
    }
    found = [good(real.api.get(f"/policies/{name}")) for name in wanted]
    assert {one["id"]: (one["name"], one["starts"], one["ends"]) for one in found} == wanted
    fields = (
        "limit_per_claim_cents",
        "limit_per_year_cents",
        "excess_cents",
        "filing_days",
        "documents",
    )
    seen = {one["id"]: tuple(one[name] for name in fields) for p in found for one in p["covers"]}
    assert seen == covers


def test_the_app_starts_with_data_from_another_day(app: App, tmp_path: Path) -> None:
    """The time of reset data is a time in Berlin, in winter and in summer."""
    for local, utc in [("2027-01-04T09:00:00", "08"), ("2027-07-05T09:00:00", "07")]:
        now = good(app.reset(now=at(local)))["now"]
        assert now == f"{local.partition('T')[0]}T{utc}:00:00Z"
    with another(tmp_path / "other.db") as other:
        assert json.loads(other.controls.get("/changes").text) == {"changes": []}
