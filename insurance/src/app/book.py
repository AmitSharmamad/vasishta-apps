"""The insurer's rules: every read and change, whoever makes it.

The user's calls, the steps that fall due and what others do all go through here. The numbers in
the comments are the rules in RULES.md. The store puts everything back when a change is refused.
"""

import hashlib
from dataclasses import dataclass
from datetime import date, datetime, timedelta
from zoneinfo import ZoneInfo

from app.days import ONE, at, shown, working_days_after, years
from app.errors import Refused
from app.files import content_of
from app.payout import worked_out
from app.records import (
    Appeal,
    Claim,
    Cover,
    Document,
    Kind,
    Next,
    Payment,
    Policy,
    Refusal,
    Status,
    Sum,
)
from app.shapes import (
    Claims,
    ClaimView,
    EventType,
    Filters,
    NewAppeal,
    NewClaim,
    NewDocument,
    PolicyView,
)

PAGE = 20
MOST_DOCUMENTS = 10
CHECK, REVIEW, PAYMENT, APPEAL = 3, 3, 1, 10  # working days
DOCUMENTS = timedelta(days=30)
APPEALS = timedelta(days=28)
STEP_HOUR = 8
OPEN: tuple[Status, ...] = ("checking", "waiting_for_documents", "in_review")
FIRST_NUMBER = 1001


@dataclass(frozen=True)
class News:
    """One event for the webhooks, with the claim as it was right after."""

    type: EventType
    at: datetime
    claim: ClaimView
    document: str | None = None


