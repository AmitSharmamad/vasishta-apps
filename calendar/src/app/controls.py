"""The test controls, on their own port: reset, time, changes, and what happens from outside."""

from typing import Annotated, Literal

from fastapi import Body, FastAPI
from pydantic import Field

from app.api import guarded
from app.errors import Refused
from app.shapes import Answer, Data, Given, Local, Title, Zone
from app.signin import SignIn
from app.store import Store
from app.times import moment, shown
from app.webhooks import Sender


class Time(Given):
    now: str


class Answered(Given):
    name: Literal["answer"]
    event: str
    person: str
    reply: Answer


class Move(Given):
    name: Literal["move"]
    event: str
    start: Local
    end: Local


class BookRoom(Given):
    name: Literal["book_room"]
    person: str
    room: str
    title: Title
    start: Local
    end: Local
    time_zone: Zone


class Hold(Given):
    """Holds deliveries; `release` sends the held ones, those named first and in that order."""

    name: Literal["webhook_delay"]
    release: list[str] | None = None


class Plain(Given):
    name: Literal["webhook_repeat", "webhook_false", "expire_tokens", "revoke_sign_in"]


Happening = Annotated[Answered | Move | BookRoom | Hold | Plain, Field(discriminator="name")]


class World:
    """People other than the user, acting by the same rules, and the webhooks that tell of it."""

    def __init__(self, store: Store, signin: SignIn, sender: Sender) -> None:
        self.store = store
        self.signin = signin
        self.sender = sender

    def other(self, person: str) -> None:
        if person == self.store.book.user:
            raise Refused("malformed", "this is for other people; the user acts through the API")
        if person not in self.store.book.people:
            raise Refused("unknown_person", f"'{person}' is not in the calendar's people")

    def answer(self, one: Answered) -> object:
        self.other(one.person)
        seen = self.store.write(lambda book: book.reply(one.person, one.event, one.reply))
        if seen["organiser"] == self.store.book.user:
            told = {**seen, "answered_by": one.person, "reply": one.reply}
            self.sender.tell(list(self.store.webhooks.values()), "invitation.answered", told)
        return seen

    def move(self, one: Move) -> object:
        event, key = self.store.book.stored(one.event)
        self.other(event["organiser"])
        given = {"start": one.start, "end": one.end}
        before = self.store.book.view(event, key)
        seen = self.store.write(lambda book: book.change(event["organiser"], one.event, given))
        moved = any(seen[name] != before[name] for name in given)
        if moved and any(person["email"] == self.store.book.user for person in seen["people"]):
            self.sender.tell(list(self.store.webhooks.values()), "event.moved", seen)
        return seen

    def book_room(self, one: BookRoom) -> object:
        self.other(one.person)
        given = one.model_dump(exclude={"name", "person"})
        return self.store.write(lambda book: book.create(one.person, given))

    def delay(self, one: Hold) -> object:
        if one.release is None:
            self.sender.hold()
        else:
            self.sender.release(one.release)
        return {"held": list(self.sender.held)}

    def plain(self, one: Plain) -> object:
        acts = {
            "webhook_repeat": self.sender.repeat,
            "webhook_false": self.sender.false,
            "expire_tokens": self.signin.expire,
            "revoke_sign_in": self.signin.revoke,
        }
        acts[one.name]()
        return {"done": one.name}

    def happen(self, one: Answered | Move | BookRoom | Hold | Plain) -> object:
        if isinstance(one, Answered):
            return self.answer(one)
        if isinstance(one, Move):
            return self.move(one)
        if isinstance(one, BookRoom):
            return self.book_room(one)
        if isinstance(one, Hold):
            return self.delay(one)
        return self.plain(one)


def controls(store: Store, signin: SignIn, sender: Sender) -> FastAPI:
    app = FastAPI(
        title="Calendar test controls",
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
        redirect_slashes=False,
    )
    guarded(app)
    world = World(store, signin, sender)

    @app.get("/health")
    def health() -> object:
        return {"now": shown(store.book.now)}

    @app.post("/reset")
    def reset(data: Annotated[Data | None, Body()] = None) -> object:
        store.reset(None if data is None else data.model_dump(exclude_unset=True))
        sender.clear()
        return health()

    @app.put("/time")
    def forward(time: Time) -> object:
        store.forward(moment(time.now, "now"))
        return health()

    @app.get("/changes")
    def changes() -> object:
        return {"changes": store.changes()}

    @app.get("/deliveries")
    def deliveries() -> object:
        return {"deliveries": sender.log, "held": list(sender.held)}

    @app.post("/happen")
    def happen(one: Happening) -> object:
        return world.happen(one)

    return app
