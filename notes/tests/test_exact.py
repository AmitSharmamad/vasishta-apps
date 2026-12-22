"""The finer points of the rules: white space, line breaks, bodies, numbers and resets."""

from typing import Any

import pytest
from calls import change, delete, good, ids, listed, make, past, read, refused
from conftest import KEY, NOW, App
from fastapi.testclient import TestClient
from pymongo.collection import Collection
from pymongo.database import Database
from pymongo.errors import OperationFailure, ServerSelectionTimeoutError

from app.store import Client

JSON = "application/json"


@pytest.mark.parametrize("space", [chr(one) for one in (9, 0xA0, 0x2003, 0x2028, 0x1C, 0x85)])
def test_rules_1_and_37_every_white_space_is_a_space(app: App, space: str) -> None:
    page = make(app, f"{space}Red fox{space}")
    assert page["title"] == "Red fox"
    assert ids(listed(app, "/search", q=f"fox{space}red")) == [page["id"]]


def test_rules_4_and_40_a_lone_return_ends_a_line(app: App) -> None:
    page = make(app, text="[[pg_77\r]] one\rtwo\r\nthree")
    assert page["links"] == []
    lines = {q: listed(app, "/search", q=q)[0]["line"] for q in ("one", "two", "three")}
    assert lines == {"one": "]] one", "two": "two", "three": "three"}
    refused(app.api.post("/pages", json={"title": "a\rb"}), "bad_title")


def test_rule_37_a_letter_taken_apart_is_still_one_letter(app: App) -> None:
    apart = "".join(chr(one) for one in (0x1100, 0x1161, 0x11A8))
    page = make(app, text=apart)["id"]
    assert ids(listed(app, "/search", q="각")) == [page]
    assert listed(app, "/search", q="가") == []


def test_rule_42_an_edit_that_changes_nothing_uses_its_request_id(app: App) -> None:
    page = make(app, "A")["id"]
    assert good(change(app, page, 1, title="A", request_id="r1"))["version"] == 1
    refused(change(app, page, 1, title="B", request_id="r1"), "request_id_used")


def test_rule_46_an_unknown_field_is_refused_when_it_is_null(app: App) -> None:
    refused(app.api.post("/pages", json={"title": "A", "owner": None}), "malformed")
    refused(app.happen("create_page", title="A", owner=None), "malformed")


def test_rule_46_a_call_without_a_body_or_query_takes_none(app: App) -> None:
    make(app)
    for method, address in (
        ("GET", "/pages"),
        ("GET", "/pages/pg_1"),
        ("GET", "/deleted-pages"),
        ("GET", "/pages/pg_1/versions"),
        ("GET", "/pages/pg_1/versions/1"),
        ("GET", "/search?q=page"),
        ("DELETE", "/pages/pg_1"),
    ):
        refused(app.api.request(method, address, json={}), "malformed")
    for address in ("/health", "/changes"):
        refused(app.controls.request("GET", address, json={}), "malformed")
        refused(app.controls.get(address, params={"key": KEY}), "malformed")
    refused(app.controls.post("/reset", params={"more": 1}), "malformed")
    assert read(app, "pg_1")["deleted_at"] is None


@pytest.mark.parametrize("kind", ["text/plain", "application/x-www-form-urlencoded", "x", ""])
def test_rule_47_another_content_type_is_refused_by_name(app: App, kind: str) -> None:
    for client, address in (
        (app.api, "/pages"),
        (app.controls, "/happen"),
        (app.controls, "/reset"),
    ):
        answer = client.post(address, content=b"{}", headers={"Content-Type": kind})
        refused(answer, "malformed")
        assert JSON in answer.json()["error"]["message"]


def test_rule_47_json_is_read_with_a_charset_or_with_no_type(app: App) -> None:
    for headers in ({}, {"Content-Type": "Application/JSON; charset=utf-8"}):
        good(app.api.post("/pages", content=b'{"title": "A"}', headers=headers))


def test_rule_47_a_body_of_8_million_bytes_is_kept(app: App) -> None:
    start, end = b'{"request_id": "r1", "title": "A', b'"}'
    full = start + b" " * (8_000_000 - len(start + end)) + end
    assert good(app.api.post("/pages", content=full))["title"] == "A"
    refused(app.api.post("/pages", content=full + b" "), "malformed")


