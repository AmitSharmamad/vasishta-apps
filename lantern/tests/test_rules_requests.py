"""Rules 38 to 40: what a request may hold, paths as they are written, and what is checked first."""

import json

import pytest
from calls import OPERATIONS, STATUS, read, refused, sent, signed
from conftest import App


def more(path: str, query: str) -> str:
    return f"{path}{'&' if '?' in path else '?'}{query}"


@pytest.mark.parametrize("path", OPERATIONS)
@pytest.mark.parametrize(
    "query", ["colour=red", "colour=", "colour", "Page=1", "%70age%20=1", "é=1"]
)
def test_rule_38_an_unknown_field_is_refused(app: App, path: str, query: str) -> None:
    refused(app.api.get(more(path, query)), "malformed")


@pytest.mark.parametrize(
    "path",
    [
        "/titles?page=1&page=1",
        "/titles?page=1&%70age=1",
        "/titles?page=1&page=",
        "/titles?channel=Channel%20A&channel=Channel%20A",
        "/titles?state=out&state=left",
        "/titles/ti_1/captions?from=1&from=1",
        "/titles/ti_1/captions?to=9&to=9",
        "/titles/ti_1/link?at=1&at=1",
        "/search?q=walk&q=walk",
        "/search?q=walk&q=",
    ],
)
def test_rule_38_a_field_given_twice_is_refused(app: App, path: str) -> None:
    refused(app.api.get(path), "malformed")


@pytest.mark.parametrize("path", OPERATIONS)
def test_rule_38_a_body_is_refused_unless_it_is_empty(app: App, path: str) -> None:
    for body in (b"x", b'{"page": 1}', b"[]", b"null", b"\xff"):
        refused(app.api.request("GET", path, content=body), "malformed")
    for body in (b"", b"{}"):
        assert app.api.request("GET", path, content=body).status_code == 200


@pytest.mark.parametrize(
    "value",
    ["-1", "%2B1", "1.0", "1e1", "0x1", "1_0", "%201", "1%20", "1%0A", "", "a", "%C2%B2", "%D9%A1",
     "%EF%BC%91", "1000000000", "0000000001", "9" * 5000],
)  # fmt: skip
def test_rule_38_numbers_are_nine_plain_digits_at_most(app: App, value: str) -> None:
    for path in (
        "/titles?page=",
        "/titles?min_seconds=",
        "/titles?max_seconds=",
        "/search?q=walk&page=",
        "/titles/ti_1/captions?from=",
        "/titles/ti_1/captions?to=",
        "/titles/ti_1/link?at=",
    ):
        refused(app.api.get(path + value), "malformed")


def test_rule_38_nine_digits_are_fine(app: App) -> None:
    assert read(app, "/titles", page=999_999_999) == {"titles": [], "more": False}
    assert read(app, "/titles", min_seconds=999_999_999)["titles"] == []
    assert len(read(app, "/titles", max_seconds=999_999_999)["titles"]) == 5


@pytest.mark.parametrize("start", ["/search?q=", "/titles?channel=", "/titles?", "/titles/"])
def test_rule_38_an_address_must_be_utf_8(real: App, start: str) -> None:
    for text in ("%FF", "%E9", "%C3", "%ED%A0%BD", "%C0%AF", "a%80b"):
        answer, body = sent(real, start + text)
        assert (answer.status, json.loads(body)["error"]["code"]) == (400, "malformed"), text


@pytest.mark.parametrize(
    "body",
    [
        b'{"name": "come_out", "title": "\\ud800"}',
        b'{"name": "\\ud800", "title": "ti_3"}',
        b'{"name": "come_out", "title": "\xff"}',
        b'{"name": "come_out", "title": "ti_3", "\\udc00": 1}',
        b'{"name": "come_out", "title": "ti_3", "at": 5}',
        b'{"name": "come_out"}',
        b'{"name": "watch", "title": "ti_1"}',
        b'{"name": "watch", "title": "ti_1", "at": null}',
        b'{"name": "watch", "title": "ti_1", "at": 5.5}',
        b'{"name": "watch", "title": 1, "at": 5}',
        b'{"name": "expire_tokens", "title": "ti_1"}',
        b'{"title": "ti_1"}',
        b"{",
        b"[]",
        b"",
    ],
)
def test_rule_38_bad_bodies_of_the_controls(app: App, body: bytes) -> None:
    answer = app.controls.post(
        "/happen", content=body, headers={"Content-Type": "application/json"}
    )
    refused(answer, "malformed")
    assert app.changes() == []
    assert app.api.get("/titles").status_code == 200


def test_rule_38_unknown_fields_of_the_controls(app: App) -> None:
    for method, path in (("GET", "/changes"), ("GET", "/health"), ("POST", "/reset")):
        refused(app.controls.request(method, f"{path}?x=1"), "malformed")
    now = "2027-03-23T08:00:00Z"
    refused(app.controls.put("/time", json={"now": now, "x": 1}), "malformed")
    refused(app.controls.put("/time?x=1", json={"now": now}), "malformed")
    assert app.controls.get("/health").json() == {"now": "2027-03-22T08:00:00Z"}


