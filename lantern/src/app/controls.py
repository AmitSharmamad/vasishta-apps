"""The test controls, on their own port: reset, time, changes, and what happens from outside."""

from typing import Annotated, Literal

from fastapi import Body, Depends, FastAPI

from app.requests import guarded, known
from app.shapes import Data, Given, Moment
from app.signin import SignIn
from app.store import Store
from app.times import shown


class Time(Given):
    now: Moment


class Dated(Given):
    name: Literal["come_out", "take_away"]
    title: str


class Watch(Given):
    name: Literal["watch"]
    title: str
    at: int


class Signed(Given):
    name: Literal["expire_tokens", "revoke_sign_in"]


Happening = Annotated[Dated | Watch | Signed, Body(discriminator="name")]


def controls(store: Store, signin: SignIn) -> FastAPI:
    app = FastAPI(
        title="Lantern test controls",
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
        redirect_slashes=False,
        dependencies=[Depends(known)],
    )
    guarded(app)

    @app.get("/health")
    def health() -> object:
        return {"now": shown(store.now())}

    @app.post("/reset")
    def reset(data: Annotated[Data | None, Body()] = None) -> object:
        store.reset(data)
        return health()

    @app.put("/time")
    def forward(time: Time) -> object:
        store.write(lambda book: book.forward(time.now))
        return health()

    @app.get("/changes")
    def changes() -> object:
        return {"changes": store.changes()}

    @app.post("/happen")
    def happen(one: Happening) -> object:
        if isinstance(one, Watch):
            return store.write(lambda book: book.watch(one.title, one.at))
        if isinstance(one, Signed):
            if one.name == "expire_tokens":
                signin.expire()
            else:
                signin.revoke()
            return {"done": one.name}
        if one.name == "come_out":
            return store.write(lambda book: book.come_out(one.title))
        return store.write(lambda book: book.take_away(one.title))

    return app
