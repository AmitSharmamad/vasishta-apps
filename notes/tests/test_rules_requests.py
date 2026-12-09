"""Rules 42 to 46, the errors and their order, and sign-in."""

from typing import Any

import pytest
from calls import (
    change,
    delete,
    good,
    ids,
    listed,
    make,
    move,
    read,
    refused,
    restore,
    restore_version,
)
from checks import kept, sound
from conftest import KEY, PRIVATE, App
from fastapi.testclient import TestClient
from httpx import Response

OPERATIONS = [
    ("GET", "/pages"),
    ("GET", "/pages/pg_1"),
    ("POST", "/pages"),
    ("PATCH", "/pages/pg_1"),
    ("POST", "/pages/pg_1/move"),
    ("DELETE", "/pages/pg_1"),
    ("GET", "/deleted-pages"),
    ("POST", "/pages/pg_1/restore"),
    ("GET", "/pages/pg_1/versions"),
    ("GET", "/pages/pg_1/versions/1"),
    ("POST", "/pages/pg_1/versions/1/restore"),
    ("GET", "/search"),
]
BODIES: dict[str, dict[str, Any]] = {
    "/pages": {"title": "A"},
    "/pages/pg_1": {"version": 1, "title": "A"},
    "/pages/pg_1/move": {"parent_id": None},
    "/pages/pg_1/restore": {},
    "/pages/pg_1/versions/1/restore": {"version": 1},
}


def send(app: App, method: str, address: str, body: dict[str, Any]) -> Response:
    return app.api.request(method, address, json=body)


def test_rule_42_a_page_is_created_once(app: App) -> None:
    given = {"title": "A", "text": "one", "request_id": "r1"}
    made = app.api.post("/pages", json=given)
    again = app.api.post("/pages", json=given)
    assert (made.status_code, again.status_code) == (201, 201)
    assert again.json() == made.json()
    assert len(sound(app)) == 2


def test_rule_42_the_reply_is_the_page_as_it_is_now(app: App) -> None:
    page = make(app, "A", request_id="r1")["id"]
    good(change(app, page, 1, title="B"))
    again = app.api.post("/pages", json={"title": "A", "request_id": "r1"})
    assert again.status_code == 201
    assert again.json() == read(app, page)
    assert again.json()["title"] == "B"
    good(delete(app, page))
    gone = app.api.post("/pages", json={"title": "A", "request_id": "r1"})
    assert gone.status_code == 201
    assert gone.json() == read(app, page)
    assert gone.json()["deleted_with"] == page


def test_rule_42_every_call_with_a_body_is_done_once(app: App) -> None:
    home = make(app, "Home")["id"]
    page = make(app, "Page", text="one")["id"]
    assert good(change(app, page, 1, append="two", request_id="edit"))["version"] == 2
    assert good(change(app, page, 1, append="two", request_id="edit"))["version"] == 2
    good(restore_version(app, page, 1, 2, request_id="back"))
    assert good(restore_version(app, page, 1, 2, request_id="back"))["version"] == 3
    good(move(app, page, home, request_id="move"))
    good(move(app, page, None, position=1))
    assert good(move(app, page, home, request_id="move"))["parent_id"] is None
    good(delete(app, page))
    good(restore(app, page, request_id="restore"))
    assert good(restore(app, page, request_id="restore"))["deleted_at"] is None
    good(delete(app, page))
    assert good(restore(app, page, request_id="restore"))["deleted_with"] == page
    assert good(change(app, page, 1, append="two", request_id="edit")) == read(app, page)
    assert read(app, page)["version"] == 3
    sound(app)


def test_rules_42_and_44_the_same_body_in_another_order_or_with_null(app: App) -> None:
    made = make(app, "A", text="one", request_id="r1")
    for body in (
        '{"request_id": "r1", "text": "one", "title": "A"}',
        '{"title": "A", "text": "one", "parent_id": null, "position": null, "request_id": "r1"}',
        '{"title": "\\u0041", "text": "one", "request_id": "r1"}',
    ):
        assert good(app.api.post("/pages", content=body)) == made


def test_rule_42_another_call_with_the_id_is_refused(app: App) -> None:
    page = make(app, "A", text="one")["id"]
    other = make(app, "B", text="one")["id"]
    good(change(app, page, 1, text="two", request_id="r1"))
    good(change(app, page, 2, text="three"))
    good(restore_version(app, page, 1, 3, request_id="r2"))
    before = kept(app)
    for answer in (
        change(app, page, 1, text="other", request_id="r1"),
        change(app, page, 4, text="two", request_id="r1"),
        change(app, page, 1, text="two", title="A", request_id="r1"),
        change(app, other, 1, text="two", request_id="r1"),
        change(app, "pg_77", 1, text="two", request_id="r1"),
        restore(app, page, request_id="r1"),
        move(app, page, None, request_id="r1"),
        app.api.post("/pages", json={"title": "", "request_id": "r1"}),
        restore_version(app, page, 2, 3, request_id="r2"),
        restore_version(app, page, 77, 3, request_id="r2"),
        restore_version(app, other, 1, 3, request_id="r2"),
    ):
        refused(answer, "request_id_used")
    assert kept(app) == before


