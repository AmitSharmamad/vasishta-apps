"""A second, simple insurer written from RULES.md alone, to compare the app with."""

import base64
import copy
from dataclasses import dataclass, field
from datetime import UTC, date, datetime, time, timedelta
from typing import Any
from zoneinfo import ZoneInfo

BERLIN = ZoneInfo("Europe/Berlin")
MORNING, MIDNIGHT = time(8), time(0)
DAY = timedelta(days=1)
#: Easter Sundays from a printed calendar, not worked out.
EASTER = {
    2024: date(2024, 3, 31),
    2025: date(2025, 4, 20),
    2026: date(2026, 4, 5),
    2027: date(2027, 3, 28),
    2028: date(2028, 4, 16),
    2029: date(2029, 4, 1),
}
FIXED = [(1, 1), (5, 1), (12, 25), (12, 26)]
OPEN = ("checking", "waiting_for_documents", "in_review")


def is_working(day: date) -> bool:
    easter = EASTER[day.year]
    holiday = day in (easter - 2 * DAY, easter + DAY) or (day.month, day.day) in FIXED
    return day.weekday() < 5 and not holiday


def working_days_later(day: date, count: int) -> date:
    while count:
        day += DAY
        count -= is_working(day)
    return day


def utc(day: date, at: time) -> datetime:
    """A time of the clock in Berlin, as UTC."""
    return datetime.combine(day, at, BERLIN).astimezone(UTC)


