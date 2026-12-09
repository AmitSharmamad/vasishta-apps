"""The hard inner parts alone: words, byte ranges, captions as WebVTT, and times."""

import pytest
from hypothesis import given
from hypothesis import strategies as st

from app.captions import webvtt
from app.ranges import Outside, asked
from app.shapes import Caption
from app.times import day, moment, shown
from app.words import words


@pytest.mark.parametrize(
    ("text", "found"),
    [
        ("Pastéis de NATA", {"pasteis", "de", "nata"}),
        ("Pastéis", {"pasteis"}),
        ("Größe, Soča!", {"grosse", "soca"}),
        ("don't stop-now", {"don", "t", "stop", "now"}),
        ("1.5 bar", {"1", "5", "bar"}),
        ("İstanbul", {"istanbul"}),
        (" . … ", set()),
    ],
)
def test_words(text: str, found: set[str]) -> None:
    assert words(text) == found


@given(st.text())
def test_words_of_words_are_the_same(text: str) -> None:
    assert words(" ".join(words(text))) == words(text)


@pytest.mark.parametrize(
    ("header", "part"),
    [
        (None, None),
        ("bytes=0-0", (0, 0)),
        ("bytes=2-5", (2, 5)),
        ("bytes=2-", (2, 9)),
        ("bytes=2-99", (2, 9)),
        ("bytes=9-", (9, 9)),
        ("bytes=-3", (7, 9)),
        ("bytes=-10", (0, 9)),
        ("bytes=-99", (0, 9)),
        ("BYTES= 2-5 ", (2, 5)),
        ("bytes=5-2", None),
        ("bytes=20-15", None),
        ("bytes=-", None),
        ("bytes=", None),
        ("bytes=3", None),
        ("bytes=a-5", None),
        ("bytes=1-b", None),
        ("bytes=+1-5", None),
        ("bytes=²-5", None),
        ("bytes=--3", None),
        ("bytes=0-1,4-5", None),
        ("bytes=1-" + "9" * 5000, None),
        ("items=0-1", None),
        ("0-1", None),
    ],
)
def test_ranges_of_ten_bytes(header: str | None, part: tuple[int, int] | None) -> None:
    assert asked(header, 10) == part


@pytest.mark.parametrize("header", ["bytes=10-", "bytes=10-12", "bytes=99-", "bytes=-0"])
def test_ranges_with_no_byte_of_the_file(header: str) -> None:
    with pytest.raises(Outside):
        asked(header, 10)


@given(st.binary(min_size=1), st.integers(1, 40))
def test_ranges_put_together_are_the_file(body: bytes, step: int) -> None:
    found = b""
    while len(found) < len(body):
        part = asked(f"bytes={len(found)}-{len(found) + step - 1}", len(body))
        assert part is not None
        found += body[part[0] : part[1] + 1]
    assert found == body


def test_webvtt() -> None:
    captions = [
        Caption(start=0, end=59, text="a & b --> <i>"),
        Caption(start=3599, end=3661, text="„é“"),
    ]
    assert webvtt(captions) == (
        "WEBVTT\n\n"
        "00:00:00.000 --> 00:00:59.000\na &amp; b --&gt; &lt;i&gt;\n\n"
        "00:59:59.000 --> 01:01:01.000\n„é“\n"
    )


def test_the_same_moment_in_every_offset_is_the_same() -> None:
    texts = ("2027-03-22T08:00:00Z", "2027-03-22T09:00:00+01:00", "2027-03-21T22:00:00-10:00")
    assert {shown(moment(text)) for text in texts} == {"2027-03-22T08:00:00Z"}


@pytest.mark.parametrize(
    "text",
    [
        "",
        "now",
        "2027-03-22",
        "2027-03-22T08:00:00",
        "2027-03-22T08:00:00.5Z",
        "0001-01-01T00:00:00+14:00",
        None,
    ],
)
def test_bad_moments(text: object) -> None:
    with pytest.raises(ValueError, match="time"):
        moment(text)


@pytest.mark.parametrize("text", ["2027-02-29", "20270301", "2027-W10-1", 5, "2027-3-1"])
def test_bad_days(text: object) -> None:
    with pytest.raises(ValueError, match="day"):
        day(text)
