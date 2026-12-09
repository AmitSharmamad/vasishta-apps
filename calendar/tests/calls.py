"""Short ways to write events and to call the app, used by every test file."""

from typing import Any

from conftest import App
from httpx import Response

ANN = "ann@test.example"
BEN = "ben@test.example"
CARA = "cara@test.example"
DEV = "dev@test.example"
BERLIN = "Europe/Berlin"
NEW_YORK = "America/New_York"

CODES = {
    400: {"malformed"},
    401: {"not_signed_in"},
    403: {"not_organiser", "not_invited"},
    404: {"not_found"},
    409: {"room_taken", "already_cancelled", "request_id_used"},
    422: {
        "bad_time",
        "bad_repeat",
        "room_too_small",
        "unknown_person",
        "unknown_room",
        "bad_range",
    },
}


def body(start: str, end: str, **more: object) -> dict[str, Any]:
    """A new event in Berlin; `start` and `end` are written like 2027-03-25T10:00."""
    fields = {"title": "Talk", "start": f"{start}:00", "end": f"{end}:00", "time_zone": BERLIN}
    return {**fields, **more}


def seed(organiser: str, event: dict[str, Any], **more: object) -> dict[str, Any]:
    """One event of the starting data."""
    return {"organiser": organiser, "event": event, **more}


def make(app: App, start: str, end: str, **more: object) -> dict[str, Any]:
    """The event, created by the user."""
    made = app.api.post("/events", json=body(start, end, **more))
    assert made.status_code == 201, made.text
    found: dict[str, Any] = made.json()
    return found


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


def read(app: App, event: str) -> dict[str, Any]:
    return good(app.api.get(f"/events/{event}"))


def change(app: App, event: str, **fields: object) -> Response:
    return app.api.patch(f"/events/{event}", json=fields)


def cancel(app: App, event: str) -> Response:
    return app.api.post(f"/events/{event}/cancel")


def reply(app: App, event: str, word: str) -> Response:
    return app.api.post(f"/events/{event}/reply", json={"reply": word})


def answer(app: App, event: str, person: str, word: str) -> dict[str, Any]:
    """Another person's answer, which must be accepted."""
    return good(app.happen("answer", event=event, person=person, reply=word))


def replies(event: dict[str, Any]) -> dict[str, str]:
    return {person["email"]: person["reply"] for person in event["people"]}


def listed(app: App, start: str, end: str, **more: str) -> list[dict[str, Any]]:
    """Every page of the list between two UTC days, such as 2027-03-22."""
    found: list[dict[str, Any]] = []
    page = 1
    while True:
        when = {"from": f"{start}T00:00:00Z", "to": f"{end}T00:00:00Z", "page": str(page)}
        seen = good(app.api.get("/events", params={**when, **more}))
        found += seen["events"]
        if not seen["more"]:
            return found
        page += 1


def starts(events: list[dict[str, Any]]) -> list[str]:
    return [event["start"] for event in events]


def free(app: App, people: list[str], minutes: int, start: str, end: str) -> dict[str, Any]:
    """A search for free times; `start` and `end` carry their offset."""
    given = {"people": people, "minutes": minutes, "from": start, "to": end}
    return good(app.api.post("/free-times", json=given))


def begins(found: dict[str, Any]) -> list[str]:
    """The UTC starts of free times, without the seconds."""
    return [time["start_utc"].removesuffix(":00Z") for time in found["times"]]
