"""Links and what they open: signatures, 24 hours, what is out, and bytes over HTTP."""

import socket
from urllib.parse import urlsplit

from conftest import BYTES, App, code_of

ONE = BYTES["one.mp4"]


def test_a_link_lasts_24_hours_of_the_real_clock(app: App) -> None:
    link = app.link("ti_1")
    app.clock.at += 86_399
    app.happen("revoke_sign_in").raise_for_status()
    app.time("2027-03-29T09:00:00Z").raise_for_status()
    assert app.bare.get(link["media_url"]).status_code == 200
    app.clock.at += 1
    for url in (link["media_url"], link["captions_url"]):
        assert code_of(app.bare.get(url)) == (403, "link_expired")


def test_a_changed_link_is_refused(app: App) -> None:
    url = app.link("ti_1")["media_url"]
    start, signature = url.split("&signature=")
    until = start.split("until=")[1]
    changed = [
        url.replace("ti_1.", "ti_2."),
        url.replace("ti_1.mp4", "ti_1.vtt"),
        url.replace("ti_1.mp4", "ti_99.mp4"),
        url.replace(until, str(int(until) + 1)),
        url.replace(until, f"0{until}"),
        url.replace(signature, signature.upper()),
        url.replace(signature, "é"),
        start,
        url.split("?")[0],
    ]
    for one in changed:
        assert code_of(app.bare.get(one)) == (403, "bad_link"), one
        assert code_of(app.api.get(one)) == (403, "bad_link"), one
    assert code_of(app.bare.get(f"{url}&x=1")) == (400, "malformed")
    assert code_of(app.bare.get(f"{url}&until={until}")) == (400, "malformed")
    assert code_of(app.bare.put(url)) == (405, "malformed")


def test_an_open_film_is_cut_off_when_it_leaves(app: App) -> None:
    link = app.link("ti_5")
    app.time("2027-03-30T11:59:59Z").raise_for_status()
    assert app.bare.get(link["media_url"], headers={"Range": "bytes=0-1"}).status_code == 206
    app.time("2027-03-30T12:00:00Z").raise_for_status()
    for url in (link["media_url"], link["captions_url"]):
        assert code_of(app.bare.get(url, headers={"Range": "bytes=2-"})) == (410, "has_left")
    assert code_of(app.api.get("/titles/ti_5/link")) == (410, "has_left")


def test_a_coming_title_plays_from_its_moment_on(app: App) -> None:
    app.time("2027-04-01T15:59:59Z").raise_for_status()
    answer = app.api.get("/titles/ti_3/link")
    assert code_of(answer) == (409, "not_out_yet")
    assert answer.json()["error"]["details"] == {"out_at": "2027-04-01T18:00:00+02:00"}
    app.time("2027-04-01T16:00:00Z").raise_for_status()
    assert app.play("ti_3").content == BYTES["three.mp4"]


def test_a_link_to_a_title_that_a_reset_took_away(app: App) -> None:
    url = app.link("ti_5")["media_url"]
    app.reset(titles=[], series=[])
    assert code_of(app.bare.get(url)) == (404, "not_found")


def test_the_whole_file_and_parts_of_it(app: App) -> None:
    whole = app.play("ti_1")
    assert (whole.status_code, whole.content) == (200, ONE)
    assert whole.headers["content-type"] == "video/mp4"
    assert whole.headers["accept-ranges"] == "bytes"
    assert whole.headers["cache-control"] == "no-store"
    part = app.play("ti_1", range="bytes=70000-140000")
    assert (part.status_code, part.content) == (206, ONE[70000:140001])
    assert part.headers["content-range"] == f"bytes 70000-140000/{len(ONE)}"
    assert app.play("ti_1", range="bytes=-5").content == ONE[-5:]
    outside = app.play("ti_1", range=f"bytes={len(ONE)}-")
    assert code_of(outside) == (416, "bad_range")
    assert outside.headers["content-range"] == f"bytes */{len(ONE)}"
    assert app.play("ti_5").headers["content-type"] == "audio/mp4"


def test_if_range_and_head(app: App) -> None:
    tag = app.play("ti_1").headers["etag"]
    assert app.play("ti_1", range="bytes=0-4", if_range=tag).status_code == 206
    for other in ('"x"', f"W/{tag}", "Mon, 22 Mar 2027 08:00:00 GMT"):
        answer = app.play("ti_1", range="bytes=0-4", if_range=other)
        assert (answer.status_code, answer.content) == (200, ONE)
    head = app.bare.head(app.link("ti_1")["media_url"], headers={"Range": "bytes=0-4"})
    assert (head.status_code, head.content) == (200, b"")
    assert (head.headers["content-length"], head.headers["etag"]) == (str(len(ONE)), tag)


def raw(app: App, target: str) -> bytes:
    """The whole answer to an address sent as it is, which a client library would tidy first."""
    where = urlsplit(app.link("ti_1")["media_url"])
    headers = f"Host: x\r\nConnection: close\r\nAuthorization: {app.api.headers['authorization']}"
    with socket.create_connection((where.hostname, where.port), 5) as line:
        line.sendall(f"GET {target} HTTP/1.1\r\n{headers}\r\n\r\n".encode())
        return b"".join(iter(lambda: line.recv(4096), b""))


def test_addresses_are_taken_as_they_are_written(real: App) -> None:
    assert raw(real, "/titles").startswith(b"HTTP/1.1 200")
    for target in ("//titles", "/titles/", "/x/../titles", "/media/", "/media/x/../ti_1.mp4"):
        answer = raw(real, target)
        assert answer.startswith(b"HTTP/1.1 404"), target
        assert b'"not_found"' in answer
    for target in ("/media/ê", "/titles?q=ê"):
        answer = raw(real, target)
        assert answer.startswith(b"HTTP/1.1 400"), target
        assert b'"malformed"' in answer
    assert raw(real, "/media/..%5Cdata").startswith(b"HTTP/1.1 403")


def test_a_player_says_where_the_user_stopped(app: App) -> None:
    url = app.link("ti_1")["media_url"]
    assert app.bare.post(f"{url}&at=7").status_code == 204
    assert app.api.get("/titles/ti_1").json()["place"]["at"] == 7
    before = app.api.get("/titles/ti_1").json()
    assert code_of(app.bare.post(url)) == (400, "malformed")
    assert code_of(app.bare.post(f"{url}&at=0")) == (422, "bad_range")
    assert code_of(app.bare.post(f"{url}&at=99999")) == (422, "bad_range")
    other = url.replace("ti_1.", "ti_2.")
    assert code_of(app.bare.post(f"{other}&at=7")) == (403, "bad_link")
    assert app.api.get("/titles/ti_1").json() == before
    app.clock.at += 86_400
    assert code_of(app.bare.post(f"{url}&at=8")) == (403, "link_expired")