def test_rule_42_the_length_of_a_request_id(app: App) -> None:
    for fine in ("x", "x" * 100, "\U0001f600" * 100, " ", "$a.b", "\x00"):
        page = make(app, "A", request_id=fine)
        assert make(app, "A", request_id=fine) == page
    for wrong in ("", "x" * 101, 5, ["x"]):
        refused(app.api.post("/pages", json={"title": "A", "request_id": wrong}), "malformed")


def test_rule_42_request_ids_outlive_a_restart_but_not_a_reset(app: App) -> None:
    page = make(app, "A", request_id="r1")
    again = app.restarted()
    assert make(again, "A", request_id="r1") == page
    refused(again.api.post("/pages", json={"title": "B", "request_id": "r1"}), "request_id_used")
    again.reset()
    assert make(again, "B", request_id="r1")["title"] == "B"


def test_rule_43_the_id_of_a_refused_request_can_be_used_again(app: App) -> None:
    refused(app.api.post("/pages", json={"title": "", "request_id": "r1"}), "bad_title")
    page = make(app, "A", request_id="r1")["id"]
    refused(change(app, page, 9, title="B", request_id="r2"), "old_version")
    assert good(change(app, page, 1, title="B", request_id="r2"))["version"] == 2


def test_rule_44_null_is_the_same_as_left_out(app: App) -> None:
    page = make(app, "A", text=None, parent_id=None, position=None, request_id=None)
    assert (page["text"], page["parent_id"], page["position"]) == ("", None, 1)
    changed = change(app, page["id"], 1, title=None, text=None, append="b", replace=None)
    assert good(changed)["text"] == "b"
    refused(app.api.post("/pages", json={"title": None}), "malformed")
    refused(app.api.post("/pages", json={}), "malformed")


def test_rule_45_a_refused_request_uses_no_number(app: App) -> None:
    for given in ({"title": ""}, {"title": "A", "position": 5}, {"title": "A", "text": "[[pg_1]]"}):
        refused(app.api.post("/pages", json=given))
    assert kept(app) == []
    assert make(app)["id"] == "pg_1"


def test_rule_45_a_change_with_one_wrong_part_changes_nothing(app: App) -> None:
    page = make(app, "A", text="one")
    refused(change(app, page["id"], 1, title="B", append="[[pg_77]]"), "unknown_page")
    refused(change(app, page["id"], 1, title="B" * 201, append="b"), "bad_title")
    assert read(app, page["id"]) == page


@pytest.mark.parametrize(("method", "address"), OPERATIONS)
def test_rule_46_an_unknown_query_value_is_refused(app: App, method: str, address: str) -> None:
    make(app)
    before = kept(app)
    body = BODIES[address] if method in ("POST", "PATCH") else None
    query = {"q": "page"} if address == "/search" else {}
    if address == "/pages/pg_1/restore":
        good(delete(app, "pg_1"))
        before = kept(app)
    for name in ("limit", "Page", "request_id", "version"):
        answer = app.api.request(method, address, params={**query, name: "1"}, json=body)
        refused(answer, "malformed")
    assert kept(app) == before
    assert app.api.request(method, address, params=query, json=body).is_success


def test_rule_46_a_query_value_given_twice_is_refused(app: App) -> None:
    make(app, "Plan")
    for address in ("/search?q=plan&q=other", "/search?q=other&q=plan", "/pages?page=2&page=1"):
        refused(app.bare.get(f"{address}&key={KEY}"), "malformed")
    refused(app.bare.get(f"/pages?key=wrong&key={KEY}"), "malformed")


def test_a_query_that_is_not_in_utf_8_is_malformed(app: App) -> None:
    page = make(app, "Café")["id"]
    for address in ("/search?q=caf%E9", "/search?q=%ED%A0%80", "/pages?under=%FF"):
        refused(app.bare.get(f"{address}&key={KEY}"), "malformed")
    assert ids(good(app.bare.get(f"/search?q=caf%C3%A9&key={KEY}"))["pages"]) == [page]


@pytest.mark.parametrize("address", BODIES)
def test_rule_46_an_unknown_field_is_refused(app: App, address: str) -> None:
    make(app)
    method = "PATCH" if address == "/pages/pg_1" else "POST"
    for name in ("key", "Title", "id", "deleted_at"):
        refused(send(app, method, address, {**BODIES[address], name: "x"}), "malformed")
    assert len(sound(app)) == 2


