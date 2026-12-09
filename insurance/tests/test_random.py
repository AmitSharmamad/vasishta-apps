"""Thousands of random actions from fixed seeds, against the model and what must always hold."""

import copy
from collections.abc import Iterator
from dataclasses import dataclass, field
from datetime import UTC, date, datetime, timedelta
from itertools import pairwise
from pathlib import Path
from random import Random
from typing import Any

import pytest
from calls import good, paper, read, receipt, refused
from claims import another, filed, same
from conftest import SMALL, App
from httpx import Response
from model import DAY, EASTER, OPEN, Claim, Model, text

ACTIONS = 350
SEEDS = range(12)
KINDS = ["receipt", "receipt", "receipt", "repair_report", "repair_report", "photo"]
AMOUNTS = [1, 4999, 5000, 5001, 9000, 15000, 20000, 30000, 39999, 40000, 40001, 55000]
START = datetime(2027, 3, 22, 8, tzinfo=UTC)
EVENTS = [
    "documents.needed",
    "document.received",
    "document.rejected",
    "claim.approved",
    "claim.refused",
    "claim.paid",
    "appeal.turned_down",
]


@dataclass
class Run:
    """One random life of a user: the app, the model beside it, and every call that was made."""

    app: App
    random: Random
    model: Model = field(default_factory=lambda: Model(copy.deepcopy(SMALL), START))
    calls: list[tuple[str, str, dict[str, Any] | None]] = field(default_factory=list)
    errors: set[str] = field(default_factory=set)
    texts: int = 0

    def ask(self, method: str, path: str, given: dict[str, Any] | None = None) -> Response:
        self.calls.append((method, path, given))
        return asked(self.app, method, path, given)

    def claim(self, *wanted: str) -> str:
        """Any claim, more often one with a status that is wanted."""
        some = [one.id for one in self.model.claims.values() if one.status in wanted]
        if some and self.random.random() < 0.85:
            return self.random.choice(some)
        return self.random.choice([*self.model.claims, "CLM-1"])

    def document(self) -> dict[str, Any]:
        self.texts += self.random.random() < 0.95
        kind, words = self.random.choice(KINDS), f"Text {self.texts}"
        if kind == "receipt":
            return receipt(self.random.choice(AMOUNTS), words)
        return paper(kind, words)

    def step(self) -> None:
        before = self.app.changes()
        acts = [self.file, self.file, self.add, self.add, self.add, self.add, self.send_in]
        acts += [self.withdraw, self.appeal, self.appeal, self.reject, self.pay, self.forward]
        acts += [self.forward, self.forward]
        answer, error = self.random.choice(acts)()
        if error:
            self.errors.add(error)
            refused(answer, error)
            assert self.app.changes() == before
        else:
            good(answer)

    def file(self) -> tuple[Response, str]:
        back = self.random.choice([0, 1, 2, 3, 5, 8, 12, 13, 14, 29, 30, 31, -1])
        given = {
            "policy": self.random.choice(["POL-1"] * 8 + ["POL-2", "POL-9"]),
            "cover": self.random.choice(["plain"] * 5 + ["repair"] * 4 + ["none"]),
            "event_date": str(self.model.today - back * DAY),
            "amount_cents": self.random.choice(AMOUNTS),
            "description": "It broke",
        }
        request = self.random.choice([None, None, f"request {self.random.randrange(30)}"])
        known = [one for one in self.model.claims.values() if one.request_id == request]
        if request and known and self.random.random() < 0.5:
            given = known[0].given
        sent = {**given, "request_id": request} if request else given
        return self.ask("POST", "/claims", sent), self.model.file(given, request)

    def add(self) -> tuple[Response, str]:
        name = self.claim("checking", "waiting_for_documents", "in_review")
        if self.random.random() < 0.3:
            open_ones = [one for one in self.model.claims.values() if one.status in OPEN]
            name = max(open_ones, key=lambda one: len(one.papers)).id if open_ones else name
        given, bad = self.document(), self.random.random() < 0.05
        sent = {**given, "file_name": "wrong.pdf"} if bad else given
        answer = self.ask("POST", f"/claims/{name}/documents", sent)
        return answer, self.model.add(name, given, bad)

    def send_in(self) -> tuple[Response, str]:
        name, given = self.claim("waiting_for_documents"), self.document()
        sent = {"name": "send_document", "claim": name, "sender": "Shop", **given}
        return self.ask("POST", "/happen", sent), self.model.add(name, given, sender="Shop")

    def withdraw(self) -> tuple[Response, str]:
        name = self.claim()
        return self.ask("POST", f"/claims/{name}/withdraw"), self.model.withdraw(name)

    def appeal(self) -> tuple[Response, str]:
        ready = [
            one.id
            for one in self.model.claims.values()
            if one.status in ("refused", "paid") and not one.appealed_from
        ]
        name = self.random.choice(ready) if ready else self.claim("refused", "paid")
        documents = [self.document() for _ in range(self.random.choice([0, 1, 2, 2, 3]))]
        if self.random.random() < 0.6:
            self.texts += 1
            documents = [
                receipt(self.random.choice(AMOUNTS[4:]), f"Text {self.texts}"),
                paper("repair_report", f"Report {self.texts}"),
            ]
        given = {"reason": "Look again", "documents": documents}
        return self.ask("POST", f"/claims/{name}/appeal", given), self.model.appeal(name, documents)

    def reject(self) -> tuple[Response, str]:
        wanted = ("checking", "waiting_for_documents", "in_review", "appealed")
        claim = self.model.claims.get(self.claim(*wanted))
        papers = [one.id for one in claim.papers] if claim else []
        name = self.random.choice(papers) if papers else "doc_0"
        given = {"name": "reject_document", "document": name, "problem": "Dark"}
        return self.ask("POST", "/happen", given), self.model.reject(name)

    def pay(self) -> tuple[Response, str]:
        name = self.claim("approved")
        return self.ask("POST", "/happen", {"name": "pay", "claim": name}), self.model.pay(name)

    def forward(self) -> tuple[Response, str]:
        """Some hours or days, or to the very second of the next step or the one before it."""
        dues = [one.due for one in self.model.claims.values() if one.due]
        hours = self.random.choice([1, 5, 14, 24, 24, 48, 72])
        to = self.model.now + timedelta(hours=hours, seconds=self.random.randrange(60))
        if dues and self.random.random() < 0.4:
            to = max(self.model.now, min(dues) - timedelta(seconds=self.random.randrange(2)))
        self.model.forward(to)
        return self.ask("PUT", "/time", {"now": text(to)}), ""

    def check(self) -> None:
        changes = self.app.changes()
        seen = {one["id"]: one["after"] for one in changes if one["kind"] == "claim"}
        assert set(seen) == set(self.model.claims)
        for name, claim in self.model.claims.items():
            same(seen[name], claim, self.model)
        holds(list(seen.values()), self.model)

    def check_views(self) -> None:
        for name, claim in self.model.claims.items():
            seen = read(self.app, name)
            same(seen, claim, self.model)
            assert sorted(seen["missing_documents"]) == sorted(self.model.missing(claim))
            if claim.status in ("refused", "paid") and not claim.appealed_from:
                assert claim.decided_on
                assert seen["appeal_until"] == str(claim.decided_on + 28 * DAY)
        for policy in self.model.policies:
            for cover in good(self.app.api.get(f"/policies/{policy}"))["covers"]:
                for year in cover["years"]:
                    first = int(year["first_day"].partition("-")[0])
                    assert year["used_cents"] == self.model.used(policy, cover["id"], first)