@pytest.mark.parametrize(
    "target",
    [
        "//titles",
        "/titles/",
        "/titles//",
        "/x/../titles",
        "/./titles",
        "/titles/../titles",
        "/titles/ti_1/",
        "/titles//ti_1",
        "/titles/ti_1/../ti_2",
        "/titles/ti_1/captions/",
        "/titles/ti_1/link/..",
        "/Titles",
        "/titles/TI_1",
        "/titles/ti_01",
        "/titles/ti_1%20",
        "/titles/ti_1%00",
        "/titles/%2E%2E",
        "/search/?q=walk",
        "/series/",
        "/continue/",
        "/titles.json",
        "/",
        "/media",
        "/media/",
        "/watch/ti_1",
        "/docs",
        "/redoc",
    ],
)
def test_rule_39_paths_are_matched_as_they_are_written(real: App, target: str) -> None:
    answer, body = sent(real, target)
    assert (answer.status, json.loads(body)["error"]["code"]) == (404, "not_found")


@pytest.mark.parametrize(
    "target",
    ["/titles%2Fti_1", "/titles/ti_1%2Fcaptions", "/titles/ti_1%2Flink", "/titles%2fti_1%2flink"],
)
def test_rule_39_an_encoded_slash_is_not_a_slash(real: App, target: str) -> None:
    answer, body = sent(real, target)
    assert answer.status == 404, body
    assert json.loads(body)["error"]["code"] == "not_found"


def test_rule_39_an_encoded_slash_before_a_signed_file(real: App) -> None:
    until = int(real.clock.at) + 60
    assert sent(real, signed("ti_1.mp4", until))[0].status == 200
    answer, _ = sent(real, signed("ti_1.mp4", until).replace("/media/", "/media%2F"))
    assert answer.status == 404


@pytest.mark.parametrize(
    "name",
    [
        "../data/lantern.json",
        "..%2Fdata%2Flantern.json",
        "%2e%2e%2fdata%2flantern.json",
        "..%5Cdata%5Clantern.json",
        "....//data/lantern.json",
        "%2Fetc%2Fpasswd",
        "/etc/passwd",
        "radiator.mp4",
        "..%2Fmedia%2Fradiator.mp4",
        "ti_1.mp4%00",
        "ti_1.mp4%2F..%2Fti_2.mp4",
    ],
)
def test_no_path_from_outside_reaches_the_disk(real: App, name: str) -> None:
    """Also with a signature that fits the name as it is written."""
    until = int(real.clock.at) + 60
    for target in (f"/media/{name}", signed(name, until)):
        answer, body = sent(real, target)
        assert answer.status in (400, 403, 404), target
        assert set(json.loads(body)) == {"error"}


@pytest.mark.parametrize("method", ["POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"])
@pytest.mark.parametrize("path", OPERATIONS)
def test_rule_39_a_method_that_a_path_does_not_have(app: App, path: str, method: str) -> None:
    answer = app.api.request(method, path)
    assert answer.status_code == 405
    if method != "HEAD":
        assert answer.json()["error"]["code"] == "malformed"


@pytest.mark.parametrize("method", ["PUT", "PATCH", "DELETE", "OPTIONS"])
def test_rule_39_a_film_is_only_read(app: App, method: str) -> None:
    answer = app.bare.request(method, app.link("ti_1")["media_url"])
    assert (answer.status_code, answer.json()["error"]["code"]) == (405, "malformed")


@pytest.mark.parametrize(
    ("path", "code"),
    [
        ("/titles/ti_99/captions?from=a", "malformed"),
        ("/titles/ti_99/link?x=1", "malformed"),
        ("/titles/ti_3/link?at=-1", "malformed"),
        ("/titles/ti_99/link?at=500", "not_found"),
        ("/titles/ti_99/captions?from=5&to=5", "not_found"),
        ("/titles/ti_3/link?at=500", "not_out_yet"),
        ("/titles/ti_4/link?at=500", "has_left"),
        ("/titles/ti_3/captions?from=5&to=5", "not_out_yet"),
        ("/titles/ti_4/captions?from=500", "has_left"),
        ("/titles/ti_1/captions?from=500", "bad_range"),
        ("/titles?min_seconds=9&max_seconds=8&page=a", "malformed"),
        ("/search?q=...&page=0", "malformed"),
    ],
)
def test_rule_40_what_is_checked_first(app: App, path: str, code: str) -> None:
    assert STATUS[code]
    refused(app.bare.get(path), "not_signed_in")
    refused(app.api.get(path), code)


def test_every_error_in_the_api_file_has_the_one_form(app: App) -> None:
    """Errors: "Every error is" that form, so the API file must promise no other."""
    paths = app.bare.get("/openapi.json").json()["paths"]
    other = {
        (path, status)
        for path, methods in paths.items()
        for status, answer in methods["get"]["responses"].items()
        if status != "200"
        and answer["content"]["application/json"]["schema"]["$ref"] != "#/components/schemas/Error"
    }
    assert other == set()