@pytest.mark.parametrize("address", BODIES)
@pytest.mark.parametrize(
    "body", [b"{", b"[]", b'"text"', b"1", b"\xff\xfe", b'{"title": "\xff"}', b"[" * 100_000]
)
def test_a_body_that_is_no_json_object_is_malformed(app: App, address: str, body: bytes) -> None:
    make(app)
    method = "PATCH" if address == "/pages/pg_1" else "POST"
    refused(app.api.request(method, address, content=body), "malformed")


@pytest.mark.parametrize("kind", ["text/plain", "application/x-www-form-urlencoded", "x"])
def test_a_body_not_called_json_is_read_or_malformed(app: App, kind: str) -> None:
    """curl calls a body a form unless told otherwise. The rules leave open which of the two."""
    for client, address, body in (
        (app.api, "/pages", b'{"title": "A"}'),
        (app.controls, "/happen", b'{"name": "create_page", "title": "A"}'),
    ):
        client = TestClient(client.app, raise_server_exceptions=False)
        query = {"key": KEY}
        answer = client.post(address, params=query, content=body, headers={"Content-Type": kind})
        if not answer.is_success:
            refused(answer, "malformed")


def test_rule_46_a_delete_knows_no_field(app: App) -> None:
    page = make(app)["id"]
    for body in ({"request_id": "r1"}, {"version": 9}, {"subpages": False}):
        refused(app.api.request("DELETE", f"/pages/{page}", json=body), "malformed")
        assert read(app, page)["deleted_at"] is None


def test_a_restore_needs_no_body(app: App) -> None:
    page = make(app)["id"]
    good(delete(app, page))
    good(app.api.post(f"/pages/{page}/restore"))


@pytest.mark.parametrize(
    ("method", "address"),
    [
        ("PUT", "/pages/pg_1"),
        ("DELETE", "/pages"),
        ("GET", "/pages/pg_1/move"),
        ("POST", "/search"),
        ("DELETE", "/pages/pg_1/versions/1"),
        ("PATCH", "/deleted-pages"),
        ("OPTIONS", "/pages"),
        ("POST", "/pages/pg_1/versions"),
    ],
)
def test_a_method_the_address_does_not_have(app: App, method: str, address: str) -> None:
    make(app)
    answer = app.api.request(method, address)
    assert answer.status_code == 405
    refused(answer, "malformed")
    assert refused(app.bare.request(method, address), "not_signed_in") is not None


@pytest.mark.parametrize(
    "address",
    ["/", "/page", "/pages/pg_1/children", "/reset", "/happen", "/changes", "/docs", "/pages/"],
)
def test_an_address_that_does_not_exist(app: App, address: str) -> None:
    make(app)
    refused(app.api.get(address, follow_redirects=False), "not_found")
    refused(app.bare.get(address, follow_redirects=False), "not_signed_in")


@pytest.mark.parametrize("page", ["pg_77", "pg_0", "pg_01", "PG_1", "1", "pg_1 ", "$ne", "pg_-1"])
def test_a_page_in_the_address_that_does_not_exist(app: App, page: str) -> None:
    make(app)
    for method, address in OPERATIONS:
        if "pg_1" in address:
            body = BODIES[address] if method in ("POST", "PATCH") else None
            there = address.replace("pg_1", page)
            refused(app.api.request(method, there, json=body), "not_found")


@pytest.mark.parametrize("number", ["x", "1.5", "pg_1_v1", "one"])
def test_a_version_in_the_address_that_is_no_whole_number(app: App, number: str) -> None:
    make(app)
    for page in ("pg_1", "pg_77"):
        refused(app.api.get(f"/pages/{page}/versions/{number}"), "malformed")
        address = f"/pages/{page}/versions/{number}/restore"
        refused(app.api.post(address, json={"version": 1}), "malformed")


