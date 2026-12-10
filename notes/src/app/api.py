"""The API the agent calls, and the key in front of it."""

import hmac
from collections.abc import Awaitable, Callable
from datetime import UTC
from email.utils import format_datetime
from typing import Annotated, Any
from urllib.parse import unquote_to_bytes

from fastapi import Depends, FastAPI, Query, Request
from fastapi.concurrency import run_in_threadpool
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, Response
from fastapi.routing import APIRoute
from fastapi.security import APIKeyQuery
from pydantic import AfterValidator, WithJsonSchema
from starlette.exceptions import HTTPException

from app import shapes, views
from app.book import Book
from app.errors import Refused
from app.pages import Page
from app.store import Store

DESCRIPTION = (
    "One user's notes: pages in Markdown with pages under them, links between pages, search, the "
    "history of every page, and deleted pages that can be restored. A page is named by its id, "
    "like pg_12, since titles may be the same. [[pg_12]] in a text links to that page."
)
KEY = "key"
SPEC = "/openapi.json"
JSON = "application/json"
LARGEST = 8_000_000
REFUSALS: dict[int | str, dict[str, Any]] = {
    code: {"model": shapes.Error} for code in (400, 401, 404, 409, 422)
}
NOTHING = shapes.AskedRestore()
PageNumber = Annotated[int, Query(ge=1, description="Which part of a long list, from 1")]


def refused(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, Refused)
    return JSONResponse(error.body(), error.status)


def malformed(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, RequestValidationError)
    return refused(request, Refused("malformed", "; ".join(fault(one) for one in error.errors())))


def fault(one: dict[str, Any]) -> str:
    """Where a request is wrong and how, without the words that only a programmer needs."""
    if one["type"] == "json_invalid":
        return "the body is not JSON"
    where = ".".join(str(part) for part in one["loc"][1:]) or "body"
    return f"{where}: {one['msg'].removeprefix('Value error, ')}"


def missing(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, HTTPException)
    if error.status_code == 405:
        return JSONResponse(Refused("malformed", "this path has no such method").body(), 405)
    if error.status_code == 400:
        return refused(request, Refused("malformed", "the body is not JSON"))
    return refused(request, Refused("not_found", "there is no such path"))


def failed(request: Request, error: Exception) -> JSONResponse:
    message = "the app failed; read the page to see whether it changed before you try again"
    return refused(request, Refused("failed", message))


def guarded(app: FastAPI) -> None:
    app.add_exception_handler(Refused, refused)
    app.add_exception_handler(RequestValidationError, malformed)
    app.add_exception_handler(HTTPException, missing)
    app.add_exception_handler(Exception, failed)


def only(*always: str) -> Callable[[Request], Awaitable[None]]:
    """Refuses a query value, a second one or a body that the operation does not take (46, 47)."""

    async def check(request: Request) -> None:
        route = request.scope["route"]
        assert isinstance(route, APIRoute)
        try:
            unquote_to_bytes(request.scope["query_string"]).decode()
        except UnicodeDecodeError as error:
            message = "the query is not in UTF-8; write é as %C3%A9"
            raise Refused("malformed", message) from error
        names = {*always, *(one.alias for one in route.dependant.query_params)}
        for name in request.query_params:
            if name not in names:
                there = f"there is {', '.join(sorted(names))}" if names else "there is none"
                raise Refused("malformed", f"{name}: there is no such query value; {there}")
            if len(request.query_params.getlist(name)) > 1:
                raise Refused("malformed", f"{name}: give it once")
        check_body(await request.body(), request.headers.get("content-type"), route)

    return check


def check_body(body: bytes, kind: str | None, route: APIRoute) -> None:
    if not body:
        return
    if route.body_field is None:
        raise Refused("malformed", "this call takes no body; send it without one")
    if kind is not None and kind.split(";")[0].strip().lower() != JSON:
        raise Refused("malformed", f"send the body as JSON, with the content type {JSON}")
    if len(body) > LARGEST:
        raise Refused("malformed", f"the body has {len(body)} bytes; {LARGEST} is the most")


def whole(text: str) -> str:
    """A whole number as it is written; whether a version has that number is for the book."""
    digits = text[1:] if text[:1] in ("+", "-") else text
    if not (digits.isascii() and digits.isdigit()):
        message = "give a version's number in plain digits, like 3"
        raise ValueError(message)
    return text


VersionNumber = Annotated[str, AfterValidator(whole), WithJsonSchema({"type": "integer"})]