def text(at: datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")


def content(given: dict[str, Any]) -> bytes:
    """What a document holds; only for those that are well formed."""
    if "text" in given:
        return str(given["text"]).encode()
    return base64.b64decode(given["base64"])


@dataclass
class Paper:
    id: str
    kind: str
    cents: int | None
    content: bytes
    sender: str
    at: datetime
    with_appeal: bool
    rejected: bool = False


@dataclass
class Claim:
    number: int
    given: dict[str, Any]
    request_id: str | None
    filed_at: datetime
    status: str = "checking"
    #: The step that comes by itself, its day and its exact time.
    what: str | None = None
    on: date | None = None
    due: datetime | None = None
    documents_due: date | None = None
    decided_on: date | None = None
    refusal: str | None = None
    counted: int = 0
    payout: int = 0
    year_left: int = 0
    appealed_from: str = ""
    appeal_result: str | None = None
    appeal_decided_on: date | None = None
    payments: list[tuple[str, int]] = field(default_factory=list)
    papers: list[Paper] = field(default_factory=list)
    steps: list[tuple[str, str]] = field(default_factory=list)

    @property
    def id(self) -> str:
        return f"CLM-{self.number}"

    def plan(self, what: str | None, on: date | None = None, at: time = MORNING) -> None:
        self.what, self.on = what, on
        self.due = utc(on, at) if on else None


class Model:
    """`problem` documents are known by the caller: a bad one is marked with `bad`."""

    def __init__(self, data: dict[str, Any], now: datetime) -> None:
        self.policies = {one["id"]: one for one in data["policies"]}
        self.user = data["user"]
        self.now = now
        self.claims: dict[str, Claim] = {}
        self.papers = 0
        self.told: list[tuple[str, str]] = []

    @property
    def today(self) -> date:
        return self.now.astimezone(BERLIN).date()

    def cover(self, claim: Claim) -> dict[str, Any]:
        covers = self.policies[claim.given["policy"]]["covers"]
        found: dict[str, Any] = next(one for one in covers if one["id"] == claim.given["cover"])
        return found

    def missing(self, claim: Claim) -> list[str]:
        there = {one.kind for one in claim.papers if not one.rejected}
        return [kind for kind in self.cover(claim)["documents"] if kind not in there]

    def move(self, claim: Claim, status: str, event: str = "") -> None:
        claim.status = status
        claim.steps.append((text(self.now), status))
        if event:
            self.told.append((event, claim.id))

    # What the user and others do. Each gives the code of the error, or nothing.

    def file(
        self, given: dict[str, Any], request_id: str | None = None, number: int | None = None
    ) -> str:
        same = [one for one in self.claims.values() if request_id and one.request_id == request_id]
        if same:
            return "" if same[0].given == given else "request_id_used"
        policy = self.policies.get(given["policy"])
        if not policy:
            return "unknown_policy"
        covers = {one["id"]: one for one in policy["covers"]}
        if given["cover"] not in covers:
            return "unknown_cover"
        event = date.fromisoformat(given["event_date"])
        if event > self.today:
            return "event_in_future"
        if not policy["starts"] <= given["event_date"] <= policy["ends"]:
            return "outside_policy"
        if self.today > event + covers[given["cover"]]["filing_days"] * DAY:
            return "too_late"
        if any(self.same_event(one, given) for one in self.claims.values()):
            return "already_claimed"
        highest = max([1000, *(one.number for one in self.claims.values())])
        claim = Claim(number or highest + 1, copy.deepcopy(given), request_id, self.now)
        self.claims[claim.id] = claim
        self.move(claim, "checking")
        claim.plan("document_check", working_days_later(self.today, 3))
        return ""

    def same_event(self, claim: Claim, given: dict[str, Any]) -> bool:
        names = ("policy", "cover", "event_date")
        return claim.status != "withdrawn" and all(claim.given[one] == given[one] for one in names)

    def add(self, name: str, given: dict[str, Any], bad: bool = False, sender: str = "") -> str:
        claim = self.claims.get(name)
        if not claim:
            return "not_found"
        if claim.status not in OPEN:
            return "claim_closed"
        error = self.take(claim, given, bad, sender or self.user)
        if error:
            return error
        if sender:
            self.told.append(("document.received", name))
        if claim.status == "waiting_for_documents" and not self.missing(claim):
            self.review(claim)
        return ""

    def take(self, claim: Claim, given: dict[str, Any], bad: bool, sender: str) -> str:
        if len(claim.papers) >= 10:
            return "too_many_documents"
        if bad:
            return "bad_document"
        held = content(given)
        if any(one.content == held for one in claim.papers):
            return "already_sent"
        self.papers += 1
        cents, appealed = given.get("amount_cents"), claim.status == "appealed"
        made = Paper(f"doc_{self.papers}", given["kind"], cents, held, sender, self.now, appealed)
        claim.papers.append(made)
        return ""

    def withdraw(self, name: str) -> str:
        claim = self.claims.get(name)
        if not claim:
            return "not_found"
        if claim.status not in OPEN:
            return "claim_closed"
        self.move(claim, "withdrawn")
        claim.plan(None)
        return ""

    def appeal(self, name: str, documents: list[dict[str, Any]]) -> str:
        claim = self.claims.get(name)
        if not claim:
            return "not_found"
        if claim.appealed_from:
            return "already_appealed"
        if claim.status == "withdrawn":
            return "claim_closed"
        if claim.status in (*OPEN, "approved"):
            return "not_decided"
        assert claim.decided_on
        if self.today > claim.decided_on + 28 * DAY:
            return "appeal_too_late"
        trial = copy.deepcopy(claim)
        trial.appealed_from, kept = claim.status, self.papers
        self.move(trial, "appealed")
        for one in documents:
            error = self.take(trial, one, False, self.user)
            if error:
                self.papers = kept
                return error
        trial.plan("appeal_decision", working_days_later(self.today, 10))
        self.claims[name] = trial
        return ""

    def reject(self, document: str) -> str:
        pairs = [(one, paper) for one in self.claims.values() for paper in one.papers]
        found = [(one, paper) for one, paper in pairs if paper.id == document]
        if not found:
            return "not_found"
        claim, paper = found[0]
        allowed = claim.status in OPEN or (claim.status == "appealed" and paper.with_appeal)
        if not allowed or paper.rejected:
            return "claim_closed"
        paper.rejected = True
        self.told.append(("document.rejected", claim.id))
        if claim.status == "in_review" and self.missing(claim):
            self.wait(claim)
        return ""

    def pay(self, name: str) -> str:
        claim = self.claims.get(name)
        if not claim:
            return "not_found"
        if claim.status != "approved":
            return "claim_closed"
        self.paid(claim)
        return ""

    # What happens by itself.

    def forward(self, to: datetime) -> None:
        while True:
            ready = [
                (one.due, one.filed_at, one.number)
                for one in self.claims.values()
                if one.due and one.due <= to
            ]
            if not ready:
                break
            due, _, number = min(ready)
            self.now = due
            self.happen(self.claims[f"CLM-{number}"])
        self.now = to

    def happen(self, claim: Claim) -> None:
        match claim.what:
            case "document_check" if self.missing(claim):
                self.wait(claim)
            case "document_check":
                self.review(claim)
            case "refusal":
                self.refuse(claim, "documents_missing")
            case "decision":
                self.decide(claim)
            case "payment":
                self.paid(claim)
            case "appeal_decision":
                self.decide_appeal(claim)

    def wait(self, claim: Claim) -> None:
        claim.documents_due = self.today + 30 * DAY
        self.move(claim, "waiting_for_documents", "documents.needed")
        claim.plan("refusal", claim.documents_due + DAY, MIDNIGHT)

    def review(self, claim: Claim) -> None:
        self.move(claim, "in_review")
        claim.plan("decision", working_days_later(self.today, 3))

    def refuse(self, claim: Claim, why: str) -> None:
        claim.refusal, claim.decided_on = why, self.today
        self.move(claim, "refused", "claim.refused")
        claim.plan(None)

    def paid(self, claim: Claim) -> None:
        before = sum(cents for _, cents in claim.payments)
        claim.payments.append((self.today.isoformat(), claim.payout - before))
        self.move(claim, "paid", "claim.paid")
        claim.plan(None)

    def approve(self, claim: Claim, left: int, counted: int) -> None:
        claim.year_left, claim.counted, claim.refusal = left, counted, None
        claim.payout = counted - self.cover(claim)["excess_cents"]
        self.move(claim, "approved", "claim.approved")
        claim.plan("payment", working_days_later(self.today, 1))

    def decide(self, claim: Claim) -> None:
        left, counted = self.worked_out(claim)
        why = self.why(claim, left, counted)
        if why:
            self.refuse(claim, why)
            return
        claim.decided_on = self.today
        self.approve(claim, left, counted)

    def decide_appeal(self, claim: Claim) -> None:
        claim.appeal_decided_on = self.today
        left, counted = self.worked_out(claim)
        why = "documents_missing" if self.missing(claim) else self.why(claim, left, counted)
        if not why and counted - self.cover(claim)["excess_cents"] > claim.payout:
            claim.appeal_result = "accepted"
            self.approve(claim, left, counted)
            return
        claim.appeal_result = "turned_down"
        if claim.appealed_from == "refused":
            claim.refusal = why
        self.move(claim, claim.appealed_from, "appeal.turned_down")
        claim.plan(None)

    def why(self, claim: Claim, left: int, counted: int) -> str:
        if left == 0:
            return "year_used_up"
        return "below_excess" if counted <= self.cover(claim)["excess_cents"] else ""

    def worked_out(self, claim: Claim) -> tuple[int, int]:
        cover = self.cover(claim)
        used = self.used(claim.given["policy"], claim.given["cover"], self.year(claim))
        left = cover["limit_per_year_cents"] - used + claim.counted
        receipts = sum(one.cents or 0 for one in claim.papers if not one.rejected)
        claimed = claim.given["amount_cents"]
        return left, min(claimed, receipts, cover["limit_per_claim_cents"], left)

    def year(self, claim: Claim) -> int:
        """The calendar year in which the claim's insurance year starts."""
        starts = self.policies[claim.given["policy"]]["starts"]
        year, _, rest = claim.given["event_date"].partition("-")
        return int(year) - int(rest < str(starts).partition("-")[2])

    def used(self, policy: str, cover: str, year: int) -> int:
        return sum(
            one.counted
            for one in self.claims.values()
            if (one.given["policy"], one.given["cover"], self.year(one)) == (policy, cover, year)
        )

    def seen(self, claim: Claim) -> dict[str, Any]:
        """The fields of a claim that the rules fix, as the app should show them."""
        found: dict[str, Any] = {
            **claim.given,
            "id": claim.id,
            "status": claim.status,
            "filed_at": text(claim.filed_at),
            "next": {"what": claim.what, "on": str(claim.on)} if claim.what else None,
            "payments": [{"paid_on": on, "cents": cents} for on, cents in claim.payments],
        }
        if claim.status == "waiting_for_documents":
            found["documents_due"] = str(claim.documents_due)
        if claim.status == "refused":
            found["refusal"] = claim.refusal
        if claim.status in OPEN:
            found |= {"decided_on": None, "refusal": None, "sum": None, "appeal": None}
        if claim.status in ("refused", "approved", "paid") and not claim.appealed_from:
            found["decided_on"] = str(claim.decided_on)
        return found
