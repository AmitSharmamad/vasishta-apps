"""The inner parts alone: working days, insurance years, files and the payout sum."""

import base64
from datetime import date

import pytest
from calls import receipt
from conftest import cover
from hypothesis import given
from hypothesis import strategies as some

from app.days import easter, working, working_days_after, years
from app.errors import Refused
from app.files import LARGEST, content_of
from app.payout import worked_out
from app.records import Cover
from app.shapes import NewDocument

DAYS = some.dates(date(2020, 1, 1), date(2040, 1, 1))


@pytest.mark.parametrize(
    "sunday", ["1954-04-18", "1981-04-19", "2000-04-23", "2024-03-31", "2027-03-28", "2038-04-25"]
)
def test_easter(sunday: str) -> None:
    assert easter(int(sunday.split("-")[0])).isoformat() == sunday


@pytest.mark.parametrize(
    ("day", "count", "then"),
    [
        ("2027-02-20", 3, "2027-02-24"),
        ("2027-03-04", 3, "2027-03-09"),
        ("2027-03-25", 1, "2027-03-30"),
        ("2027-03-15", 10, "2027-03-31"),
        ("2026-12-24", 1, "2026-12-28"),
        ("2026-12-31", 1, "2027-01-04"),
    ],
)
def test_working_days_after(day: str, count: int, then: str) -> None:
    assert working_days_after(date.fromisoformat(day), count).isoformat() == then


@given(DAYS, some.integers(1, 20))
def test_working_days_are_counted_without_the_first(day: date, count: int) -> None:
    then = working_days_after(day, count)
    between = range(day.toordinal() + 1, then.toordinal() + 1)
    assert working(then)
    assert sum(working(date.fromordinal(one)) for one in between) == count


def test_a_year_ends_the_day_before_the_next_or_with_the_policy() -> None:
    assert years(date(2025, 3, 1), date(2026, 5, 31)) == [
        (date(2025, 3, 1), date(2026, 2, 28)),
        (date(2026, 3, 1), date(2026, 5, 31)),
    ]


def document(file_name: str, **content: str) -> NewDocument:
    return NewDocument.model_validate({"kind": "photo", "file_name": file_name, **content})


def coded(content: bytes) -> str:
    return base64.b64encode(content).decode()


def test_a_file_is_what_its_name_says() -> None:
    assert content_of(document("A.TXT", text="Straße")) == "Straße".encode()
    assert content_of(document("a.pdf", base64=coded(b"%PDF-1.7"))) == b"%PDF-1.7"
    assert content_of(document("a.txt", text="x" * LARGEST))


@pytest.mark.parametrize(
    "wrong",
    [
        document("a.txt"),
        document("a.txt", text="a", base64=coded(b"a")),
        document("a.txt", text=" \n"),
        document("a.txt", text=""),
        document("a.txt", text="x" * (LARGEST + 1)),
        document("a.txt", base64=coded(b"\xff\xfe")),
        document("a.pdf", text="%PDF-1.7"),
        document("a.pdf", base64=coded(b"PDF")),
        document("a.png", base64=coded(b"\xff\xd8\xff")),
        document("a.jpg", base64="not base64!"),
        document("a.jpg", base64=coded(b"\xff\xd8\xff") + "\n"),
        document("a.docx", base64=coded(b"PK")),
        document("a.txt", text="a").model_copy(update={"amount_cents": 1}),
        NewDocument.model_validate({**receipt(1), "amount_cents": None}),
    ],
)
def test_a_file_that_is_not_is_refused(wrong: NewDocument) -> None:
    with pytest.raises(Refused) as error:
        content_of(wrong)
    assert error.value.code == "bad_document"


@pytest.mark.parametrize(
    ("claimed", "receipts", "left", "counted", "payout"),
    [
        (33900, 33900, 42900, 33900, 28900),
        (50000, 48000, 9000, 9000, 4000),
        (50000, 48000, 60000, 40000, 35000),
        (5001, 9000, 60000, 5001, 1),
        (5000, 5000, 60000, 5000, 0),
        (9000, 9000, 0, 0, 0),
    ],
)
def test_the_sum(claimed: int, receipts: int, left: int, counted: int, payout: int) -> None:
    worked = worked_out(claimed, receipts, Cover.model_validate(cover("plain")), left)
    assert (worked.counted_cents, worked.payout_cents) == (counted, payout)
