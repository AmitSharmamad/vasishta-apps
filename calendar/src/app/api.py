"""The API the agent calls, and the sign-in in front of it."""

from collections.abc import Awaitable, Callable
from datetime import UTC
from email.utils import format_datetime
from typing import Annotated, Any
from urllib.parse import SplitResult, parse_qsl, unquote_to_bytes, urlencode, urlsplit

from fastapi import Depends, FastAPI, Form, Query, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, RedirectResponse, Response
from fastapi.routing import APIRoute
from fastapi.security import OAuth2AuthorizationCodeBearer
from starlette.exceptions import HTTPException

from app import shapes
from app.errors import Refused
from app.signin import Denied, SignIn
from app.store import Store
from app.webhooks import Sender

DESCRIPTION = (
    "One user's calendar: events that happen once or repeat, invitations, rooms and free times. "
    "An id like ev_12 is an event or a whole series; ev_12_20270325T090000Z is one repeat of it, "
    "and a call on it touches that repeat alone."
)
#: The addresses that need no token.
OPEN = ("/openapi.json", "/oauth/authorize", "/oauth/token")
UNREADABLE = "the body is not readable JSON; send one JSON object in UTF-8"
REFUSALS: dict[int | str, dict[str, Any]] = {
    code: {"model": shapes.Error} for code in (400, 401, 403, 404, 409, 422)
}


def refused(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, Refused)
    return JSONResponse(error.body(), error.status)


def malformed(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, RequestValidationError)
    if request.scope["path"].startswith("/oauth/"):
        return JSONResponse({"error": "invalid_request"}, 400)
    if any(one["type"] == "json_invalid" for one in error.errors()):
        return refused(request, Refused("malformed", UNREADABLE))
    faults = [
        f"{'.'.join(str(part) for part in one['loc'][1:]) or 'body'}: {one['msg']}"
        for one in error.errors()
    ]
    return refused(request, Refused("malformed", "; ".join(faults)))


def missing(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, HTTPException)
    if error.status_code != 404 and request.scope["path"].startswith("/oauth/"):
        return JSONResponse({"error": "invalid_request"}, error.status_code)
    if error.status_code == 405:
        return JSONResponse(Refused("malformed", "this path has no such method").body(), 405)
    if error.status_code == 400:
        return refused(request, Refused("malformed", UNREADABLE))
    return refused(request, Refused("not_found", "there is no such path"))


async def known(request: Request) -> None:
    """Nothing in the address or the body that the operation does not take (36)."""
    route = request.scope["route"]
    assert isinstance(route, APIRoute)
    names = {one.alias for one in route.dependant.query_params}
    given = [name for name, _ in request.query_params.multi_items()]
    for name in given:
        if name not in names or given.count(name) > 1:
            message = f"'{name}' is given twice" if name in names else f"there is no field '{name}'"
            raise Refused("malformed", message)
    for sent in (unquote_to_bytes(request.scope["query_string"]), await request.body()):
        try:
            sent.decode()
        except UnicodeDecodeError as error:
            raise Refused("malformed", "write the address and the body in UTF-8") from error
    # JSON in UTF-8 holds no zero byte; in UTF-16 or UTF-32 it does, and would be read too.
    if b"\0" in await request.body():
        raise Refused("malformed", "write the address and the body in UTF-8")
    if route.body_field is None and await request.body() not in (b"", b"{}"):
        raise Refused("malformed", "this call takes no body")
    kind = request.headers.get("content-type", "").partition(";")[0].strip().lower()
    if route.body_field is not None and kind and not kind.endswith("json"):
        raise Refused("malformed", "send the body as JSON, with Content-Type: application/json")


def back(address: str) -> SplitResult:
    """The address the browser goes back to, which must be a whole one."""
    try:
        page = urlsplit(address)
    except ValueError as error:
        raise Denied("invalid_request") from error
    if not page.scheme:
        raise Denied("invalid_request")
    return page