def test_the_order_of_the_errors(app: App) -> None:
    page = make(app, "A", text="aa")["id"]
    full = make(app, "Full", text="x" * 20_000)["id"]
    gone = make(app, "Gone")["id"]
    good(delete(app, gone))
    make(app, "B", request_id="used")
    long_link = "[[pg_77]]" + "x" * 20_000
    missing = {"old": "b", "new": long_link}
    twice = {"old": "a", "new": long_link}
    for code, answer in (
        ("malformed", change(app, "pg_77", 9, title="", request_id="used", more=1)),
        ("request_id_used", change(app, "pg_77", 9, title="", request_id="used")),
        ("not_found", change(app, "pg_77", 9, title="")),
        ("not_found", restore_version(app, gone, 9, 9)),
        ("page_deleted", change(app, gone, 9, title="")),
        ("page_deleted", restore_version(app, gone, 1, 9)),
        ("old_version", change(app, page, 9, title="", replace=missing)),
        ("bad_title", change(app, page, 1, title="", replace=missing)),
        ("bad_title", change(app, page, 1, title="", text=long_link)),
        ("no_match", change(app, page, 1, replace=missing)),
        ("many_matches", change(app, page, 1, replace=twice)),
        ("too_long", change(app, page, 1, text=long_link)),
        ("too_long", change(app, full, 1, append="[[pg_77]]")),
        ("unknown_page", change(app, page, 1, text="[[pg_77]]")),
        ("page_deleted", move(app, gone, "pg_77")),
        ("not_found", move(app, "pg_77", "pg_78")),
    ):
        refused(answer, code)


def test_the_order_of_the_errors_of_a_new_page(app: App) -> None:
    gone = make(app, "Gone")["id"]
    good(delete(app, gone))
    parent = None
    for number in range(6):
        parent = make(app, str(number), parent_id=parent)["id"]
    long_link = "[[pg_77]]" + "x" * 20_000
    for code, title, text, under in (
        ("bad_title", "", long_link, "pg_77"),
        ("too_long", "A", long_link, "pg_77"),
        ("unknown_page", "A", "[[pg_77]]", gone),
        ("unknown_page", "A", "", "pg_77"),
        ("page_deleted", "A", "", gone),
        ("too_deep", "A", "", parent),
        ("bad_position", "A", "", None),
    ):
        given = {"title": title, "text": text, "parent_id": under, "position": 99}
        refused(app.api.post("/pages", json=given), code)


def test_every_operation_needs_the_key(app: App) -> None:
    make(app)
    before = kept(app)
    for method, address in OPERATIONS:
        body = BODIES[address] if method in ("POST", "PATCH") else None
        for wrong in (None, "", "wrong", KEY + "x", KEY[:-1], KEY.upper(), f" {KEY}", "é", "\x00"):
            query = {} if wrong is None else {"key": wrong}
            answer = app.bare.request(method, address, params=query, json=body)
            assert answer.status_code == 401
            refused(answer, "not_signed_in")
        headers = {"Authorization": f"Bearer {KEY}", "key": KEY, "X-Api-Key": KEY}
        refused(app.bare.request(method, address, headers=headers, json=body), "not_signed_in")
        refused(app.bare.request(method, address, content=b"{"), "not_signed_in")
    assert kept(app) == before


def test_the_host_header_does_not_stand_in_for_the_key(app: App) -> None:
    make(app)
    for host in ("a/openapi.json?", "a/openapi.json#"):
        refused(app.bare.get("/pages", headers={"Host": host}), "not_signed_in")


def test_a_revoked_key_stops_every_operation_until_it_is_brought_back(app: App) -> None:
    make(app)
    before = kept(app)
    good(app.happen("revoke_key"))
    good(app.happen("revoke_key"))
    for method, address in [*OPERATIONS, ("GET", "/nowhere"), ("PUT", "/pages")]:
        refused(app.api.request(method, address), "not_signed_in")
    assert kept(app) == before
    good(app.happen("create_page", title="From the phone"))
    good(app.restarted().happen("bring_back_key"))
    again = app.restarted()
    assert ids(listed(again)) == ["pg_1", "pg_2"]


def test_the_api_file_is_read_without_a_key(app: App) -> None:
    good(app.happen("revoke_key"))
    assert good(app.bare.get("/openapi.json"))["openapi"].startswith("3.1")


def test_the_key_is_in_no_reply_and_not_in_the_database(app: App) -> None:
    page = make(app, request_id="r1")["id"]
    answers = [app.api.get(address) for address in ("/pages", f"/pages/{page}", "/nowhere")]
    answers += [app.api.get("/pages", params={"limit": 1}), app.api.put("/pages"), delete(app, "x")]
    answers += [app.bare.get("/pages", params={"key": f"{KEY}x"}), app.happen("revoke_key")]
    for answer in answers:
        assert KEY not in answer.text
        assert KEY not in str(answer.headers)
    good(app.happen("bring_back_key"))
    for place in (app.notes, app.client[PRIVATE]):
        for name in place.list_collection_names():
            assert KEY not in str(list(place[name].find()))


def test_every_operation_of_the_rules_is_in_the_api_file(app: App) -> None:
    paths = app.bare.get("/openapi.json").json()["paths"]
    described = {(method.upper(), path) for path, one in paths.items() for method in one}
    named = {
        (method, address.replace("pg_1", "{page_id}").replace("versions/1", "versions/{number}"))
        for method, address in OPERATIONS
    }
    assert described == named