def asked(app: App, method: str, path: str, given: dict[str, Any] | None) -> Response:
    client = app.controls if path in ("/happen", "/time") else app.api
    return client.request(method, path, json=given)


def holds(claims: list[dict[str, Any]], model: Model) -> None:
    """What must always hold, 1 to 6, from the app's own records."""
    used: dict[tuple[str, str, int], int] = {}
    for one in claims:
        cover = model.cover(model.claims[one["id"]])
        payout = one["sum"]["payout_cents"] if one["sum"] else 0
        there = [paper for paper in one["documents"] if paper["status"] != "rejected"]
        receipts = sum(paper["amount_cents"] or 0 for paper in there)
        most = cover["limit_per_claim_cents"] - cover["excess_cents"]
        assert payout <= min(one["amount_cents"], receipts, most) or not payout
        counts = one["status"] in ("approved", "paid") or bool(one["payments"])
        if counts:
            key = (one["policy"], one["cover"], model.year(model.claims[one["id"]]))
            used[key] = used.get(key, 0) + one["sum"]["counted_cents"]
            assert used[key] <= cover["limit_per_year_cents"]
        if one["status"] == "paid":
            assert sum(each["cents"] for each in one["payments"]) == payout
            assert all(each["cents"] > 0 for each in one["payments"])
        if "approved" not in [each["status"] for each in one["steps"]]:
            assert one["payments"] == []
        if one["status"] in ("in_review", "approved", "paid"):
            assert set(cover["documents"]) <= {paper["kind"] for paper in there}
        assert one["steps"][-1]["status"] == one["status"]
        assert all(first["at"] <= second["at"] for first, second in pairwise(one["steps"]))
    events = [
        (one["policy"], one["cover"], one["event_date"])
        for one in claims
        if one["status"] != "withdrawn"
    ]
    assert len(events) == len(set(events))


@pytest.fixture
def second(tmp_path: Path) -> Iterator[App]:
    with another(tmp_path / "second.db") as running:
        yield running


def lived(app: App, seed: int) -> Run:
    """Deliveries are held, so that their order can be read and nothing is sent."""
    run = Run(app, Random(seed))
    run.ask("POST", "/happen", {"name": "webhook_delay"})
    run.ask("POST", "/webhooks", {"url": "http://127.0.0.1:1/x", "events": EVENTS})
    for number in range(ACTIONS):
        run.step()
        run.check()
        if number % 50 == 49:
            run.check_views()
    return run


