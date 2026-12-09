"""The starting data: policies, and what was done and when, played through the rules."""

from datetime import UTC, datetime
from typing import Annotated, Literal, Self
from zoneinfo import ZoneInfo, available_timezones

from pydantic import AfterValidator, BeforeValidator, Field, model_validator

from app.book import Book
from app.errors import Refused
from app.records import Given, Policy, Status
from app.shapes import NewAppeal, NewClaim, NewDocument, Text


def local(given: object) -> datetime:
    """A local time with no offset, to the second, like 2027-03-22T09:00:00."""
    message = "write a local time like 2027-03-22T09:00:00"
    if not isinstance(given, str):
        raise ValueError(message)
    try:
        read = datetime.fromisoformat(given)
    except ValueError as error:
        raise ValueError(message) from error
    if read.isoformat() != given or read.tzinfo is not None or read.microsecond:
        raise ValueError(message)
    return read


def zone(name: str) -> str:
    if name not in available_timezones():
        message = f"'{name}' is not a time zone; give a name like Europe/Berlin"
        raise ValueError(message)
    return name


def numbered(claim_id: str) -> str:
    number = claim_id.removeprefix("CLM-")
    if not (number.isascii() and number.isdigit()) or claim_id != f"CLM-{int(number)}":
        message = "a claim's id is like CLM-7305"
        raise ValueError(message)
    return claim_id


Local = Annotated[datetime, BeforeValidator(local)]


class Now(Given):
    local: Local
    time_zone: Annotated[str, AfterValidator(zone)]


class File(Given):
    do: Literal["file"]
    at: Local
    claim: Annotated[str, AfterValidator(numbered)]
    given: NewClaim


class AddDocument(Given):
    do: Literal["add_document"]
    at: Local
    claim: str
    given: NewDocument


class RejectDocument(Given):
    do: Literal["reject_document"]
    at: Local
    document: str
    problem: Text


class Withdraw(Given):
    do: Literal["withdraw"]
    at: Local
    claim: str


class MakeAppeal(Given):
    do: Literal["appeal"]
    at: Local
    claim: str
    given: NewAppeal


Done = Annotated[
    File | AddDocument | RejectDocument | Withdraw | MakeAppeal, Field(discriminator="do")
]


class Outcome(Given):
    """What a claim must have come to by `now`; nothing paid is a payout of 0."""

    claim: str
    status: Status
    payout_cents: int


class Data(Given):
    now: Now
    user: str
    policies: list[Policy]
    history: list[Done] = Field(default=[])
    outcomes: list[Outcome] = Field(default=[])

    @model_validator(mode="after")
    def whole(self) -> Self:
        if len({one.id for one in self.policies}) != len(self.policies):
            message = "two policies have the same id"
            raise ValueError(message)
        return self


def replay(book: Book, one: Done) -> None:
    match one:
        case File():
            if one.claim in book.claims:
                raise Refused("malformed", f"history files {one.claim} twice")
            book.file(one.given, None, one.claim)
        case AddDocument():
            book.add_document(one.claim, one.given)
        case RejectDocument():
            book.reject_document(one.document, one.problem)
        case Withdraw():
            book.withdraw(one.claim)
        case MakeAppeal():
            book.appeal(one.claim, one.given)


def loaded(data: Data) -> Book:
    """A book whose claims went through the rules, so data that breaks one is refused."""
    where = ZoneInfo(data.now.time_zone)
    times = [one.at.replace(tzinfo=where).astimezone(UTC) for one in data.history]
    now = data.now.local.replace(tzinfo=where).astimezone(UTC)
    book = Book(data.user, where, times[0] if times else now, data.policies, [])
    for when, one in zip(times, data.history, strict=True):
        book.forward(when)
        replay(book, one)
    book.forward(now)
    for wanted in data.outcomes:
        claim = book.claim(wanted.claim)
        if (claim.status, claim.payout) != (wanted.status, wanted.payout_cents):
            message = f"{claim.id} came to {claim.status} with {claim.payout} cents"
            raise Refused("malformed", f"{message}, not to {wanted.status}, {wanted.payout_cents}")
    book.news.clear()
    return book
