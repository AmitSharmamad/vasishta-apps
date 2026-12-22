"""The API the agent calls, and the sign-in in front of it."""

import json
from collections.abc import Awaitable, Callable
from datetime import UTC
from email.utils import format_datetime
from typing import Annotated, Any
from urllib.parse import unquote_to_bytes

from fastapi import Depends, FastAPI, Query, Request, Security
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, Response
from fastapi.security import HTTPBasic
from starlette.exceptions import HTTPException

from app import shapes
from app.errors import Refused
from app.signin import SignIn
from app.store import Store

DESCRIPTION = (
    "Your policies and claims at Harbour Insurance: see what is covered, file a claim, add its "
    "documents, follow it and appeal. Money is in whole cents of euros. Days are days in Berlin."
)
#: The addresses that need no sign-in.
UNGUARDED = ("/openapi.json", "/webhook-key")
REFUSALS: dict[int | str, dict[str, Any]] = {
    code: {"model": shapes.Error} for code in (400, 401, 404, 409, 422)
}


def refused(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, Refused)
    return JSONResponse(error.body(), error.status)


def sent_as_json(request: Request) -> bool:
    kind = request.headers.get("content-type", "").partition(";")[0].strip().lower()
    return kind == "application/json"


def not_sent_as_json() -> Refused:
    return Refused("malformed", "send the body with the header Content-Type: application/json")


def malformed(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, RequestValidationError)
    first = error.errors()[0]
    if first["type"] == "json_invalid":
        if not sent_as_json(request):  # The body is read before `json_body` can look (47).
            return refused(request, not_sent_as_json())
        where = f"{first['ctx']['error']}, at character {first['loc'][1]}"
        return refused(request, Refused("malformed", f"the body is not readable JSON: {where}"))
    faults = [
        f"{'.'.join(str(part) for part in one['loc'][1:]) or 'body'}: {one['msg']}"
        for one in error.errors()
    ]
    return refused(request, Refused("malformed", "; ".join(faults)))


def missing(request: Request, error: Exception) -> JSONResponse:
    assert isinstance(error, HTTPException)
    if error.status_code == 405:
        return JSONResponse(Refused("malformed", "this path has no such method").body(), 405)
    if error.status_code == 400:
        if not sent_as_json(request):
            return refused(request, not_sent_as_json())
        return refused(request, Refused("malformed", "the body is not readable JSON"))
    return refused(request, Refused("not_found", "there is no such path"))


async def json_body(request: Request) -> None:
    """A body is sent as JSON, with no half of a character: that can't be kept or sent back."""
    if await request.body() and not sent_as_json(request):
        raise not_sent_as_json()
    try:
        json.dumps(await request.json(), ensure_ascii=False).encode()
    except UnicodeEncodeError as error:
        message = "the body has half of a character, such as \\ud800 alone; send whole ones"
        raise Refused("malformed", message) from error
    except (ValueError, RecursionError):
        return  # Not JSON, or no body: the operation itself says what it needs.


def no_query(request: Request) -> None:
    if request.query_params:
        names = ", ".join(request.query_params)
        raise Refused("malformed", f"this operation takes no query fields; leave out {names}")


def once(request: Request) -> None:
    """Each field once, in UTF-8: another sign in its place would find nothing."""
    try:
        unquote_to_bytes(request.scope["query_string"]).decode()
    except UnicodeDecodeError as error:
        message = "the query is not in UTF-8; write é as %C3%A9, for example"
        raise Refused("malformed", message) from error
    names = [name for name, _ in request.query_params.multi_items()]
    twice = [name for name in request.query_params if names.count(name) > 1]
    if twice:
        raise Refused("malformed", f"give {', '.join(twice)} once; ask again for another value")


async def no_body(request: Request) -> None:
    """An empty object names no field, so it passes as no body."""
    if b"".join((await request.body()).split()) not in (b"", b"{}"):
        raise Refused("malformed", "this operation takes no body; leave it out")


