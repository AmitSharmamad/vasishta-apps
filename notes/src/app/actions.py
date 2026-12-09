"""What the user does on another device: by the same rules, always on the newest version.

The starting data is a list of these too, each with its time.
"""

from typing import Annotated, Literal

from pydantic import Field

from app.book import Book
from app.pages import Page
from app.shapes import Given, NewPage, Parts, Place


class Create(NewPage):
    name: Literal["create_page"]


class Change(Parts):
    name: Literal["change_page"]
    page: str


class Move(Place):
    name: Literal["move_page"]
    page: str


class Delete(Given):
    name: Literal["delete_page"]
    page: str


class Restore(Given):
    name: Literal["restore_page"]
    page: str


Action = Create | Change | Move | Delete | Restore


class Past(Given):
    at: str
    do: Annotated[Action, Field(discriminator="name")]


class Data(Given):
    now: str
    history: list[Past]


def play(book: Book, one: Action) -> Page:
    """The page the action was about, as it is after it."""
    if isinstance(one, Create):
        return book.create(one.title, one.text or "", one.parent_id, one.position)
    if isinstance(one, Change):
        return book.change(one.page, one.edit())
    if isinstance(one, Move):
        return book.move(one.page, one.parent_id, one.position)
    if isinstance(one, Restore):
        return book.restore(one.page)
    return book.delete(one.page)[0]
