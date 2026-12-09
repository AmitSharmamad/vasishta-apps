"""Rules 12 to 18: the file's bytes, held against the file itself, and the captions as WebVTT."""

import copy
import os
import random
from html import unescape
from itertools import pairwise
from pathlib import Path
from typing import Any

import pytest
from calls import signed
from conftest import BYTES, HERE, SMALL, App, code_of, said, started, title

ONE = BYTES["one.mp4"]
SIZE = len(ONE)


def cues(text: str) -> list[dict[str, Any]]:
    """A WebVTT file read by its own rules: blocks between blank lines, lines by CR, LF or both."""
    lines = text.replace("\r\n", "\n").replace("\r", "\n").replace("\0", "�")
    head, *blocks = [one for one in lines.split("\n\n") if one.strip("\n")]
    assert head.strip("\n") == "WEBVTT"
    found = []
    for block in blocks:
        times, *spoken = block.strip("\n").split("\n")
        start, arrow, end = times.split(" ")
        assert arrow == "-->"
        shown = "\n".join(spoken)
        assert "<" not in shown
        assert "-->" not in shown
        found.append({"start": second(start), "end": second(end), "text": unescape(shown)})
    return found


def second(time: str) -> int:
    clock, part = time.split(".")
    hours, minutes, seconds = clock.split(":")
    assert (len(part), len(minutes), len(seconds), int(part)) == (3, 2, 2, 0)
    assert int(minutes) < 60
    assert int(seconds) < 60
    return int(hours) * 3600 + int(minutes) * 60 + int(seconds)


def test_rule_12_the_whole_file_and_its_headers(app: App) -> None:
    talk = BYTES["talk.m4a"]
    for title_id, body, kind in (("ti_1", ONE, "video/mp4"), ("ti_5", talk, "audio/mp4")):
        answer = app.play(title_id)
        assert (answer.status_code, answer.content) == (200, body)
        assert answer.headers["content-length"] == str(len(body))
        assert answer.headers["content-type"] == kind
        assert answer.headers["accept-ranges"] == "bytes"
        assert answer.headers["cache-control"] == "no-store"
        assert "content-range" not in answer.headers
        tag = answer.headers["etag"]
        assert tag[0] == tag[-1] == '"'
        assert len(tag) > 2


def test_rule_12_the_etag_follows_the_content_alone(tmp_path: Path, media: Path) -> None:
    def tag() -> str:
        with started(tmp_path / "kept.db", media, copy.deepcopy(SMALL), "http://x") as app:
            found: str = app.play("ti_1").headers["etag"]
            return found

    file = media / "one.mp4"
    before, when = tag(), file.stat()
    os.utime(file, (1, 1))
    assert tag() == before
    file.write_bytes(b"O" + ONE[1:])
    os.utime(file, ns=(when.st_atime_ns, when.st_mtime_ns))
    assert tag() != before


@pytest.mark.parametrize(
    ("asked", "first", "last"),
    [
        ("0-0", 0, 0),
        ("0-", 0, SIZE - 1),
        (f"0-{SIZE - 2}", 0, SIZE - 2),
        (f"0-{SIZE - 1}", 0, SIZE - 1),
        (f"0-{SIZE}", 0, SIZE - 1),
        (f"5-{'9' * 30}", 5, SIZE - 1),
        (f"{SIZE - 1}-", SIZE - 1, SIZE - 1),
        (f"{SIZE - 1}-{SIZE - 1}", SIZE - 1, SIZE - 1),
        (f"{SIZE - 1}-{SIZE + 5}", SIZE - 1, SIZE - 1),
        ("65535-65536", 65535, 65536),
        ("-1", SIZE - 1, SIZE - 1),
        (f"-{SIZE - 1}", 1, SIZE - 1),
        (f"-{SIZE}", 0, SIZE - 1),
        (f"-{SIZE + 1}", 0, SIZE - 1),
        (f"-{'9' * 30}", 0, SIZE - 1),
    ],
)
def test_rule_13_a_range_gives_its_bytes(app: App, asked: str, first: int, last: int) -> None:
    answer = app.play("ti_1", range=f"bytes={asked}")
    assert (answer.status_code, answer.content) == (206, ONE[first : last + 1])
    assert answer.headers["content-range"] == f"bytes {first}-{last}/{SIZE}"
    assert answer.headers["content-length"] == str(last + 1 - first)
    assert answer.headers["content-type"] == "video/mp4"


