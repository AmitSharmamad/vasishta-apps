"""The API the agent calls, the sign-in in front of it, and the files that its links open."""

import logging
from datetime import UTC
from email.utils import format_datetime
from typing import Annotated, Any
from urllib.parse import SplitResult, parse_qsl, urlencode, urlsplit

from fastapi import Depends, FastAPI, Form, Query, Request
from fastapi.responses import JSONResponse, RedirectResponse, Response
from fastapi.security import OAuth2AuthorizationCodeBearer
from starlette.datastructures import MutableHeaders
from starlette.types import ASGIApp, Message, Receive, Scope, Send

from app import shapes
from app.captions import webvtt
from app.errors import Refused
from app.links import LINK_S, Links
from app.media import NOT_KEPT, File, sent
from app.requests import Page, Whole, failed, guarded, known
from app.signin import Denied, SignIn
from app.store import Store

DESCRIPTION = (
    "One user's library of films and talks: what there is, what is said in it and when, where the "
    "user stopped, and links that play. Every moment is a whole number of seconds from the start "
    "of a title. A title that is coming or has left is shown but can't be played. To let the user "
    "watch something, get its link and give it to them."
)
#: The addresses that need no token; a link to a file has its own signature.
OPEN = ("/openapi.json", "/oauth/authorize", "/oauth/token")
MEDIA = "/media/"


def refusals(*codes: int) -> dict[int | str, dict[str, Any]]:
    """`default` also keeps FastAPI from adding an error form of its own."""
    named: dict[int | str, dict[str, Any]] = {
        code: {"model": shapes.Error} for code in (400, 401, *codes)
    }
    return {**named, "default": {"model": shapes.Error, "description": "Any other error"}}


def back(address: str) -> SplitResult:
    """The address the browser goes back to, which must be a whole one."""
    try:
        page = urlsplit(address)
    except ValueError as error:
        raise Denied("invalid_request") from error
    if not page.scheme:
        raise Denied("invalid_request")
    return page


class Guard:
    """The sign-in comes first, before the body is even read."""

    def __init__(self, app: ASGIApp, store: Store, signin: SignIn) -> None:
        self.app = app
        self.store = store
        self.signin = signin

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        started = False

        async def dated(message: Message) -> None:
            """The answer's Date is the app's own time, so no real date contradicts the data."""
            nonlocal started
            if message["type"] == "http.response.start":
                started = True
                now = format_datetime(self.store.now().astimezone(UTC), usegmt=True)
                MutableHeaders(scope=message)["Date"] = now
            await send(message)

        if scope["type"] == "http" and not self.passes(Request(scope)):
            message = "sign in again: the token is missing, wrong or expired"
            error = Refused("not_signed_in", message)
            await JSONResponse(error.body(), error.status)(scope, receive, dated)
        elif scope["type"] == "http":
            try:
                await self.app(scope, receive, dated)
            except Exception as error:
                # Answered here rather than by the server around it, so that it is dated too.
                if started:
                    raise
                logging.getLogger(__name__).exception("the app failed")
                await failed(Request(scope), error)(scope, receive, dated)
        else:
            await self.app(scope, receive, dated)

    def passes(self, request: Request) -> bool:
        path = request.scope["path"]
        unguarded = path in OPEN or path.startswith(MEDIA)
        return unguarded or self.signin.valid(request.headers.get("authorization"))


def api(store: Store, signin: SignIn, links: Links, files: dict[str, File]) -> FastAPI:
    app = FastAPI(
        title="Lantern",
        version="1.0.0",
        description=DESCRIPTION,
        servers=[{"url": links.address}],
        docs_url=None,
        redoc_url=None,
        redirect_slashes=False,
    )
    app.add_middleware(Guard, store=store, signin=signin)
    guarded(app)
    library(app, store, links)
    media(app, store, links, files)
    oauth(app, signin)
    return app


