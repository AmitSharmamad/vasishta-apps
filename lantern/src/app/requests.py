"""What every request is checked for, on both ports, and how a refusal is sent."""

from typing import Annotated
from urllib.parse import unquote, unquote_to_bytes

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from fastapi.routing import APIRoute
from pydantic import BeforeValidator, Field
from starlette.exceptions import HTTPException
from starlette.types import ASGIApp, Receive, Scope, Send

from app.errors import Refused

UNREADABLE = "the body is not readable JSON; send one JSON object in UTF-8"
DIGITS = 9


def digits(text: object) -> int:
    """A number as it stands in an address."""
    written = str(text)
    if not (written.isascii() and written.isdigit() and len(written) <= DIGITS):
        message = f"give a whole number in plain digits, {DIGITS} at most"
        raise ValueError(message)
    return int(written)


Whole = Annotated[int, BeforeValidator(digits)]
#: The limit stands first, or the API description would not say it as `minimum`.
Page = Annotated[int, Field(ge=1), BeforeValidator(digits)]


def refused(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, Refused)
    return JSONResponse(error.body(), error.status)


def malformed(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, RequestValidationError)
    if request.scope["path"].startswith("/oauth/"):
        return JSONResponse({"error": "invalid_request"}, 400)
    first = error.errors()[0]
    if first["type"] == "json_invalid":
        return refused(request, Refused("malformed", UNREADABLE))
    where = ".".join(str(part) for part in first["loc"][1:]) or "body"
    message = f"{where}: {first['msg'].removeprefix('Value error, ')}"
    return refused(request, Refused("malformed", message))


def missing(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, HTTPException)
    if error.status_code != 404 and request.scope["path"].startswith("/oauth/"):
        return JSONResponse({"error": "invalid_request"}, error.status_code)
    if error.status_code == 405:
        body = Refused("malformed", "this path has no such method").body()
        return JSONResponse(body, 405, error.headers)
    if error.status_code == 400:
        return refused(request, Refused("malformed", UNREADABLE))
    try:
        in_utf_8(unquote_to_bytes(request.scope["raw_path"]))
    except Refused as error_in_path:
        return refused(request, error_in_path)
    return refused(request, Refused("not_found", "there is no such path"))


def failed(request: Request, error: Exception) -> JSONResponse:
    return refused(request, Refused("failed", "the app failed; nothing was changed"))


class AsWritten:
    """Keeps an encoded slash apart from a real one, which the server makes the same (39).

    A line feed stays encoded too: the routes would overlook one at the end of a path.
    """

    def __init__(self, app: ASGIApp) -> None:
        self.app = app

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if scope["type"] == "http":
            parts = scope["raw_path"].decode("ascii").split("/")
            path = "/".join(unquote(part).replace("/", "%2F") for part in parts)
            scope = {**scope, "path": path.replace("\n", "%0A")}
        await self.app(scope, receive, send)


def guarded(app: FastAPI) -> None:
    """Called after all other middleware is added, so that the path is put right before it."""
    app.add_middleware(AsWritten)
    app.add_exception_handler(Refused, refused)
    app.add_exception_handler(RequestValidationError, malformed)
    app.add_exception_handler(HTTPException, missing)
    app.add_exception_handler(Exception, failed)


def in_utf_8(sent: bytes) -> None:
    try:
        sent.decode()
    except UnicodeDecodeError as error:
        message = "write the address and the body in UTF-8; é is %C3%A9 in an address"
        raise Refused("malformed", message) from error


async def known(request: Request) -> None:
    """Nothing in the address or the body that the operation does not take (38)."""
    route = request.scope["route"]
    assert isinstance(route, APIRoute)
    body = await request.body()
    for sent in (request.scope["raw_path"], request.scope["query_string"]):
        in_utf_8(unquote_to_bytes(sent))
    in_utf_8(body)
    names = {one.alias for one in route.dependant.query_params}
    given = [name for name, _ in request.query_params.multi_items()]
    for name in given:
        if name not in names:
            raise Refused("malformed", f"there is no field '{name}' here; leave it out")
        if given.count(name) > 1:
            raise Refused("malformed", f"'{name}' is given twice")
    if route.body_field is None and body not in (b"", b"{}"):
        raise Refused("malformed", "this call takes no body")
    kind = request.headers.get("content-type", "").partition(";")[0].strip().lower()
    if route.body_field is not None and body and kind and not kind.endswith("json"):
        raise Refused("malformed", "send the body as JSON, with Content-Type: application/json")