@pytest.mark.parametrize(
    "asked", [f"{SIZE}-", f"{SIZE}-{SIZE}", f"{SIZE}-{SIZE + 9}", f"{'9' * 30}-", "-0"]
)
def test_rule_14_a_range_outside_the_file(app: App, asked: str) -> None:
    answer = app.play("ti_1", range=f"bytes={asked}")
    assert code_of(answer) == (416, "bad_range")
    assert answer.headers["content-range"] == f"bytes */{SIZE}"


@pytest.mark.parametrize(
    "header",
    [
        "",
        "bytes",
        "bytes=",
        "bytes=-",
        "bytes=5",
        "bytes=a-b",
        "bytes=0x1-5",
        "bytes=1.0-5",
        "bytes=-1-5",
        "bytes=--5",
        "bytes=+1-5",
        "bytes=1-5-9",
        "bytes=1 - 5",
        "bytes=5-4",
        "bytes=1-0",
        "bytes=0-0,2-3",
        "bytes=0-0, -1",
        "bytes:0-4",
        "items=0-4",
        "seconds=0-4",
        "none",
        "0-4",
    ],
)
def test_rule_15_any_other_range_is_ignored(app: App, header: str) -> None:
    answer = app.play("ti_1", range=header)
    assert (answer.status_code, answer.content) == (200, ONE)
    assert "content-range" not in answer.headers


@pytest.mark.parametrize(
    "header", ["BYTES=1-4", "Bytes=1-4", "bytes= 1-4", "bytes=1-4 ", "bytes=  1-4  "]
)
def test_rule_15_capitals_and_spaces_around_are_fine(app: App, header: str) -> None:
    answer = app.play("ti_1", range=header)
    assert (answer.status_code, answer.content) == (206, ONE[1:5])


def test_rule_15_two_range_headers_ask_for_several_ranges(app: App) -> None:
    twice = [("Range", "bytes=0-4"), ("Range", "bytes=10-14")]
    answer = app.bare.get(app.link("ti_1")["media_url"], headers=twice)
    assert (answer.status_code, answer.content) == (200, ONE)


def test_rule_16_a_range_counts_only_for_the_same_etag(app: App) -> None:
    tag = app.play("ti_1").headers["etag"]
    same = app.play("ti_1", range="bytes=3-9", if_range=tag)
    assert (same.status_code, same.content) == (206, ONE[3:10])
    assert code_of(app.play("ti_1", range=f"bytes={SIZE}-", if_range=tag)) == (416, "bad_range")
    other_file = app.play("ti_2").headers["etag"]
    for value in (
        other_file,
        tag.strip('"'),
        f"W/{tag}",
        f"{tag}, {tag}",
        tag.swapcase() if tag.swapcase() != tag else '"no"',
        "*",
        "",
        "Tue, 09 Dec 2036 00:00:00 GMT",
    ):
        for asked in ("bytes=3-9", f"bytes={SIZE}-"):
            answer = app.play("ti_1", range=asked, if_range=value)
            assert (answer.status_code, answer.content) == (200, ONE), value
    assert app.play("ti_1", if_range=tag).status_code == 200


@pytest.mark.parametrize("header", [None, "bytes=0-4", "bytes=99999999-", "bytes=-0", "x=1"])
def test_rule_17_head_gives_the_headers_of_the_whole_file(app: App, header: str | None) -> None:
    whole = app.play("ti_1")
    url = app.link("ti_1")["media_url"]
    head = app.bare.head(url, headers={"Range": header} if header else {})
    assert (head.status_code, head.content) == (200, b"")
    assert dict(head.headers) == dict(whole.headers)


def test_rule_17_head_of_an_address_that_does_not_open(app: App) -> None:
    now = int(app.clock.at)
    for target, status in (
        (signed("ti_1.mp4", now), 403),
        (signed("ti_99.mp4", now + 1), 404),
        (signed("ti_3.mp4", now + 1), 409),
        (signed("ti_4.mp4", now + 1), 410),
        (f"{signed('ti_1.mp4', now + 1)}&x=1", 400),
    ):
        answer = app.bare.head(target)
        assert (answer.status_code, answer.content) == (status, b""), target