def api(store: Store, key: str, address: str) -> FastAPI:
    scheme = APIKeyQuery(name=KEY, scheme_name="key", auto_error=False)
    app = FastAPI(
        title="Notes",
        version="1.0.0",
        description=DESCRIPTION,
        servers=[{"url": address}],
        openapi_url=SPEC,
        docs_url=None,
        redoc_url=None,
        # A redirect would repeat the key in its address.
        redirect_slashes=False,
    )
    guarded(app)
    inside: dict[str, Any] = {
        "dependencies": [Depends(scheme), Depends(only(KEY))],
        "responses": REFUSALS,
    }

    @app.middleware("http")
    async def signed(request: Request, go_on: Callable[[Request], Awaitable[Response]]) -> Response:
        """The key comes before all else, so that nothing can be learned without it."""
        given = request.query_params.get(KEY, "")
        right = hmac.compare_digest(given.encode(), key.encode())
        # Not request.url.path: that one can be changed by what the Host header says.
        if request.scope["path"] != SPEC and not (right and await run_in_threadpool(store.accepts)):
            message = "the key is missing, wrong or revoked; give a working one as ?key="
            return refused(request, Refused("not_signed_in", message))
        return await go_on(request)

    @app.middleware("http")
    async def dated(request: Request, go_on: Callable[[Request], Awaitable[Response]]) -> Response:
        """The answer's Date is the app's own time, so that no real date contradicts the data."""
        try:
            answer = await go_on(request)
        # Answered here rather than by the server around it, so that it is dated too.
        except Exception as error:
            answer = failed(request, error)
        now = await run_in_threadpool(store.read, lambda book: book.now)
        answer.headers["Date"] = format_datetime(now.astimezone(UTC), usegmt=True)
        return answer

    def write(act: Callable[[Book], Page]) -> object:
        return store.write(lambda book: views.whole(book, act(book)))

    def asked(
        call: str, given: shapes.Given, request_id: str | None, act: Callable[[Book], Page]
    ) -> object:
        """A change that is made once, however often the same request comes."""
        body = given.model_dump(exclude_none=True, exclude={"request_id"})
        return write(lambda book: book.once(request_id, call, body, lambda: act(book)))

    @app.get("/pages", response_model=shapes.Pages, **inside)
    def list_pages(
        under: Annotated[
            str | None, Query(description="A page's id: only what is under it")
        ] = None,
        page: PageNumber = 1,
    ) -> object:
        """List all pages in the order of the tree, or only those under one page, at any level.

        A page comes before its subpages. `path` holds the titles above it. `under` is a page's id.
        50 come at a time: ask for the next `page` while `more` is true. Texts are left out, and so
        are deleted pages.
        """
        return store.read(lambda book: views.tree(book, under, page))

    @app.get("/pages/{page_id}", response_model=shapes.Page, **inside)
    def get_page(page_id: str) -> object:
        """Read one page: its text, its version, its subpages, its links and its backlinks.

        In the text, [[pg_12]] is a link to the page pg_12; `links` says what that page is called
        now, where it is and whether it is deleted. `backlinks` are the pages that link here. Give
        `version` when you change the page. A deleted page can still be read.
        """
        return store.read(lambda book: views.whole(book, book.get(page_id)))

    @app.post("/pages", response_model=shapes.Page, status_code=201, **inside)
    def create_page(new: shapes.AskedPage) -> object:
        """Create a page at the top, or under the page `parent_id`.

        `text` is Markdown of 20,000 characters at most; write [[pg_12]] to link to the page pg_12.
        `position` is its place among the pages there, from 1; without it the page goes last.
        Another page may have the same title, so search first if it may be there already.
        `request_id` is any text of yours: the same request sent again with it creates nothing new.
        """

        def act(book: Book) -> Page:
            return book.create(new.title, new.text or "", new.parent_id, new.position)

        return asked("create", new, new.request_id, act)

    @app.patch("/pages/{page_id}", response_model=shapes.Page, **inside)
    def change_page(page_id: str, change: shapes.AskedChange) -> object:
        """Change a page's title, its whole text, or a part of its text.

        `version` is the page's version as you read it. If the page was changed since, the edit is
        refused: read the page again. Give `title`, and for the text only one of these: `text` is
        the whole new text; `append` is added at the end, on a new line; `replace` puts `new` in the
        place of `old`, which must stand in the text exactly once. [[pg_12]] links to the page
        pg_12. The old title and text stay in the page's versions. `request_id` is any text of
        yours: the same request sent again with it changes nothing more.
        """

        def act(book: Book) -> Page:
            return book.change(page_id, change.edit(), change.version)

        return asked(f"change {page_id}", change, change.request_id, act)

    @app.post("/pages/{page_id}/move", response_model=shapes.Page, **inside)
    def move_page(page_id: str, place: shapes.AskedMove) -> object:
        """Move a page, with all that is under it, under another page, to the top, or up or down.

        `parent_id` is the page to put it under, or null for the top; to change only the order, give
        the parent it has. `position` is its place among the pages there, from 1; without it the
        page goes last. Links to the page keep working. `request_id` is any text of yours: the same
        request sent again with it changes nothing more.
        """

        def act(book: Book) -> Page:
            return book.move(page_id, place.parent_id, place.position)

        return asked(f"move {page_id}", place, place.request_id, act)

    @app.delete("/pages/{page_id}", response_model=shapes.Deleted, **inside)
    def delete_page(page_id: str) -> object:
        """Delete a page and every page under it, at any level.

        The reply lists all pages that went. They can be restored. Links to them stay in the texts
        of other pages and show them as deleted.
        """

        def act(book: Book) -> object:
            return {"deleted": [views.gone(book, one) for one in book.delete(page_id)]}

        return store.write(act)

    @app.get("/deleted-pages", response_model=shapes.GonePages, **inside)
    def list_deleted_pages(page: PageNumber = 1) -> object:
        """List the deleted pages, latest first, with the place each one had.

        `deleted_with` is the page whose deletion took this one; it is the page itself when it was
        deleted by its own id. 50 come at a time: ask for the next `page` while `more` is true.
        """
        return store.read(lambda book: views.deleted(book, page))

    @app.post("/pages/{page_id}/restore", response_model=shapes.Page, **inside)
    def restore_page(page_id: str, given: shapes.AskedRestore = NOTHING) -> object:
        """Restore a deleted page, with the pages under it that were deleted along with it.

        It goes back to its old parent and position, or to the top, last, if that parent is deleted.
        A subpage that had been deleted before by itself stays deleted. To bring back an older text
        of a page, restore one of its versions instead. `request_id` is any text of yours: the same
        request sent again with it changes nothing more.
        """

        def act(book: Book) -> Page:
            return book.restore(page_id)

        return asked(f"restore {page_id}", given, given.request_id, act)

    @app.get("/pages/{page_id}/versions", response_model=shapes.Versions, **inside)
    def list_versions(page_id: str, page: PageNumber = 1) -> object:
        """List a page's history, newest first: the number, title and time of every version.

        Every change to the title or the text made a version; moving the page did not. Texts are
        left out; read one version for its text. 50 come at a time: ask for the next `page` while
        `more` is true.
        """
        return store.read(lambda book: views.history(book, page_id, page))

    @app.get("/pages/{page_id}/versions/{number}", response_model=shapes.Version, **inside)
    def get_version(page_id: str, number: VersionNumber) -> object:
        """Read one version of a page: the whole title and text as they were then."""

        def act(book: Book) -> object:
            version = book.version(page_id, number)
            return {**views.saved(version), "text": version.text}

        return store.read(act)

    @app.post("/pages/{page_id}/versions/{number}/restore", response_model=shapes.Page, **inside)
    def restore_version(page_id: str, number: VersionNumber, given: shapes.AskedVersion) -> object:
        """Put back the title and text that a page had in an old version, as its newest version.

        `number` is the old version to bring back. `version` is the page's version now, as you read
        it; if the page was changed since, the call is refused. No version is lost. `request_id` is
        any text of yours: the same request sent again with it changes nothing more.
        """

        def act(book: Book) -> Page:
            return book.restore_version(page_id, number, given.version)

        return asked(f"restore {page_id} version {number}", given, given.request_id, act)

    @app.get("/search", response_model=shapes.Hits, **inside)
    def search_pages(
        q: Annotated[str, Query(min_length=1, max_length=200, description="Words to look for")],
        page: PageNumber = 1,
    ) -> object:
        """Find the pages whose title or text holds every word of `q`.

        Capitals and accents do not matter, and a word may be a part of a longer one. Pages with all
        words in the title come first, then the latest edited. `line` is the first line of the text
        with one of the words. 20 come at a time: ask for the next `page` while `more` is true.
        Deleted pages are left out.
        """
        return store.read(lambda book: views.search(book, q, page))

    return app