class Book:
    def __init__(
        self,
        user: str,
        where: ZoneInfo,
        now: datetime,
        policies: list[Policy],
        claims: list[Claim],
    ) -> None:
        self.user = user
        self.where = where
        self.now = now
        self.policies = {one.id: one for one in policies}
        self.claims = {one.id: one for one in claims}
        self.news: list[News] = []

    @property
    def today(self) -> date:
        return self.now.astimezone(self.where).date()

    # Reading

    def policy(self, policy_id: str) -> Policy:
        if policy_id not in self.policies:
            raise Refused("not_found", f"there is no policy '{policy_id}'; see GET /policies")
        return self.policies[policy_id]

    def policy_view(self, policy: Policy) -> PolicyView:
        status = "active"
        if self.today < policy.starts:
            status = "not_started"
        elif self.today > policy.ends:
            status = "ended"
        covers = []
        for cover in policy.covers:
            spans = []
            for first, last in years(policy.starts, policy.ends):
                used = self.used(policy, cover, first, last)
                left = cover.limit_per_year_cents - used
                spans.append(
                    {"first_day": first, "last_day": last, "used_cents": used, "left_cents": left}
                )
            covers.append({**cover.model_dump(), "years": spans})
        return PolicyView.model_validate(
            {
                "id": policy.id,
                "name": policy.name,
                "starts": policy.starts,
                "ends": policy.ends,
                "status": status,
                "covers": covers,
            },
            strict=False,
        )

    def used(self, policy: Policy, cover: Cover, first: date, last: date) -> int:
        """What approved claims counted against one year of a cover (27, 30)."""
        return sum(
            one.sum.counted_cents
            for one in self.claims.values()
            if one.sum
            and one.payout
            and (one.policy, one.cover) == (policy.id, cover.id)
            and first <= one.event_date <= last
        )

    def claim(self, claim_id: str) -> Claim:
        if claim_id not in self.claims:
            raise Refused("not_found", f"there is no claim '{claim_id}'; see GET /claims")
        return self.claims[claim_id]

    def cover_of(self, claim: Claim) -> Cover:
        covers = self.policies[claim.policy].covers
        return next(one for one in covers if one.id == claim.cover)

    def missing(self, claim: Claim) -> list[Kind]:
        there = {one.kind for one in claim.documents if one.status == "received"}
        return [kind for kind in self.cover_of(claim).documents if kind not in there]

    def claim_view(self, claim: Claim) -> ClaimView:
        until = claim.decided_on + APPEALS if claim.decided_on else None
        appealable = claim.status in ("refused", "paid") and claim.appeal is None
        return ClaimView.model_validate(
            {
                **claim.model_dump(exclude={"request_id"}),
                "policy_name": self.policies[claim.policy].name,
                "cover_name": self.cover_of(claim).name,
                "missing_documents": self.missing(claim),
                "appeal_until": until if appealable else None,
            }
        )

    def listed(self, asked: Filters) -> Claims:
        wanted = (asked.q or "").casefold()
        found = [
            one
            for one in self.claims.values()
            if asked.policy in (None, one.policy)
            and asked.status in (None, one.status)
            and any(
                wanted in text.casefold()
                for text in (one.id, one.description, self.cover_of(one).name)
            )
        ]
        found.sort(key=lambda one: (one.filed_at, one.number), reverse=True)
        first = (asked.page - 1) * PAGE
        lines = [self.claim_view(one).model_dump() for one in found[first : first + PAGE]]
        return Claims.model_validate(
            {"claims": lines, "page": asked.page, "more": len(found) > first + PAGE}
        )

    # Filing

    def file(self, new: NewClaim, request_id: str | None, claim_id: str | None = None) -> Claim:
        """A new claim, or the first one when its request is sent again (6, 43)."""
        fields = new.model_dump(include=set(NewClaim.model_fields))
        for one in self.claims.values():
            if request_id is not None and one.request_id == request_id:
                if one.model_dump(include=set(fields)) != fields:
                    message = f"this request_id was used for {one.id} with other fields"
                    raise Refused("request_id_used", message, {"claim": one.id})
                return one
        self.check(new)
        claim = Claim(
            **fields,
            id=claim_id or f"CLM-{self.next_number()}",
            request_id=request_id,
            status="checking",
            filed_at=self.now,
            next=Next(what="document_check", on=working_days_after(self.today, CHECK)),
        )
        claim.step(self.now, "checking", "The claim was filed.")
        self.claims[claim.id] = claim
        return claim

    def next_number(self) -> int:
        return max((one.number + 1 for one in self.claims.values()), default=FIRST_NUMBER)

    def check(self, new: NewClaim) -> None:
        policy = self.policies.get(new.policy)
        if policy is None:
            raise Refused("unknown_policy", f"there is no policy '{new.policy}'; see GET /policies")
        cover = next((one for one in policy.covers if one.id == new.cover), None)
        if cover is None:
            known = [one.id for one in policy.covers]
            message = f"{policy.id} has no cover '{new.cover}'; it has {', '.join(known)}"
            raise Refused("unknown_cover", message, {"covers": known})
        if new.event_date > self.today:
            raise Refused("event_in_future", f"event_date is after today, {self.today}")
        if not policy.starts <= new.event_date <= policy.ends:
            message = f"{policy.id} covers events from {policy.starts} to {policy.ends} only"
            raise Refused("outside_policy", message)
        if (self.today - new.event_date).days > cover.filing_days:
            last = new.event_date + timedelta(days=cover.filing_days)
            message = f"the last day to file this was {last}, {cover.filing_days} days after it"
            raise Refused("too_late", message, {"last_day": last.isoformat()})
        wanted = (new.policy, new.cover, new.event_date)
        for one in self.claims.values():
            same = (one.policy, one.cover, one.event_date) == wanted
            if same and one.status != "withdrawn":
                message = f"{one.id} already claims this cover for {one.event_date}"
                raise Refused("already_claimed", message, {"claim": one.id})

    # Documents

    def open(self, claim: Claim) -> None:
        if claim.status not in OPEN:
            message = f"{claim.id} is {claim.status}; this is possible only before the decision"
            raise Refused("claim_closed", message, {"status": claim.status})

    def add_document(self, claim_id: str, new: NewDocument, sender: str | None = None) -> Claim:
        """One document, from the user or from the sender named (12, 24)."""
        claim = self.claim(claim_id)
        self.open(claim)
        document = self.keep(claim, new, sender or self.user, with_appeal=False)
        if claim.status == "waiting_for_documents" and not self.missing(claim):
            self.review(claim)
        if sender is not None:
            self.tell("document.received", claim, document.id)
        return claim

    def keep(self, claim: Claim, new: NewDocument, sender: str, with_appeal: bool) -> Document:
        if len(claim.documents) >= MOST_DOCUMENTS:
            message = f"a claim holds {MOST_DOCUMENTS} documents at most"
            raise Refused("too_many_documents", message)
        content = content_of(new)
        digest = hashlib.sha256(content).hexdigest()
        for one in claim.documents:
            if one.sha256 == digest:
                message = f"this file is already on {claim.id} as {one.id}, {one.file_name}"
                raise Refused("already_sent", message, {"document": one.id})
        document = Document(
            id=f"doc_{sum(len(one.documents) for one in self.claims.values()) + 1}",
            kind=new.kind,
            file_name=new.file_name,
            amount_cents=new.amount_cents,
            size_bytes=len(content),
            sha256=digest,
            sent_by=sender,
            sent_at=self.now,
            with_appeal=with_appeal,
            status="received",
            problem=None,
        )
        claim.documents.append(document)
        return document

    def reject_document(self, document_id: str, problem: str) -> Claim:
        """The insurer can't use a document (15)."""
        found = [
            (claim, one)
            for claim in self.claims.values()
            for one in claim.documents
            if one.id == document_id
        ]
        if not found:
            raise Refused("not_found", f"there is no document '{document_id}'")
        claim, document = found[0]
        if not (claim.status == "appealed" and document.with_appeal):
            self.open(claim)
        if document.status == "rejected":
            raise Refused("claim_closed", f"{document_id} is already rejected")
        document.status, document.problem = "rejected", problem
        lacking = claim.status == "in_review" and bool(self.missing(claim))
        if lacking:
            self.ask(claim)
        self.tell("document.rejected", claim, document.id)
        if lacking:
            self.tell("documents.needed", claim)
        return claim

    # Withdrawing and appealing

    def withdraw(self, claim_id: str) -> Claim:
        claim = self.claim(claim_id)
        self.open(claim)
        claim.next = claim.documents_due = None
        claim.step(self.now, "withdrawn", "The claim was withdrawn.")
        return claim

    def appeal(self, claim_id: str, new: NewAppeal) -> Claim:
        """The one appeal, with its documents taken in order (34, 35, 41)."""
        claim = self.claim(claim_id)
        if claim.appeal is not None:
            raise Refused("already_appealed", f"{claim.id} was already appealed; that works once")
        if claim.status == "withdrawn":
            raise Refused("claim_closed", f"{claim.id} is withdrawn", {"status": claim.status})
        if claim.decided_on is None or claim.status == "approved":
            message = f"{claim.id} is {claim.status}; it can be appealed once refused or paid"
            raise Refused("not_decided", message, {"status": claim.status})
        last = claim.decided_on + APPEALS
        if self.today > last:
            message = f"the last day to appeal was {last}"
            raise Refused("appeal_too_late", message, {"last_day": last.isoformat()})
        for one in new.documents:
            self.keep(claim, one, self.user, with_appeal=True)
        claim.appeal = Appeal(reason=new.reason, made_on=self.today)
        claim.next = Next(what="appeal_decision", on=working_days_after(self.today, APPEAL))
        claim.step(self.now, "appealed", "The decision was appealed.")
        return claim

    # Steps that fall due

    def due(self, claim: Claim) -> datetime | None:
        if claim.next is None:
            return None
        return at(claim.next.on, 0 if claim.next.what == "refusal" else STEP_HOUR, self.where)

    def forward(self, to: datetime) -> None:
        """The time moved on, with each step that falls due at its own time (10, 11)."""
        if to < self.now:
            raise Refused("bad_time", f"the time only moves forward; it is {shown(self.now)}")
        while True:
            waiting = [
                (when, one.filed_at, one.number, one.id)
                for one in self.claims.values()
                if (when := self.due(one)) is not None and when <= to
            ]
            if not waiting:
                break
            self.now, _, _, claim_id = min(waiting)
            self.take_step(self.claims[claim_id])
        self.now = to

    def take_step(self, claim: Claim) -> None:
        assert claim.next is not None
        match claim.next.what:
            case "document_check":
                self.check_documents(claim)
            case "refusal":
                self.refuse(claim, "documents_missing")
                self.tell("claim.refused", claim)
            case "decision":
                self.decide(claim)
            case "payment":
                self.pay(claim.id)
            case "appeal_decision":
                self.decide_appeal(claim)

    def check_documents(self, claim: Claim) -> None:
        if self.missing(claim):
            self.ask(claim)
            self.tell("documents.needed", claim)
        else:
            self.review(claim)

    def ask(self, claim: Claim) -> None:
        claim.documents_due = self.today + DOCUMENTS
        claim.next = Next(what="refusal", on=claim.documents_due + ONE)
        missing = ", ".join(self.missing(claim))
        note = f"Documents are missing: {missing}. The last day for them is {claim.documents_due}."
        claim.step(self.now, "waiting_for_documents", note)

    def review(self, claim: Claim) -> None:
        claim.documents_due = None
        claim.next = Next(what="decision", on=working_days_after(self.today, REVIEW))
        claim.step(self.now, "in_review", "Every needed document is there.")

    def sum_of(self, claim: Claim) -> Sum:
        """The payout as it stands now; what the claim itself used counts as left (26, 37)."""
        policy, cover = self.policies[claim.policy], self.cover_of(claim)
        first, last = next(
            one for one in years(policy.starts, policy.ends) if one[0] <= claim.event_date <= one[1]
        )
        own = claim.sum.counted_cents if claim.sum and claim.payout else 0
        left = cover.limit_per_year_cents - self.used(policy, cover, first, last) + own
        receipts = sum(one.amount_cents or 0 for one in claim.documents if one.status == "received")
        return worked_out(claim.amount_cents, receipts, cover, left)

    def decide(self, claim: Claim) -> None:
        worked = self.sum_of(claim)
        if worked.payout_cents:
            claim.decided_on = self.today
            self.approve(claim, worked)
        else:
            self.refuse(claim, why(worked), worked)
            self.tell("claim.refused", claim)

    def approve(self, claim: Claim, worked: Sum) -> None:
        claim.sum, claim.refusal = worked, None
        claim.next = Next(what="payment", on=working_days_after(self.today, PAYMENT))
        claim.step(self.now, "approved", f"Approved with {euros(worked.payout_cents)}.")
        self.tell("claim.approved", claim)

    def refuse(self, claim: Claim, reason: Refusal, worked: Sum | None = None) -> None:
        notes = {
            "documents_missing": "Refused: needed documents are missing.",
            "year_used_up": "Refused: nothing is left of the yearly limit.",
            "below_excess": "Refused: the amount that counts is not more than the excess.",
        }
        claim.decided_on = self.today
        claim.refusal, claim.sum = reason, worked
        claim.next = claim.documents_due = None
        claim.step(self.now, "refused", notes[reason])

    def pay(self, claim_id: str) -> Claim:
        claim = self.claim(claim_id)
        if claim.status != "approved":
            message = f"{claim.id} is {claim.status}; only an approved claim is paid"
            raise Refused("claim_closed", message, {"status": claim.status})
        cents = claim.payout - sum(one.cents for one in claim.payments)
        claim.payments.append(Payment(paid_on=self.today, cents=cents))
        claim.next = None
        claim.step(self.now, "paid", f"{euros(cents)} were paid.")
        self.tell("claim.paid", claim)
        return claim

    def decide_appeal(self, claim: Claim) -> None:
        """Only a higher payout changes anything (38, 39)."""
        assert claim.appeal is not None
        missing = self.missing(claim)
        worked = None if missing else self.sum_of(claim)
        claim.appeal.decided_on = claim.decided_on = self.today
        if worked and worked.payout_cents > claim.payout:
            claim.appeal.result = "accepted"
            self.approve(claim, worked)
            return
        claim.appeal.result = "turned_down"
        if claim.payments:
            claim.next = None
            claim.step(self.now, "paid", "The appeal was turned down; the payout stays.")
        else:
            self.refuse(claim, why(worked) if worked else "documents_missing", worked)
        self.tell("appeal.turned_down", claim)

    def tell(self, kind: EventType, claim: Claim, document: str | None = None) -> None:
        self.news.append(News(kind, self.now, self.claim_view(claim), document))


def why(worked: Sum) -> Refusal:
    """The reason when a sum comes to nothing (28)."""
    return "below_excess" if worked.year_left_cents else "year_used_up"


def euros(cents: int) -> str:
    return f"€{cents // 100:,}.{cents % 100:02}"
