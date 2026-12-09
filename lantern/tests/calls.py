"""What the rule tests share: refusals by their table, addresses sent as written, own signatures."""

import hmac
from http.client import HTTPConnection, HTTPResponse
from typing import Any
from urllib.parse import parse_qs, urlsplit

from conftest import App, code_of
from httpx import Response

#: The table under "Errors" in RULES.md; bytes of a file that are not there give 416 instead.
STATUS = {
    "malformed": 400,
    "not_signed_in": 401,
    "bad_link": 403,
    "link_expired": 403,
    "not_found": 404,
    "not_out_yet": 409,
    "not_coming": 409,
    "has_left": 410,
    "bad_range": 422,
    "bad_search": 422,
    "bad_time": 422,
    "unknown_channel": 422,
    "unknown_series": 422,
}
OPERATIONS = (
    "/titles",
    "/titles/ti_1",
    "/titles/ti_1/captions",
    "/titles/ti_1/link",
    "/search?q=walk",
    "/series",
    "/continue",
)


def refused(answer: Response, code: str) -> dict[str, Any]:
    """Checks the refusal's status, code and form, and gives its details."""
    assert code_of(answer) == (STATUS[code], code), answer.text
    assert answer.json()["error"]["message"]
    details: dict[str, Any] = answer.json()["error"]["details"]
    return details


def read(app: App, path: str, **query: object) -> dict[str, Any]:
    """The answer of an API call that must work; `from_` stands for `from`."""
    given = {name.rstrip("_"): str(value) for name, value in query.items()}
    answer = app.api.get(path, params=given or None)
    assert answer.status_code == 200, answer.text
    found: dict[str, Any] = answer.json()
    return found


def ids(titles: list[dict[str, Any]]) -> list[str]:
    return [one["id"] for one in titles]


def listed(app: App, **query: object) -> list[str]:
    return ids(read(app, "/titles", **query)["titles"])


def hits(app: App, q: str) -> list[str]:
    return [one["title"]["id"] for one in read(app, "/search", q=q)["hits"]]


def signature(file: str, until: object, key: str = "test-key") -> str:
    """Rule 7, worked out here: HMAC-SHA256 over the file's name, a line feed and `until`."""
    return hmac.new(key.encode(), f"{file}\n{until}".encode(), "sha256").hexdigest()


def signed(file: str, until: object, key: str = "test-key") -> str:
    return f"/media/{file}?until={until}&signature={signature(file, until, key)}"


def query_of(url: str) -> dict[str, str]:
    return {name: value for name, (value,) in parse_qs(urlsplit(url).query).items()}


def sent(
    app: App, target: str, method: str = "GET", headers: dict[str, str] | None = None
) -> tuple[HTTPResponse, bytes]:
    """An address sent over the network as it is written; only for the app that really listens."""
    where = urlsplit(app.link("ti_1")["media_url"])
    line = HTTPConnection(where.hostname or "", where.port, timeout=10)
    signed_in = {"Authorization": str(app.api.headers["authorization"])}
    line.request(method, target, headers={**signed_in, **(headers or {})})
    answer = line.getresponse()
    body = answer.read()
    line.close()
    return answer, body
