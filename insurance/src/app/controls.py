"""The test controls, on their own port: reset, time, changes, and what happens from outside."""

from typing import Annotated, Literal

from fastapi import Body, Depends, FastAPI
from pydantic import Field

from app.api import guarded, json_body, no_body, no_query
from app.data import Data
from app.days import moment, shown
from app.records import Given
from app.shapes import NewDocument, Text
from app.store import Store


class Time(Given):
    now: str


class SendDocument(NewDocument):
    name: Literal["send_document"]
    claim: str
    sender: Text


class RejectDocument(Given):
    name: Literal["reject_document"]
    document: str
    problem: Text


class Pay(Given):
    name: Literal["pay"]
    claim: str


class Hold(Given):
    """Holds deliveries; `release` sends the held ones, those named first and in that order."""

    name: Literal["webhook_delay"]
    release: list[str] | None = None


class Plain(Given):
    name: Literal["webhook_repeat", "webhook_false"]


Happening = Annotated[
    SendDocument | RejectDocument | Pay | Hold | Plain, Field(discriminator="name")
]


def happened(store: Store, one: Happening) -> object:
    """The insurer or somebody else acts, by the same rules as the user."""
    match one:
        case SendDocument():
            return store.write(
                lambda book: book.claim_view(book.add_document(one.claim, one, one.sender))
            )
        case RejectDocument():
            return store.write(
                lambda book: book.claim_view(book.reject_document(one.document, one.problem))
            )
        case Pay():
            return store.write(lambda book: book.claim_view(book.pay(one.claim)))
        case Hold():
            return store.hold(one.release)
        case Plain(name="webhook_repeat"):
            store.sender.repeat()
        case Plain():
            store.sender.false()
    return {"done": one.name}


def controls(store: Store) -> FastAPI:
    app = FastAPI(
        title="Insurance test controls",
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
        redirect_slashes=False,
    )
    guarded(app)
    query = Depends(no_query)
    given, body = [query, Depends(json_body)], [query, Depends(no_body)]

    @app.get("/health", dependencies=body)
    def health() -> object:
        return {"now": store.read(lambda book: shown(book.now))}

    @app.post("/reset", dependencies=given)
    def reset(data: Annotated[Data | None, Body()] = None) -> object:
        store.reset(data)
        return health()

    @app.put("/time", dependencies=given)
    def forward(time: Time) -> object:
        store.forward(moment(time.now))
        return health()

    @app.get("/changes", dependencies=body)
    def changes() -> object:
        return {"changes": store.changes()}

    @app.get("/deliveries", dependencies=body)
    def deliveries() -> object:
        return store.deliveries()

    @app.post("/happen", dependencies=given)
    def happen(one: Happening) -> object:
        return happened(store, one)

    return app
