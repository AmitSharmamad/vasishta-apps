"""Short ways to make pages and to call the app, used by every test file."""

from typing import Any

from conftest import App
from httpx import Response

CODES = {
    400: {"malformed"},
    401: {"not_signed_in"},
    404: {"not_found"},
    405: {"malformed"},
    409: {"request_id_used", "page_deleted", "not_deleted", "old_version"},
    422: {
        "bad_title",
        "no_match",
        "many_matches",
        "too_long",
        "unknown_page",
        "bad_parent",
        "too_many",
        "too_deep",
        "bad_position",
        "bad_time",
    },
}


def past(at: str, name: str, **fields: object) -> dict[str, Any]:
    """One action of the starting data, as past("2027-03-01T09:00:00Z", "create_page", ...)."""
    return {"at": at, "do": {"name": name, **fields}}


def good(answer: Response) -> dict[str, Any]:
    """The body of an answer that must be a success."""
    assert answer.is_success, answer.text
    found: dict[str, Any] = answer.json()
    return found


def refused(answer: Response, *codes: str) -> dict[str, Any]:
    """The details of a refusal in the one error shape, with one of these codes, or any."""
    assert answer.is_client_error, f"{answer.status_code} {answer.text}"
    assert set(answer.json()) == {"error"}
    error = answer.json()["error"]
    assert set(error) == {"code", "message", "details"}
    assert error["message"]
    assert error["code"] in CODES[answer.status_code]
    if codes:
        assert error["code"] in codes, answer.text
    details: dict[str, Any] = error["details"]
    return details


def make(app: App, title: str = "Page", **fields: object) -> dict[str, Any]:
    """The page, created by the user."""
    made = app.api.post("/pages", json={"title": title, **fields})
    assert made.status_code == 201, made.text
    return good(made)


def read(app: App, page: str) -> dict[str, Any]:
    return good(app.api.get(f"/pages/{page}"))


def change(app: App, page: str, version: int, **fields: object) -> Response:
    return app.api.patch(f"/pages/{page}", json={"version": version, **fields})


def move(app: App, page: str, parent: str | None, **fields: object) -> Response:
    return app.api.post(f"/pages/{page}/move", json={"parent_id": parent, **fields})


def delete(app: App, page: str) -> Response:
    return app.api.delete(f"/pages/{page}")


def restore(app: App, page: str, **fields: object) -> Response:
    return app.api.post(f"/pages/{page}/restore", json=fields)


def restore_version(app: App, page: str, number: int, version: int, **fields: object) -> Response:
    given = {"version": version, **fields}
    return app.api.post(f"/pages/{page}/versions/{number}/restore", json=given)


def listed(app: App, path: str = "/pages", **query: str) -> list[dict[str, Any]]:
    """Every part of a list: /pages, /deleted-pages, /search or a page's versions."""
    found: list[dict[str, Any]] = []
    page = 1
    while True:
        seen = good(app.api.get(path, params={**query, "page": page}))
        found += seen["versions" if path.endswith("/versions") else "pages"]
        if not seen["more"]:
            return found
        page += 1


def ids(pages: list[dict[str, Any]]) -> list[str]:
    return [one["id"] for one in pages]
