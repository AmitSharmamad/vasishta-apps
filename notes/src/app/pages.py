"""What is kept: pages, their versions, and the requests already done. A record never changes."""

from dataclasses import dataclass
from datetime import datetime
from typing import Any

Record = dict[str, Any]


@dataclass(frozen=True)
class Page:
    """`deleted_with` is the page whose deletion took this one."""

    id: str
    title: str
    text: str
    links: tuple[str, ...]
    parent_id: str | None
    position: int
    version: int
    created_at: datetime
    edited_at: datetime
    deleted_at: datetime | None = None
    deleted_with: str | None = None

    @property
    def order(self) -> tuple[int, ...]:
        return (number(self.id),)


@dataclass(frozen=True)
class Version:
    """The whole title and text of a page as they were saved once."""

    id: str
    page_id: str
    number: int
    title: str
    text: str
    saved_at: datetime
    restored_from: int | None

    @property
    def order(self) -> tuple[int, ...]:
        return (number(self.page_id), self.number)


@dataclass(frozen=True)
class Sent:
    """A request that was done: which call it was, its body and the page it made or changed."""

    id: str
    call: str
    body: Record
    page_id: str


def number(page_id: str) -> int:
    return int(page_id.removeprefix("pg_"))


def version_id(page_id: str, count: int | str) -> str:
    return f"{page_id}_v{count}"
