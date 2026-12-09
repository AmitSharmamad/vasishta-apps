"""What the app keeps: policies and claims, as they stand in the file and in GET /changes."""

from datetime import date, datetime
from typing import Annotated, Literal, Self

from pydantic import BaseModel, BeforeValidator, ConfigDict, Field, model_validator

Cents = Annotated[int, Field(ge=1, le=10_000_000)]
Kind = Literal[
    "receipt",
    "cancellation_notice",
    "loss_report",
    "medical_report",
    "repair_report",
    "damage_report",
    "photo",
]
Status = Literal[
    "checking",
    "waiting_for_documents",
    "in_review",
    "approved",
    "paid",
    "refused",
    "appealed",
    "withdrawn",
]
Refusal = Literal["documents_missing", "year_used_up", "below_excess"]


def day(given: object) -> date:
    """A day written as 2027-02-11 and in no other way."""
    message = "write a real day like 2027-02-11"
    if not isinstance(given, str):
        raise ValueError(message)
    try:
        read = date.fromisoformat(given)
    except ValueError as error:
        raise ValueError(message) from error
    if read.isoformat() != given:
        raise ValueError(message)
    return read


Day = Annotated[date, BeforeValidator(day)]


class Given(BaseModel):
    """What comes from outside: a field that is not here is refused, never ignored."""

    model_config = ConfigDict(extra="forbid", strict=True)


class Cover(Given):
    id: str
    name: str
    what: str = Field(description="What this cover is for")
    limit_per_claim_cents: int = Field(ge=1)
    limit_per_year_cents: int = Field(ge=1)
    excess_cents: int = Field(ge=0, description="What you bear of each claim")
    filing_days: int = Field(ge=0, description="How many days after the event you can file")
    documents: list[Kind] = Field(description="The kinds of document every claim needs")

    @model_validator(mode="after")
    def whole(self) -> Self:
        if "receipt" not in self.documents or len(set(self.documents)) != len(self.documents):
            message = "a cover needs a receipt, and names each kind of document once"
            raise ValueError(message)
        return self


class Policy(Given):
    id: str
    name: str
    starts: Day
    ends: Day
    covers: list[Cover] = Field(min_length=1)

    @model_validator(mode="after")
    def whole(self) -> Self:
        if self.ends < self.starts or (self.starts.month, self.starts.day) == (2, 29):
            message = "a policy ends on or after the day it starts, and never starts on 29 February"
            raise ValueError(message)
        if self.ends.year == date.max.year:
            message = "a policy ends before the year 9999"
            raise ValueError(message)
        if len({cover.id for cover in self.covers}) != len(self.covers):
            message = "a policy has each cover once"
            raise ValueError(message)
        return self


class Document(BaseModel):
    id: str
    kind: Kind
    file_name: str
    amount_cents: int | None = Field(description="The total of a receipt")
    size_bytes: int
    sha256: str
    sent_by: str
    sent_at: datetime
    with_appeal: bool
    status: Literal["received", "rejected"]
    problem: str | None = Field(description="Why it was rejected")


class Sum(BaseModel):
    """How the payout was worked out, in this order."""

    claimed_cents: int
    receipts_cents: int
    covered_cents: int = Field(description="The smaller of the two above")
    limit_per_claim_cents: int
    year_left_cents: int = Field(description="What was left of the year for this claim")
    counted_cents: int = Field(description="The covered amount after both limits")
    excess_cents: int
    payout_cents: int = Field(description="The counted amount less the excess")


class Payment(BaseModel):
    paid_on: date
    cents: int


class Appeal(BaseModel):
    reason: str
    made_on: date
    decided_on: date | None = None
    result: Literal["accepted", "turned_down"] | None = None


class Step(BaseModel):
    at: datetime
    status: Status
    note: str


class Next(BaseModel):
    what: Literal["document_check", "refusal", "decision", "payment", "appeal_decision"]
    on: date


class Claim(BaseModel):
    id: str
    policy: str
    cover: str
    event_date: date
    amount_cents: int
    description: str
    request_id: str | None
    status: Status
    filed_at: datetime
    next: Next | None = Field(
        default=None, description="What happens next by itself, and on which day"
    )
    documents_due: date | None = Field(
        default=None, description="The last day to send what is missing, while the claim waits"
    )
    decided_on: date | None = None
    refusal: Refusal | None = None
    sum: Sum | None = None
    payments: list[Payment] = []
    documents: list[Document] = []
    appeal: Appeal | None = None
    steps: list[Step] = []

    @property
    def number(self) -> int:
        return int(self.id.removeprefix("CLM-"))

    @property
    def payout(self) -> int:
        return self.sum.payout_cents if self.sum else 0

    def step(self, at: datetime, status: Status, note: str) -> None:
        self.status = status
        self.steps.append(Step(at=at, status=status, note=note))
