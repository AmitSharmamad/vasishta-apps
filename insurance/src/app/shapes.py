"""What the API takes and gives back."""

from datetime import date, datetime
from typing import Annotated, Literal
from urllib.parse import urlsplit

from pydantic import AfterValidator, BaseModel, ConfigDict, Field

from app.records import (
    Appeal,
    Cents,
    Cover,
    Day,
    Document,
    Given,
    Kind,
    Next,
    Payment,
    Refusal,
    Status,
    Step,
    Sum,
)

EventType = Literal[
    "documents.needed",
    "document.received",
    "document.rejected",
    "claim.approved",
    "claim.refused",
    "claim.paid",
    "appeal.turned_down",
]


def filled(text: str) -> str:
    if not text.strip():
        message = "this must not be blank"
        raise ValueError(message)
    return text


def web(url: str) -> str:
    whole = url.isprintable() and " " not in url
    if not whole or not url.startswith(("http://", "https://")) or not urlsplit(url).hostname:
        message = "give a web address starting with http:// or https://"
        raise ValueError(message)
    return url


Text = Annotated[str, Field(min_length=1, max_length=2000), AfterValidator(filled)]


class NewClaim(Given):
    policy: str = Field(description="A policy's id, like POL-22918")
    cover: str = Field(description="The id of one of the policy's covers")
    event_date: Day = Field(description="The day it happened, like 2027-02-11")
    amount_cents: Cents = Field(description="What you claim, in cents: 16400 is 164 euros")
    description: Text = Field(description="What happened")


class FiledClaim(NewClaim):
    request_id: str | None = Field(
        default=None,
        min_length=1,
        max_length=100,
        description="Any text of yours; sending it again with the same fields files nothing new",
    )


class NewDocument(Given):
    kind: Kind
    file_name: str = Field(
        min_length=1, max_length=100, description="Ends with .pdf, .jpg, .jpeg, .png or .txt"
    )
    amount_cents: Cents | None = Field(
        default=None, description="The receipt's total in cents; only for a receipt, and needed"
    )
    text: str | None = Field(default=None, description="The content of a .txt file")
    base64: str | None = Field(default=None, description="The content of any file; or give text")


class NewAppeal(Given):
    reason: Text = Field(description="Why the decision should change")
    documents: list[NewDocument] = Field(default=[], max_length=10)


class NewWebhook(Given):
    url: Annotated[str, AfterValidator(web)] = Field(description="Where events are posted")
    events: list[EventType] = Field(min_length=1)


class Filters(BaseModel):
    model_config = ConfigDict(extra="forbid")

    policy: str | None = Field(default=None, description="Only this policy's claims")
    status: Status | None = Field(default=None, description="Only claims with this status")
    q: str | None = Field(default=None, description="Text in the id, description or cover's name")
    page: int = Field(default=1, ge=1)


class CoverName(BaseModel):
    id: str
    name: str


class PolicyLine(BaseModel):
    id: str
    name: str
    starts: date = Field(description="The first day insured")
    ends: date = Field(description="The last day insured")
    status: Literal["not_started", "active", "ended"]
    covers: list[CoverName]


class Policies(BaseModel):
    policies: list[PolicyLine]


class Year(BaseModel):
    first_day: date
    last_day: date
    used_cents: int
    left_cents: int


class CoverView(Cover):
    years: list[Year] = Field(description="The yearly limit, for events in each insurance year")


class PolicyView(BaseModel):
    id: str
    name: str
    starts: date
    ends: date
    status: Literal["not_started", "active", "ended"]
    covers: list[CoverView]


class ClaimLine(BaseModel):
    id: str
    policy: str
    policy_name: str
    cover: str
    cover_name: str
    event_date: date
    amount_cents: int
    description: str
    status: Status
    filed_at: datetime


class Claims(BaseModel):
    claims: list[ClaimLine]
    page: int
    more: bool


class ClaimView(ClaimLine):
    next: Next | None = Field(description="What happens next by itself, and on which day")
    missing_documents: list[Kind] = Field(description="Needed kinds that are not there")
    documents_due: date | None = Field(description="The last day to send what is missing")
    decided_on: date | None
    refusal: Refusal | None = Field(description="Why nothing is paid")
    sum: Sum | None
    payments: list[Payment]
    documents: list[Document]
    appeal_until: date | None = Field(
        description="The last day to appeal a refused or paid claim, also once it has passed"
    )
    appeal: Appeal | None
    steps: list[Step]


class Webhook(BaseModel):
    id: str
    url: str
    events: list[EventType]


class WebhookKey(BaseModel):
    algorithm: Literal["ed25519"]
    public_key: str = Field(description="The 32 bytes of the key, in hex")


class Problem(BaseModel):
    code: str
    message: str
    details: dict[str, object]


class Error(BaseModel):
    error: Problem