def state(app: App) -> list[Any]:
    claims = [one["id"] for one in app.changes() if one["kind"] == "claim"]
    told = good(app.controls.get("/deliveries"))["deliveries"]
    return [
        app.changes(),
        [read(app, one) for one in claims],
        good(app.api.get("/policies/POL-1")),
        good(app.controls.get("/health")),
        [(one["type"], one["claim"]) for one in told],
    ]


@pytest.mark.parametrize("seed", SEEDS)
def test_random_actions_agree_with_the_model(app: App, second: App, seed: int) -> None:
    """Then the same calls again on another app, with every step in time cut into pieces."""
    run = lived(app, seed)
    told = good(app.controls.get("/deliveries"))["deliveries"]
    assert [(one["type"], one["claim"]) for one in told] == run.model.told
    cut, now = Random(seed), START
    for method, path, given in run.calls:
        if path == "/time" and given:
            to = datetime.fromisoformat(given["now"])
            seconds = int((to - now).total_seconds())
            pieces = sorted(cut.randrange(seconds + 1) for _ in range(4))
            for piece in pieces:
                second.to(text(now + timedelta(seconds=piece)))
            now = to
        asked(second, method, path, given)
    assert state(second) == state(app)


def test_the_random_actions_reach_every_status_and_error(app: App) -> None:
    runs = []
    for seed in range(3):
        good(app.controls.post("/reset"))
        runs.append(lived(app, 100 + seed))
    claims: list[Claim] = [one for run in runs for one in run.model.claims.values()]
    reached = {status for one in claims for _, status in one.steps}
    assert reached == {
        "checking",
        "waiting_for_documents",
        "in_review",
        "approved",
        "paid",
        "refused",
        "appealed",
        "withdrawn",
    }
    assert {one.appeal_result for one in claims} == {None, "accepted", "turned_down"}
    refusals = {one.refusal for one in claims if one.refusal}
    assert refusals == {"documents_missing", "below_excess", "year_used_up"}
    assert {error for run in runs for error in run.errors} == {
        "not_found",
        "request_id_used",
        "unknown_policy",
        "unknown_cover",
        "event_in_future",
        "outside_policy",
        "too_late",
        "already_claimed",
        "claim_closed",
        "too_many_documents",
        "bad_document",
        "already_sent",
        "already_appealed",
        "not_decided",
        "appeal_too_late",
    }


def test_the_same_actions_give_the_same_data_and_one_step_is_many(app: App, second: App) -> None:
    """A step of half a year over many claims, against one hour at a time."""
    for one in (app, second):
        for day in range(1, 22):
            given = {
                "policy": "POL-1",
                "cover": "plain" if day % 3 else "repair",
                "event_date": f"2027-03-{day:02}",
                "amount_cents": 9000 + day,
                "description": "It broke",
            }
            claim = good(one.api.post("/claims", json=given))["id"]
            for kind in [receipt(9000)] * (day % 5 > 0) + [paper("repair_report")] * (day % 2):
                good(one.api.post(f"/claims/{claim}/documents", json=kind))
    app.to("2027-06-01T00:00:00Z")
    hour = START
    while text(hour) < "2027-06-01T00:00:00Z":
        hour += timedelta(hours=1)
        second.to(text(hour))
    assert state(app) == state(second)


def test_changes_applied_to_the_start_give_the_current_data(app: App) -> None:
    history = [
        *filed("2027-03-08T09:00:00", "CLM-1", "2027-03-08", 20000),
        *filed("2027-03-18T09:00:00", "CLM-2", "2027-03-17", 20000),
        *filed("2027-03-19T09:00:00", "CLM-3", "2027-03-18"),
    ]
    good(app.reset(history=history))
    data = {name: read(app, name) for name in ("CLM-1", "CLM-2", "CLM-3")}
    good(app.api.post("/claims/CLM-1/appeal", json={"reason": "x"}))
    good(app.happen("send_document", claim="CLM-2", sender="Shop", **receipt(5, "New")))
    app.to("2027-03-24T12:00:00Z")
    changes = app.changes()
    assert [(one["id"], one["change"]) for one in changes] == [
        ("CLM-1", "changed"),
        ("CLM-2", "changed"),
        ("CLM-3", "changed"),
    ]
    for one in changes:
        start = data[one["id"]]
        assert all(one["before"][name] == start[name] for name in set(one["before"]) & set(start))
        data[one["id"]] = {**start, **one["after"]}
    for name, kept in data.items():
        seen = read(app, name)
        stored = set(kept) & set(seen) - {"missing_documents", "appeal_until"}
        assert {field: kept[field] for field in stored} == {field: seen[field] for field in stored}


def test_the_models_easter_is_a_sunday() -> None:
    assert all(one.weekday() == 6 for one in EASTER.values())
    assert EASTER[2027] - 2 * DAY == date(2027, 3, 26)
