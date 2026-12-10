"""What the API takes and gives back. A field that is not here is refused, never ignored."""

import json
from datetime import time
from typing import Annotated, Literal

import httpx
from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

Title = Annotated[str, Field(min_length=1, max_length=200)]
Notes = Annotated[str, Field(max_length=5000)]
Local = Annotated[str, Field(description="Local time with no offset, like 2027-03-25T10:00:00")]
Zone = Annotated[str, Field(description="A named time zone, like Europe/Berlin")]
Weekday = Literal["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"]
Answer = Literal["yes", "no", "maybe"]
Invited = Annotated[
    list[str],
    Field(description="Emails of people from GET /people; never the organiser", max_length=100),
]


class Given(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)

    @model_validator(mode="before")
    @classmethod
    def whole(cls, given: object) -> object:
        """JSON can carry half a character, such as \\ud800, which can't be sent back."""
        try:
            json.dumps(given, ensure_ascii=False, default=str).encode()
        except UnicodeEncodeError as error:
            message = "a text holds half a character; send whole ones"
            raise ValueError(message) from error
        return given


class Repeat(Given):
    every: Literal["day", "week", "month"]
    interval: int = Field(default=1, ge=1, le=12, description="2 with week is every second week")
    weekdays: list[Weekday] | None = Field(
        default=None, description="Only with every week; must include the weekday of start"
    )
    count: int | None = Field(default=None, ge=1, description="How many times; or give until")
    until: str | None = Field(default=None, description="The last day, like 2027-06-30; or count")


class NewEvent(Given):
    title: Title
    notes: Notes = ""
    start: Local
    end: Local
    time_zone: Zone
    repeat: Repeat | None = None
    people: Invited = []
    room: str | None = Field(default=None, description="A room's id from GET /rooms")
    request_id: str | None = Field(
        default=None,
        max_length=100,
        description="Any text of yours; sending it again with the same body creates nothing new",
    )


class EventChange(Given):
    """Only the fields given are changed. `people` is the whole new list."""

    # Made by a factory, so that the API file shows no default: a field left out stays as it is.
    title: Title = Field(default_factory=str)
    notes: Notes = Field(default_factory=str)
    start: Local = Field(default_factory=str)
    end: Local = Field(default_factory=str)
    time_zone: Zone = Field(default_factory=str)
    repeat: Repeat | None = Field(default=None, description="Null makes it happen once")
    people: Invited = Field(default_factory=list)
    room: str | None = Field(default=None, description="Null gives the room back")


class NewReply(Given):
    reply: Answer


class FreeTimes(Given):
    people: Invited
    minutes: int = Field(ge=15, le=480)
    from_: str = Field(alias="from", description="With an offset: 2027-03-25T00:00:00+01:00")
    to: str = Field(description="With an offset; 14 days after from at most")


class NewWebhook(Given):
    url: str = Field(description="Where events are posted")
    token: str = Field(min_length=8, description="Sent back in X-Calendar-Token on every delivery")
    events: list[Literal["invitation.answered", "event.moved"]] = Field(min_length=1)

    @field_validator("url")
    @classmethod
    def web(cls, url: str) -> str:
        try:
            host = httpx.URL(url).host
        except httpx.InvalidURL:
            host = ""
        whole = url.isprintable() and " " not in url
        if not whole or not host or not url.startswith(("http://", "https://")):
            message = "give a whole web address starting with http:// or https://"
            raise ValueError(message)
        return url

    @field_validator("token")
    @classmethod
    def sendable(cls, token: str) -> str:
        if not (token.isascii() and token.isprintable() and token == token.strip()):
            message = "a header can't carry this; use plain letters, digits and signs"
            raise ValueError(message)
        return token


class Person(BaseModel):
    email: str
    reply: Literal["waiting", "yes", "no", "maybe"]


class Event(BaseModel):
    id: str
    series_id: str | None = Field(description="The series this repeat belongs to")
    title: str
    notes: str
    start: str
    end: str
    time_zone: str
    start_utc: str
    end_utc: str
    repeat: Repeat | None
    organiser: str
    people: list[Person]
    room: str | None
    status: Literal["confirmed", "cancelled"]


class Lost(BaseModel):
    id: str
    was: Literal["changed", "cancelled"]


class ChangedEvent(Event):
    dropped: list[Lost] = Field(
        default=[], description="Single changes and cancellations that this change undid"
    )


class Events(BaseModel):
    events: list[Event]
    page: int
    more: bool


class Contact(Given):
    name: str
    email: str
    role: str
    time_zone: str
    working_days: list[Weekday]
    works_from: str
    works_to: str

    @field_validator("works_from", "works_to")
    @classmethod
    def clock(cls, text: str) -> str:
        """Hours are compared as they are written, so 9:00 would come after 17:00."""
        if time.fromisoformat(text).strftime("%H:%M") != text:
            message = "write it like 09:00"
            raise ValueError(message)
        return text


class People(BaseModel):
    people: list[Contact]


class Room(Given):
    id: str
    name: str
    seats: int


class Rooms(BaseModel):
    rooms: list[Room]


class Now(Given):
    local: Local
    time_zone: Zone


class Single(Given):
    """What the starting data says of one repeat, named by its local start."""

    repeat: Local
    change: EventChange = Field(default_factory=EventChange)
    replies: dict[str, Answer] = {}
    cancelled: bool = False


class Seed(Given):
    organiser: str
    event: NewEvent
    replies: dict[str, Answer] = {}
    singles: list[Single] = []
    cancelled: bool = False


class Data(Given):
    """The starting data, as a reset takes it."""

    now: Now
    user: str
    people: list[Contact]
    rooms: list[Room]
    events: list[Seed]


class FreeTime(BaseModel):
    start_utc: str
    end_utc: str
    rooms: list[str]


class Free(BaseModel):
    times: list[FreeTime]
    more: bool


class Webhook(BaseModel):
    id: str
    url: str
    events: list[str]


class Problem(BaseModel):
    code: str
    message: str
    details: dict[str, object]


class Error(BaseModel):
    error: Problem
