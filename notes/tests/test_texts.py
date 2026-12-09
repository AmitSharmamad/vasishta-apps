"""The inner parts that read a text: links, places and search words."""

import pytest

from app.errors import Refused
from app.texts import appended, fold, links, places, replaced, words


@pytest.mark.parametrize(
    ("text", "found"),
    [
        ("", ()),
        ("See [[pg_2]] and [[pg_1]], then [[pg_2]] again", ("pg_2", "pg_1")),
        ("[[pg_1]][[pg_2]]", ("pg_1", "pg_2")),
        ("[[[pg_1]]]", ("pg_1",)),
        ("`[[pg_1]]`", ("pg_1",)),
        ("[[Groceries]] [pg_1] [[ pg_1]]", ()),
        ("[[pg_1", ()),
        ("[[pg_1\n]] [[pg_2]]", ("pg_2",)),
        ("[[pg_1]", ()),
        ("[[pg_]] [[pg_x y]]", ("pg_", "pg_x y")),
        ("[[pg_1 [[pg_2]]", ("pg_1 [[pg_2",)),
    ],
)
def test_links(text: str, found: tuple[str, ...]) -> None:
    assert links(text) == found


def test_places_that_overlap_are_counted() -> None:
    assert [places("aaa", one) for one in ("a", "aa", "aaa", "b")] == [3, 2, 1, 0]


def test_a_piece_is_replaced_only_when_it_stands_once() -> None:
    assert replaced("one\ntwo", "e\nt", "") == "onwo"
    for text, code in (("one", "no_match"), ("two two", "many_matches"), ("TWO", "no_match")):
        with pytest.raises(Refused) as caught:
            replaced(text, "two", "2")
        assert caught.value.code == code


def test_an_append_starts_on_a_new_line() -> None:
    assert [appended(one, "b") for one in ("", "a", "a\n", "a\n\n")] == [
        "b",
        "a\nb",
        "a\nb",
        "a\n\nb",
    ]


def test_capitals_and_accents_fold_away() -> None:
    assert fold("ATLÂNTICO Inês Straße") == "atlantico ines strasse"
    assert words("  Inês\tworkshop ") == ["ines", "workshop"]
    assert words(" ́ ") == []