def test_rule_18_captions_come_whole_with_their_headers(app: App) -> None:
    url = app.link("ti_1")["captions_url"]
    answer = app.bare.get(url)
    assert answer.headers["content-type"].lower().replace(" ", "") == "text/vtt;charset=utf-8"
    assert answer.headers["cache-control"] == "no-store"
    assert cues(answer.content.decode()) == SMALL["titles"][0]["captions"]
    for asked in ("bytes=0-4", "bytes=99999999-"):
        part = app.bare.get(url, headers={"Range": asked})
        assert (part.status_code, part.content) == (200, answer.content)
    without = app.bare.get(app.link("ti_2")["captions_url"])
    assert (without.status_code, cues(without.text)) == (200, [])


@pytest.mark.parametrize(
    "text",
    [
        "a & b",
        "&amp; &lt; &gt; &nbsp;",
        "<i>x</i> <00:00:01.000>",
        "1 --> 2",
        "00:00:01.000 --> 00:00:02.000",
        "NOTE this",
        "WEBVTT",
        "„Größe“ 猫 🐈",
    ],
)
def test_rule_18_any_text_reads_back_as_it_was(app: App, text: str) -> None:
    spoken = said((0, 1, text), (1, 100, "next"))
    app.reset(titles=[title(1, "One", "one.mp4", captions=spoken)], series=[])
    assert cues(app.bare.get(app.link("ti_1")["captions_url"]).content.decode()) == spoken


@pytest.mark.parametrize(
    "text",
    [
        "a\n\nb",
        "a\nb",
        "a\rb",
        "a\r\n\r\nb",
        "",
        " ",
        "a\0b",
        "\n",
        "a\u2028b",
        "a\u0085b",
        "a\u200fb",
    ],
)
def test_rule_18_a_text_that_a_cue_cannot_hold_does_not_break_the_captions(
    app: App, text: str
) -> None:
    """The data may be refused; taken, each caption must still be one cue that reads the same."""
    spoken = said((0, 1, text), (1, 100, "next"))
    one = title(1, "One", "one.mp4", captions=spoken)
    answer = app.controls.post("/reset", json={**SMALL, "titles": [one], "series": []})
    if answer.status_code == 200:
        assert cues(app.bare.get(app.link("ti_1")["captions_url"]).content.decode()) == spoken
    else:
        assert code_of(answer) == (400, "malformed")


def test_rule_18_times_over_an_hour(app: App) -> None:
    spoken = said(
        (0, 59, "a"), (59, 60, "b"), (60, 3599, "c"), (3599, 3600, "d"), (3600, 360_000, "e")
    )
    app.reset(titles=[title(1, "One", "one.mp4", seconds=360_000, captions=spoken)], series=[])
    assert cues(app.bare.get(app.link("ti_1")["captions_url"]).text) == spoken


def test_always_7_random_ranges_that_cover_a_real_film_are_the_film(real: App) -> None:
    body = (HERE / "media/radiator.mp4").read_bytes()
    url = real.link("ti_1")["media_url"]
    dice = random.Random(7)
    cuts = sorted({0, len(body), *(dice.randrange(1, len(body)) for _ in range(60))})
    parts = list(pairwise(cuts))
    dice.shuffle(parts)
    found = bytearray(len(body))
    for first, end in parts:
        answer = real.bare.get(url, headers={"Range": f"bytes={first}-{end - 1}"})
        assert answer.status_code == 206
        assert len(answer.content) == end - first
        found[first:end] = answer.content
    assert bytes(found) == body


def test_random_ranges_against_the_bytes(app: App) -> None:
    body = bytes(range(256))
    url = app.link("ti_5")["media_url"]
    dice = random.Random(13)
    for _ in range(2000):
        first = dice.choice(["", str(dice.randrange(0, 300))])
        last = dice.choice(["", str(dice.randrange(0, 300))])
        answer = app.bare.get(url, headers={"Range": f"bytes={first}-{last}"})
        got = (answer.status_code, answer.content if answer.is_success else b"")
        assert got == expected(body, first, last), (first, last)


def expected(body: bytes, first: str, last: str) -> tuple[int, bytes]:
    """Rules 13 to 15 for one range of these bytes."""
    if not first and not last:
        return 200, body
    if not first:
        return (206, body[-int(last) :]) if int(last) else (416, b"")
    if last and int(last) < int(first):
        return 200, body
    if int(first) >= len(body):
        return 416, b""
    return 206, body[int(first) : int(last) + 1 if last else len(body)]
