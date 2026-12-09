"""What the API takes and gives back. A field that is not here is refused, never ignored."""

import json
from typing import Annotated

from pydantic import BaseModel, ConfigDict, Field, model_validator

from app.book import Edit

RequestId = Annotated[
    str | None,
    Field(
        min_length=1,
        max_length=100,
        description="Any text of yours; the same request sent again with it changes nothing more",
    ),
]
Based = Annotated[
    int, Field(description="The page's newest version, as you read it; an older one is refused")
]
Parent = Annotated[
    str | None, Field(description="The id of the page to put it under; null for the top")
]
Position = Annotated[
    int | None, Field(description="Its place among the pages there, from 1; last when left out")
]
Title = Annotated[str, Field(description="One line of 1 to 200 characters")]
Text = Annotated[
    str, Field(description="Markdown, 20,000 characters at most; [[pg_12]] links to a page")
]


class Given(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)

    @model_validator(mode="before")
    @classmethod
    def real_characters(cls, given: object) -> object:
        """JSON can carry half a character, such as \\ud800, which nothing can keep or send."""
        try:
            json.dumps(given, ensure_ascii=False).encode()
        except UnicodeEncodeError as error:
            message = "a text holds half a character; send whole ones"
            raise ValueError(message) from error
        return given


class Place(Given):
    parent_id: Parent
    position: Position = None


class Replace(Given):
    old: str = Field(min_length=1, description="Text that stands in the page exactly once")
    new: str = Field(description="What to put in its place; may be empty")


class Parts(Given):
    """What to change in a page: the title, the text in one of three ways, or both."""

    title: Title | None = None
    text: Text | None = Field(default=None, description="The whole new text")
    append: Annotated[str, Field(min_length=1)] | None = Field(
        default=None, description="Text to add at the end, on a new line"
    )
    replace: Replace | None = Field(default=None, description="One piece of the text to replace")

    @model_validator(mode="after")
    def one_way(self) -> "Parts":
        ways = [one for one in (self.text, self.append, self.replace) if one is not None]
        if len(ways) > 1:
            message = "give only one of text, append and replace"
            raise ValueError(message)
        if not ways and self.title is None:
            message = "give title, text, append or replace"
            raise ValueError(message)
        return self

    def edit(self) -> Edit:
        piece = None if self.replace is None else (self.replace.old, self.replace.new)
        return Edit(self.title, self.text, self.append, piece)


class NewPage(Given):
    title: Title
    text: Text | None = None
    parent_id: Parent = None
    position: Position = None


class AskedPage(NewPage):
    request_id: RequestId = None


class AskedChange(Parts):
    version: Based
    request_id: RequestId = None


class AskedMove(Place):
    request_id: RequestId = None


class AskedRestore(Given):
    request_id: RequestId = None


class AskedVersion(Given):
    version: Based
    request_id: RequestId = None


class Ref(BaseModel):
    id: str
    title: str


class Brief(Ref):
    path: list[str] = Field(description="The titles above it, from the top down")


class Link(Brief):
    deleted: bool


class Line(Brief):
    parent_id: str | None
    position: int
    edited_at: str = Field(description="When its newest version was saved, in UTC")


class Page(Line):
    text: str
    version: int = Field(description="The number of its newest version; an edit has to give it")
    subpages: list[Ref]
    links: list[Link] = Field(description="The pages its text links to, as they are now")
    backlinks: list[Brief] = Field(description="The pages whose text links to it")
    created_at: str
    deleted_at: str | None
    deleted_with: str | None = Field(description="The page whose deletion took this one")


class Pages(BaseModel):
    pages: list[Line]
    page: int
    more: bool


class Hit(Line):
    line: str | None = Field(description="The first line of its text that holds one of the words")


class Hits(BaseModel):
    pages: list[Hit]
    page: int
    more: bool


class Gone(Brief):
    deleted_at: str
    deleted_with: str = Field(description="The page whose deletion took this one")


class GonePages(BaseModel):
    pages: list[Gone]
    page: int
    more: bool


class Deleted(BaseModel):
    deleted: list[Gone]


class Saved(BaseModel):
    page_id: str
    number: int
    title: str
    saved_at: str
    restored_from: int | None = Field(description="The version it was restored from")


class Version(Saved):
    text: str


class Versions(BaseModel):
    versions: list[Saved]
    page: int
    more: bool


class Problem(BaseModel):
    code: str
    message: str
    details: dict[str, object]


class Error(BaseModel):
    error: Problem