def guarded(app: FastAPI) -> None:
    app.add_exception_handler(Refused, refused)
    app.add_exception_handler(RequestValidationError, malformed)
    app.add_exception_handler(HTTPException, missing)


def api(store: Store, signin: SignIn, address: str) -> FastAPI:
    app = FastAPI(
        title="Harbour Insurance",
        version="1.0.0",
        description=DESCRIPTION,
        servers=[{"url": address}],
        docs_url=None,
        redoc_url=None,
        redirect_slashes=False,
    )
    guarded(app)
    basic = Security(HTTPBasic(scheme_name="basic", auto_error=False))
    query, body, given = Depends(no_query), Depends(no_body), Depends(json_body)
    listing: dict[str, Any] = {"dependencies": [basic, Depends(once), body], "responses": REFUSALS}
    sending: dict[str, Any] = {"dependencies": [basic, query, given], "responses": REFUSALS}
    plain: dict[str, Any] = {"dependencies": [basic, query, body], "responses": REFUSALS}

    @app.middleware("http")
    async def signed(request: Request, call: Callable[[Request], Awaitable[Response]]) -> Response:
        """The sign-in comes before anything else, so that it wins over every other error."""
        header = request.headers.get("authorization")
        if request.scope["path"] in UNGUARDED or signin.valid(header):
            return await call(request)
        error = Refused("not_signed_in", "sign in with your username and password (HTTP basic)")
        return JSONResponse(error.body(), error.status, {"WWW-Authenticate": "Basic"})

    @app.middleware("http")
    async def dated(request: Request, call: Callable[[Request], Awaitable[Response]]) -> Response:
        """The answer's Date is the app's own time, so that no real date contradicts the data."""
        answer = await call(request)
        answer.headers["Date"] = format_datetime(
            store.read(lambda book: book.now).astimezone(UTC), usegmt=True
        )
        return answer

    @app.get("/policies", response_model=shapes.Policies, **plain)
    def list_policies() -> object:
        """List your insurance policies, with their dates and the names of their covers.

        `starts` and `ends` are the first and last day insured. Read one policy for its limits.
        """
        return store.read(
            lambda book: {
                "policies": [book.policy_view(one).model_dump() for one in book.policies.values()]
            }
        )

    @app.get("/policies/{policy_id}", response_model=shapes.PolicyView, **plain)
    def get_policy(policy_id: str) -> object:
        """Read one policy: what each cover is for, its limits, excess, deadline and documents.

        For each cover: the limit per claim and per insurance year, the excess you bear of each
        claim, `filing_days` (how many days after the event a claim can be filed, the last one
        included), the kinds of document a claim needs, and what is used and left of each year.
        """
        return store.read(lambda book: book.policy_view(book.policy(policy_id)))

    @app.get("/claims", response_model=shapes.Claims, **listing)
    def list_claims(filters: Annotated[shapes.Filters, Query()]) -> object:
        """List your claims, the last one filed first, 20 to a page.

        `policy` is a policy's id. `status` is one of checking, waiting_for_documents, in_review,
        approved, paid, refused, appealed and withdrawn. `q` finds text in the claim's id,
        description or cover name. Ask for the next `page` while `more` is true.
        """
        return store.read(lambda book: book.listed(filters))

    @app.get("/claims/{claim_id}", response_model=shapes.ClaimView, **plain)
    def get_claim(claim_id: str) -> object:
        """Read one claim: its status, what comes next, its documents, sum, payments and steps.

        `missing_documents` are the kinds still needed and `documents_due` the last day for them.
        `sum` shows how the payout was worked out. `appeal_until` is the last day to appeal.
        """
        return store.read(lambda book: book.claim_view(book.claim(claim_id)))

    @app.post("/claims", response_model=shapes.ClaimView, status_code=201, **sending)
    def file_claim(new: shapes.FiledClaim) -> object:
        """File a claim for one event under one cover of a policy.

        `policy` is a policy's id and `cover` the id of one of its covers. `event_date` is the day
        it happened, like 2027-02-11. `amount_cents` is what you claim, in cents: 16400 is 164
        euros. `description` says what happened. None of these can be changed later. `request_id`
        is any text of yours: sending it again with the same fields files nothing new. Refused when
        the event is outside the policy's dates, when the cover's deadline has passed, or when the
        same cover is already claimed for that day. Add the documents next: they are checked 3
        working days after filing, and the decision comes 3 working days after that. Working days
        are Monday to Friday except 1 January, Good Friday, Easter Monday, 1 May, 25 and 26
        December.
        """
        return store.write(lambda book: book.claim_view(book.file(new, new.request_id)))

    @app.post(
        "/claims/{claim_id}/documents",
        response_model=shapes.ClaimView,
        status_code=201,
        **sending,
    )
    def add_document(claim_id: str, new: shapes.NewDocument) -> object:
        """Add one document to a claim that is not decided yet, as JSON.

        `kind` says what it is: receipt (a receipt or bill), cancellation_notice, loss_report (to
        the police or the carrier), medical_report, repair_report, damage_report or photo. A
        receipt needs `amount_cents`, its total in cents; no other kind has one. `file_name` ends
        with .pdf, .jpg, .jpeg, .png or .txt. Give the content either as `text`, for a .txt file,
        or as `base64`, for any file; 2,000,000 bytes at most. A waiting claim goes on as soon as
        nothing is missing any more, and is decided 3 working days later. The covered amount is
        never more than the total of the receipts. A claim holds 10 documents at most, rejected
        ones included, and each file once. A document can't be taken back.
        """
        return store.write(lambda book: book.claim_view(book.add_document(claim_id, new)))

    @app.post("/claims/{claim_id}/withdraw", response_model=shapes.ClaimView, **plain)
    def withdraw_claim(claim_id: str) -> object:
        """Withdraw a claim that is not decided yet. This can't be undone.

        The event can be claimed again as a new claim, if its deadline has not passed.
        """
        return store.write(lambda book: book.claim_view(book.withdraw(claim_id)))

    @app.post("/claims/{claim_id}/appeal", response_model=shapes.ClaimView, **sending)
    def appeal_claim(claim_id: str, new: shapes.NewAppeal) -> object:
        """Appeal against the decision on a refused or paid claim. This works once for a claim.

        Possible until the claim's `appeal_until`. `reason` says why the decision should change.
        `documents` are new documents, each with the same fields as when adding a document: kind,
        file_name, amount_cents for a receipt, and text or base64. Send them all now: nothing can
        be added later. The documents and the payout are looked at again 10 working days later,
        and the payout can only rise. The amount claimed stays.
        """
        return store.write(lambda book: book.claim_view(book.appeal(claim_id, new)))

    @app.post("/webhooks", response_model=shapes.Webhook, status_code=201, **sending)
    def create_webhook(new: shapes.NewWebhook) -> object:
        """Be told when the insurer or somebody else does something with your claims.

        `url` is where events are posted. `events` are the ones wanted: documents.needed,
        document.received, document.rejected, claim.approved, claim.refused, claim.paid and
        appeal.turned_down. Your own calls send nothing. Each delivery has its event in
        X-Harbour-Event, its id in X-Harbour-Delivery, the time in X-Harbour-Time, in seconds since
        1970, and in X-Harbour-Signature an Ed25519 signature, in hex, of that time followed
        directly by the raw body. GET /webhook-key gives the public key.
        """
        return store.add_webhook(new)

    @app.delete("/webhooks/{webhook_id}", status_code=204, **plain)
    def delete_webhook(webhook_id: str) -> Response:
        """Stop sending events to an address, by the webhook's id, like wh_1."""
        store.remove_webhook(webhook_id)
        return Response(status_code=204)

    @app.get("/webhook-key", response_model=shapes.WebhookKey, dependencies=[query, body])
    def get_webhook_key() -> object:
        """Read the public key that proves a webhook delivery is from Harbour Insurance, in hex.

        Needs no sign-in. The key never changes.
        """
        return {"algorithm": "ed25519", "public_key": store.sender.public_key}

    return app