@pytest.mark.parametrize(
    ("number", "code"),
    [
        ("+1", "not_found"),
        ("-1", "not_found"),
        ("01", "not_found"),
        ("0", "not_found"),
        ("9" * 5000, "not_found"),
        ("1.0", "malformed"),
        ("1e0", "malformed"),
        ("1_0", "malformed"),
        ("-", "malformed"),
        ("%201", "malformed"),
        (chr(0xFF11), "malformed"),
    ],
)
def test_a_version_in_the_address_is_written_in_plain_digits(
    app: App, number: str, code: str
) -> None:
    make(app)
    refused(app.api.get(f"/pages/pg_1/versions/{number}"), code)
    refused(app.api.post(f"/pages/pg_1/versions/{number}/restore", json={"version": 1}), code)


def test_a_badly_written_time_is_a_bad_time(app: App) -> None:
    action = past("soon", "create_page", title="A")
    refused(app.time("2027-04-01T09:00:00"), "bad_time")
    for written in (
        "2027-04-01T09:00Z",
        "2027-04-01 09:00:00Z",
        "20270401T090000Z",
        "2027-04-01T09:00:00.000Z",
    ):
        refused(app.time(written), "bad_time")
    refused(app.controls.post("/reset", json={"now": "soon", "history": []}), "bad_time")
    refused(app.controls.post("/reset", json={"now": NOW, "history": [action]}), "bad_time")
    refused(app.controls.put("/time", json={"now": 1}), "malformed")


def test_a_plain_reset_puts_back_the_apps_own_data_after_other_data(app: App) -> None:
    app.reset(past(NOW, "create_page", title="Other"))
    assert len(listed(app)) == 1
    good(app.restarted().controls.post("/reset"))
    assert (listed(app.restarted()), app.restarted().changes()) == ([], [])


def test_a_fault_of_the_app_has_the_shape_of_every_error(
    app: App, monkeypatch: pytest.MonkeyPatch
) -> None:
    def broken(*given: object, **more: object) -> None:
        raise OperationFailure("the database is away")

    for client, address, body in (
        (app.api, "/pages", {"title": "A"}),
        (app.controls, "/happen", {"name": "create_page", "title": "A"}),
    ):
        quiet = TestClient(client.app, raise_server_exceptions=False)
        with monkeypatch.context() as patch:
            patch.setattr(Collection, "bulk_write", broken)
            answer = quiet.post(address, params=client.params, json=body)
        assert answer.status_code == 500
        assert answer.json()["error"]["code"] == "failed"
        assert KEY not in answer.text
        if client is app.api:
            assert answer.headers["date"].endswith(" 2027 08:00:00 GMT"), answer.headers.get("date")
    assert listed(app) == []
    good(delete(app, make(app)["id"]))


def test_every_answer_is_dated_while_the_database_is_away(
    app: App, monkeypatch: pytest.MonkeyPatch
) -> None:
    def away(*given: object, **more: object) -> None:
        raise ServerSelectionTimeoutError("the database is away")

    good(app.time("2027-03-22T09:00:00Z"))
    quiet = TestClient(app.api.app, raise_server_exceptions=False)
    with monkeypatch.context() as patch:
        patch.setattr(Collection, "bulk_write", away)
        patch.setattr(Collection, "find", away)
        answers = [
            quiet.post("/pages", params=app.api.params, json={"title": "A"}),
            quiet.get("/pages", params=app.api.params),
            quiet.get("/pages", params={"key": "wrong"}),
            quiet.get("/openapi.json"),
        ]
    assert [one.status_code for one in answers] == [500, 500, 401, 200]
    assert {one.headers.get("date") for one in answers} == {"Mon, 22 Mar 2027 09:00:00 GMT"}
    assert listed(app) == []


def test_the_reader_has_its_right_by_the_names_of_the_collections(
    client: Client, reader: Database[dict[str, Any]]
) -> None:
    client["notes"].other.insert_one({"_id": "x"})
    try:
        with pytest.raises(OperationFailure, match="not authorized"):
            reader.other.find_one()
    finally:
        client["notes"].other.drop()