def guarded(app: FastAPI) -> None:
    app.add_exception_handler(Refused, refused)
    app.add_exception_handler(RequestValidationError, malformed)
    app.add_exception_handler(HTTPException, missing)


def api(store: Store, signin: SignIn, sender: Sender, address: str) -> FastAPI:
    scheme = OAuth2AuthorizationCodeBearer(
        authorizationUrl=f"{address}/oauth/authorize",
        tokenUrl=f"{address}/oauth/token",
        refreshUrl=f"{address}/oauth/token",
        scopes={"calendar": "Read and change the calendar"},
        scheme_name="oauth",
        auto_error=False,
    )

    app = FastAPI(
        title="Calendar",
        version="1.0.0",
        description=DESCRIPTION,
        servers=[{"url": address}],
        docs_url=None,
        redoc_url=None,
        redirect_slashes=False,
    )
    guarded(app)
    inside: dict[str, Any] = {
        "dependencies": [Depends(scheme), Depends(known)],
        "responses": REFUSALS,
    }

    @app.middleware("http")
    async def signed(request: Request, call: Callable[[Request], Awaitable[Response]]) -> Response:
        """The sign-in comes first, before the body is even read."""
        if request.scope["path"] in OPEN or signin.valid(request.headers.get("authorization")):
            return await call(request)
        message = "sign in again: the token is missing, wrong or expired"
        return refused(request, Refused("not_signed_in", message))

    @app.middleware("http")
    async def dated(request: Request, call: Callable[[Request], Awaitable[Response]]) -> Response:
        """The answer's Date is the app's own time, so that no real date contradicts the data."""
        answer = await call(request)
        answer.headers["Date"] = format_datetime(
            store.read(lambda book: book.now).astimezone(UTC), usegmt=True
        )
        return answer

    @app.get("/events", response_model=shapes.Events, **inside)
    def list_events(
        from_: Annotated[
            str, Query(alias="from", description="With an offset: 2027-03-25T00:00:00+01:00")
        ],
        to: Annotated[str, Query(description="With an offset; 92 days after from at most")],
        q: Annotated[
            str | None, Query(description="Text as it stands in the title or notes")
        ] = None,
        page: Annotated[int, Query(ge=1)] = 1,
    ) -> object:
        """List the user's events in a range, earliest first, each repeat on its own line.

        Cancelled events are left out. Ask for the next page while `more` is true.
        """
        return store.read(lambda book: book.listed(from_, to, q, page))

    @app.get("/events/{event_id}", response_model=shapes.Event, **inside)
    def get_event(event_id: str) -> object:
        """Read one event, one repeat of an event, or a whole series, by its id."""
        return store.read(lambda book: book.get(event_id))

    @app.post("/events", response_model=shapes.Event, status_code=201, **inside)
    def create_event(new: shapes.NewEvent) -> object:
        """Create an event, once or repeating, invite people and book a room.

        If the room is taken for any repeat, nothing is created and the taken times come back.
        """
        given = new.model_dump(exclude={"request_id"})
        return store.write(lambda book: book.create(book.user, given, new.request_id))

    @app.patch("/events/{event_id}", response_model=shapes.ChangedEvent, **inside)
    def change_event(event_id: str, change: shapes.EventChange) -> object:
        """Change or move an event you organise; only the fields given change.

        A repeat's id changes that repeat alone, the series' id all of them. A new time asks
        everyone for a new reply. A new time or repeat for a series undoes the changes and
        cancellations made on single repeats, and lists them under `dropped`.
        """
        given = change.model_dump(exclude_unset=True)
        return store.write(lambda book: book.change(book.user, event_id, given))

    @app.post("/events/{event_id}/cancel", response_model=shapes.Event, **inside)
    def cancel_event(event_id: str) -> object:
        """Cancel an event you organise: one repeat by its own id, or the series by its id."""
        return store.write(lambda book: book.cancel(book.user, event_id))

    @app.post("/events/{event_id}/reply", response_model=shapes.Event, **inside)
    def reply_to_event(event_id: str, new: shapes.NewReply) -> object:
        """Answer an invitation with yes, no or maybe, for one repeat or the whole series."""
        return store.write(lambda book: book.reply(book.user, event_id, new.reply))

    @app.get("/people", response_model=shapes.People, **inside)
    def find_people(
        q: Annotated[str | None, Query(description="Part of a name or an email")] = None,
    ) -> object:
        """Find people who can be invited: their email, time zone and working hours."""
        return {"people": store.read(lambda book: book.find_people(q))}

    @app.get("/rooms", response_model=shapes.Rooms, **inside)
    def list_rooms() -> object:
        """List the rooms that can be booked, with their seats."""
        return {"rooms": store.read(lambda book: list(book.rooms.values()))}

    @app.post("/free-times", response_model=shapes.Free, **inside)
    def find_free_times(asked: shapes.FreeTimes) -> object:
        """Find times when you and everyone named are free and within each one's working hours.

        Nothing is booked. An unanswered invitation counts as busy. Each time lists the rooms
        that are free and large enough. At most 50 times come back, earliest first; when `more`
        is true, search again with a later `from`.
        """
        return store.read(lambda book: book.free(asked.model_dump(by_alias=True)))

    @app.post("/webhooks", response_model=shapes.Webhook, status_code=201, **inside)
    def create_webhook(new: shapes.NewWebhook) -> object:
        """Be told when an invitation is answered or an event you are invited to is moved.

        Each delivery is a JSON body with `id`, `type` and `event`; for an answer, `event` also
        holds `answered_by` and `reply`. Your own calls send nothing.
        """

        def add(_: object) -> dict[str, Any]:
            number = max((int(one.split("_")[1]) for one in store.webhooks), default=0) + 1
            hook = {"id": f"wh_{number}", **new.model_dump()}
            store.webhooks[hook["id"]] = hook
            return hook

        return store.write(add)

    @app.delete("/webhooks/{webhook_id}", status_code=204, **inside)
    def delete_webhook(webhook_id: str) -> Response:
        """Stop sending events to an address."""

        def take(_: object) -> None:
            if store.webhooks.pop(webhook_id, None) is None:
                raise Refused("not_found", f"there is no webhook '{webhook_id}'")

        store.write(take)
        sender.stop(webhook_id)
        return Response(status_code=204)

    @app.get("/oauth/authorize", include_in_schema=False)
    def authorize(
        client_id: str,
        redirect_uri: str,
        code_challenge: str = "",
        code_challenge_method: str = "",
        response_type: str = "code",
        state: str | None = None,
    ) -> Response:
        try:
            if response_type != "code":
                raise Denied("unsupported_response_type")
            page = back(redirect_uri)
            code = signin.authorize(client_id, redirect_uri, code_challenge, code_challenge_method)
        except Denied as denied:
            return JSONResponse({"error": str(denied)}, 400)
        given = [] if state is None else [("state", state)]
        query = urlencode([*parse_qsl(page.query, keep_blank_values=True), ("code", code), *given])
        return RedirectResponse(page._replace(query=query).geturl(), 302)

    @app.post("/oauth/token", include_in_schema=False)
    def token(
        grant_type: Annotated[str, Form()],
        client_id: Annotated[str, Form()],
        client_secret: Annotated[str, Form()],
        code: Annotated[str, Form()] = "",
        redirect_uri: Annotated[str, Form()] = "",
        code_verifier: Annotated[str, Form()] = "",
        refresh_token: Annotated[str, Form()] = "",
    ) -> JSONResponse:
        try:
            signin.client(client_id, client_secret)
            if grant_type == "authorization_code":
                return JSONResponse(signin.exchange(code, redirect_uri, code_verifier))
            if grant_type == "refresh_token":
                return JSONResponse(signin.renew(refresh_token))
            raise Denied("unsupported_grant_type")
        except Denied as denied:
            status = 401 if str(denied) == "invalid_client" else 400
            return JSONResponse({"error": str(denied)}, status)

    return app
