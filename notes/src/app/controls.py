"""The test controls, on their own port: reset, time, changes, and what happens from outside."""

from typing import Annotated, Literal

from fastapi import Depends, FastAPI
from pydantic import Field

from app import views
from app.actions import Action, Data, Delete, play
from app.api import guarded, only
from app.book import Book
from app.shapes import Given
from app.store import Store, forward
from app.times import moment, shown


class Time(Given):
    now: str


class Key(Given):
    name: Literal["revoke_key", "bring_back_key"]


Happening = Annotated[Action | Key, Field(discriminator="name")]


def controls(store: Store) -> FastAPI:
    app = FastAPI(
        title="Notes test controls",
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
        redirect_slashes=False,
        dependencies=[Depends(only())],
    )
    guarded(app)

    @app.get("/health")
    def health() -> object:
        return {"now": store.read(lambda book: shown(book.now))}

    @app.post("/reset")
    def reset(data: Data | None = None) -> object:
        store.reset(data)
        return health()

    @app.put("/time")
    def move_time(time: Time) -> object:
        store.write(lambda book: forward(book, moment(time.now)))
        return health()

    @app.get("/changes")
    def changes() -> object:
        return {"changes": store.changes()}

    @app.post("/happen")
    def happen(one: Happening) -> object:
        if isinstance(one, Key):
            store.revoke(one.name == "revoke_key")
            return {"done": one.name}

        def act(book: Book) -> object:
            page = play(book, one)
            if isinstance(one, Delete):
                return {"deleted": [views.gone(book, each) for each in (page, *book.below(page))]}
            return views.whole(book, page)

        return store.write(act)

    return app