def library(app: FastAPI, store: Store, links: Links) -> None:
    scheme = OAuth2AuthorizationCodeBearer(
        authorizationUrl=f"{links.address}/oauth/authorize",
        tokenUrl=f"{links.address}/oauth/token",
        refreshUrl=f"{links.address}/oauth/token",
        scopes={"lantern": "Read the library and make links"},
        scheme_name="oauth",
        auto_error=False,
    )
    inside: dict[str, Any] = {"dependencies": [Depends(scheme), Depends(known)]}

    @app.get(
        "/titles",
        summary="List titles",
        response_model=shapes.Titles,
        responses=refusals(422),
        **inside,
    )
    def list_titles(
        channel: Annotated[str | None, Query(description="The channel's whole name")] = None,
        series: Annotated[str | None, Query(description="A series' id, like se_1")] = None,
        kind: Annotated[shapes.Kind | None, Query(description="sound has no picture")] = None,
        min_seconds: Annotated[Whole | None, Query(description="This long or longer")] = None,
        max_seconds: Annotated[Whole | None, Query(description="This long or shorter")] = None,
        state: Annotated[
            shapes.State | None,
            Query(description="coming: not out yet; out: can be played; left: no longer there"),
        ] = None,
        page: Page = 1,
    ) -> object:
        """List the titles, the latest out first, 10 to a page.

        Every filter given must fit: `channel` is a channel's whole name, `series` a series' id,
        `kind` is film or sound, `min_seconds` and `max_seconds` limit the length, and `state` is
        coming, out or left. Without `state` all three come. Ask for the next `page` while `more`
        is true.
        """
        asked = {
            "channel": channel,
            "series": series,
            "kind": kind,
            "min_seconds": min_seconds,
            "max_seconds": max_seconds,
            "state": state,
        }
        return store.read(lambda book: book.listed(asked, page))

    @app.get(
        "/titles/{title_id}",
        summary="Read one title with its chapters",
        response_model=shapes.WholeTitle,
        responses=refusals(404),
        **inside,
    )
    def get_title(title_id: str) -> object:
        """Read one title by its id, like ti_12, with its chapters and where the user stopped.

        `out_at` says when a coming title can be played, and `leaves_at` until when one can.
        """
        return store.read(lambda book: book.whole(title_id))

    @app.get(
        "/titles/{title_id}/captions",
        summary="Read what is said in a title, and when",
        response_model=shapes.Captions,
        responses=refusals(404, 409, 410, 422),
        **inside,
    )
    def get_captions(
        title_id: str,
        from_: Annotated[
            Whole, Query(alias="from", description="Seconds from the start of the title")
        ] = 0,
        to: Annotated[
            Whole | None, Query(description="Seconds from the start; the end when left out")
        ] = None,
    ) -> object:
        """Read what is said in a title, word for word, with the second each caption starts.

        Give `from` and `to`, in seconds, for a part of it, such as one chapter; without them all
        captions come. Only a title that is out shows its captions.
        """
        return store.read(lambda book: book.captions(title_id, from_, to))

    @app.get(
        "/titles/{title_id}/link",
        summary="Get a link that plays a title, from any moment",
        response_model=shapes.Link,
        responses=refusals(404, 409, 410, 422),
        **inside,
    )
    def get_link(
        title_id: str,
        at: Annotated[
            Whole | None, Query(description="The second to start from; the beginning if left out")
        ] = None,
    ) -> object:
        """Get a link that plays a title in the browser, from a moment when `at` is given.

        `at` is in seconds, such as the `start` of a chapter or of a caption that a search found.
        Give `media_url` to the user exactly as it is: it opens without signing in, for 24 hours.
        Only a title that is out gets a link. Making one changes nothing.
        """
        one, file = store.read(lambda book: book.file(title_id, at))
        return {
            "title": one.title,
            "media_url": links.make(file) + ("" if at is None else f"#t={at}"),
            "captions_url": links.make(f"{one.id}.vtt"),
            "works_for_seconds": LINK_S,
        }

    @app.get(
        "/search",
        summary="Search titles and what is said in them",
        response_model=shapes.Hits,
        responses=refusals(422),
        **inside,
    )
    def search(
        q: Annotated[str, Query(min_length=1, max_length=200, description="One or more words")],
        page: Page = 1,
    ) -> object:
        """Find titles by words in their title or description, or by what is said in them and when.

        All words of `q` must stand together in the title, in the description or in one single
        caption. Only whole words count: radiator does not find radiators, so try other forms and
        fewer words. Capitals and accents do not matter. `moments` are the captions that hold the
        words; `start` is the second it is said. Hits in the title come first, then in the
        description, then in captions. 10 to a page; ask for the next `page` while `more` is true.
        """
        return store.read(lambda book: book.search(q, page))

    @app.get(
        "/series",
        summary="List every series with its parts in order",
        response_model=shapes.AllSeries,
        responses=refusals(),
        **inside,
    )
    def list_series() -> object:
        """List every series with all its parts in order, also those that are coming or have left.

        Each part says whether it is out and where the user stopped.
        """
        return store.read(lambda book: book.all_series())

    @app.get(
        "/continue",
        summary="List what the user can continue watching",
        response_model=shapes.Entries,
        responses=refusals(),
        **inside,
    )
    def continue_watching() -> object:
        """List what the user can go on with, the last watched first.

        `reason` is stopped for a title the user left in the middle, and next_part for the part
        that follows one watched to the end. A next part that is not out yet is shown too, with its
        day in `out_at`. `start_at` is the second to go on from.
        """
        return store.read(lambda book: book.going_on())


def media(app: FastAPI, store: Store, links: Links, files: dict[str, File]) -> None:
    @app.api_route(
        MEDIA + "{name}",
        methods=["GET", "HEAD"],
        include_in_schema=False,
        dependencies=[Depends(known)],
    )
    def play(request: Request, name: str, until: str = "", signature: str = "") -> Response:
        """A film, a sound or its captions, for whoever has the link (10)."""
        links.check(name, until, signature)
        title_id, _, ending = name.rpartition(".")
        one, file = store.read(lambda book: book.file(title_id, None))
        if ending == "vtt":
            return Response(webvtt(one.captions), headers=NOT_KEPT, media_type="text/vtt")
        if name != file:
            raise Refused("not_found", f"'{one.title}' has no such file; ask for a new link")
        return sent(request, files[one.file])

    @app.post(MEDIA + "{name}", include_in_schema=False, dependencies=[Depends(known)])
    def stopped(name: str, at: Whole, until: str = "", signature: str = "") -> Response:
        """A player that has the link says how far the user watched (31)."""
        links.check(name, until, signature)
        title_id = name.rpartition(".")[0]
        store.write(lambda book: book.watch(title_id, at))
        return Response(status_code=204)


def oauth(app: FastAPI, signin: SignIn) -> None:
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
