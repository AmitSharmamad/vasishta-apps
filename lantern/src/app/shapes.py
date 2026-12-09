"""What the app takes and gives back. A field that is not here is refused, never ignored."""

import json
from datetime import date, datetime
from typing import Annotated, Literal, Self

from pydantic import (
    AfterValidator,
    BaseModel,
    BeforeValidator,
    ConfigDict,
    Field,
    PlainSerializer,
    model_validator,
)

from app.times import day, local, moment, shown, utc, zone

Kind = Literal["film", "sound"]
State = Literal["coming", "out", "left"]
ENDINGS: dict[Kind, str] = {"film": "mp4", "sound": "m4a"}


def line(text: str) -> str:
    if not text.strip() or not text.isprintable():
        message = "give a text in one line"
        raise ValueError(message)
    return text


def counted(start: str) -> AfterValidator:
    """An id that counts, such as ti_12."""

    def check(text: str) -> str:
        number = text.removeprefix(start)
        plain = number.isascii() and number.isdigit() and len(number) <= 9
        if text == number or not plain or number.startswith("0"):
            message = f"an id here is {start} and a number from 1"
            raise ValueError(message)
        return text

    return AfterValidator(check)


def language(text: str) -> str:
    if not (len(text) == 2 and text.isascii() and text.isalpha() and text.islower()):
        message = "a language is two small letters, like en"
        raise ValueError(message)
    return text


Line = Annotated[str, Field(max_length=1000), AfterValidator(line)]
TitleId = Annotated[str, counted("ti_")]
SeriesId = Annotated[str, counted("se_")]
Second = Annotated[int, Field(ge=0)]
Moment = Annotated[datetime, BeforeValidator(moment), PlainSerializer(shown)]
Day = Annotated[date, BeforeValidator(day), PlainSerializer(date.isoformat)]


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


class Chapter(Given):
    start: Second = Field(description="Seconds from the start of the title")
    name: Line


class Caption(Given):
    start: Second = Field(description="When it is said, in seconds from the start of the title")
    end: Second
    text: Line = Field(description="The words that are said")


class Title(Given):
    """A title as it is kept."""

    id: TitleId
    title: Line
    channel: Line
    series: SeriesId | None = None
    part: Annotated[int, Field(ge=1)] | None = None
    kind: Kind
    file: str
    description: Line
    made_on: Day
    language: Annotated[str, AfterValidator(language)]
    seconds: Annotated[int, Field(ge=1)]
    out_at: Moment
    leaves_at: Moment | None = None
    chapters: Annotated[list[Chapter], Field(min_length=1)]
    captions: list[Caption]

    @model_validator(mode="after")
    def possible(self) -> Self:
        starts = [one.start for one in self.chapters]
        edges = [edge for one in self.captions for edge in (one.start, one.end)]
        faults = {
            "give series and part together": (self.series is None) != (self.part is None),
            "leaves_at is after out_at": self.leaves_at is not None
            and self.leaves_at <= self.out_at,
            "the file does not fit the kind": not self.file.endswith(f".{ENDINGS[self.kind]}"),
            "chapters start at 0 and go up, before the end": starts[0] != 0
            or starts != sorted(set(starts))
            or starts[-1] >= self.seconds,
            "captions go in order, none over another or past the end": edges != sorted(edges)
            or any(one.start == one.end for one in self.captions)
            or max(edges, default=0) > self.seconds,
        }
        for message, wrong in faults.items():
            if wrong:
                raise ValueError(f"{self.id}: {message}")
        return self


class SeriesName(Given):
    id: SeriesId
    name: Line


class Watched(Given):
    """The user watched `title` up to the second `at`, at the time `on`."""

    title: TitleId
    at: int
    on: Moment


class Now(Given):
    local: Annotated[datetime, BeforeValidator(local), PlainSerializer(datetime.isoformat)]
    time_zone: str

    @model_validator(mode="after")
    def known(self) -> Self:
        self.moment()
        return self

    def moment(self) -> datetime:
        """In UTC; a time that happens twice in autumn is the first of the two."""
        return utc(self.local.replace(tzinfo=zone(self.time_zone)))


class Data(Given):
    """The starting data, as a reset takes it."""

    now: Now
    user: Line
    series: list[SeriesName]
    titles: list[Title]
    places: list[Watched]


class Place(Given):
    """Where the user stopped, as it is kept; `turn` says which title was watched later."""

    title: TitleId
    at: int
    on: Moment
    turn: int


class SeriesPart(BaseModel):
    id: str
    name: str
    part: int = Field(description="The number of this title in the series, from 1")
    parts: int = Field(description="How many parts the series has")


class PlaceView(BaseModel):
    at: int = Field(description="Seconds from the start")
    on: str = Field(description="When the user stopped there")
    watched: bool = Field(description="True when the user stopped in the last 5 %: seen to the end")


class TitleView(BaseModel):
    id: str
    title: str
    channel: str
    series: SeriesPart | None
    kind: Kind = Field(description="sound means there is no picture")
    description: str
    language: str = Field(description="Two letters, like en; the captions are in it too")
    seconds: int = Field(description="The length")
    made_on: str = Field(description="The day it was made; an older title may be out of date")
    state: State = Field(description="Only a title that is out can be played")
    out_at: str = Field(description="From when it can be played")
    leaves_at: str | None = Field(description="From when it can no longer be played")
    place: PlaceView | None = Field(description="Where the user stopped; null when never watched")


class WholeTitle(TitleView):
    chapters: list[Chapter]


class Titles(BaseModel):
    titles: list[TitleView]
    more: bool = Field(description="True when there is a next page")


class Captions(BaseModel):
    captions: list[Caption]


class Hit(BaseModel):
    title: TitleView
    found_in: list[Literal["title", "description", "captions"]]
    moments: list[Caption] = Field(description="Every caption that holds all the words")


class Hits(BaseModel):
    hits: list[Hit]
    more: bool = Field(description="True when there is a next page")


class SeriesView(BaseModel):
    id: str
    name: str
    parts: list[TitleView]


class AllSeries(BaseModel):
    series: list[SeriesView]


class Entry(BaseModel):
    title: TitleView
    start_at: int = Field(description="The second to go on from")
    reason: Literal["stopped", "next_part"] = Field(
        description="stopped: in the middle of it; next_part: the part before was watched"
    )


class Entries(BaseModel):
    entries: list[Entry]


class Link(BaseModel):
    title: str = Field(description="The title's name")
    media_url: str = Field(description="Opens and plays the film or sound; give it on unchanged")
    captions_url: str = Field(description="The captions as a WebVTT file, for players that take it")
    works_for_seconds: int = Field(description="How long both addresses work from now")


class Problem(BaseModel):
    code: str
    message: str
    details: dict[str, object]


class Error(BaseModel):
    error: Problem
