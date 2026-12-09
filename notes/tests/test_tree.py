"""The rules of the tree that are hardest to get right, on the book alone, with no database."""

from datetime import UTC, datetime

from app.book import Book


def book(**parents: str | None) -> tuple[Book, dict[str, str]]:
    """A book with a page for each name, under the page of the name it is given."""
    made = Book(datetime(2027, 3, 22, 8, tzinfo=UTC))
    ids: dict[str, str] = {}
    for name, parent in parents.items():
        ids[name] = made.create(name, "", parent and ids[parent], None).id
    return made, ids


def titles(made: Book, parent_id: str | None) -> list[str]:
    found = made.children(parent_id)
    assert [one.position for one in found] == list(range(1, len(found) + 1))
    return [one.title for one in found]


def test_a_subpage_deleted_before_does_not_come_back_with_its_parent() -> None:
    made, ids = book(top=None, a="top", b="top", c="top")
    made.delete(ids["b"])
    assert [one.title for one in made.delete(ids["top"])] == ["top", "a", "c"]
    made.restore(ids["top"])
    assert titles(made, ids["top"]) == ["a", "c"]
    made.restore(ids["b"])
    assert titles(made, ids["top"]) == ["a", "b", "c"]


def test_a_page_whose_parent_is_deleted_comes_back_at_the_top_and_stays_there() -> None:
    made, ids = book(top=None, other=None, a="top", b="top", under="b", c="top")
    made.delete(ids["top"])
    made.restore(ids["b"])
    assert titles(made, None) == ["other", "b"]
    assert titles(made, ids["b"]) == ["under"]
    made.restore(ids["top"])
    assert titles(made, None) == ["top", "other", "b"]
    assert titles(made, ids["top"]) == ["a", "c"]


def test_a_page_moves_within_its_parent_and_to_another() -> None:
    made, ids = book(a=None, b=None, c=None, under="b")
    made.move(ids["a"], None, 2)
    assert titles(made, None) == ["b", "a", "c"]
    made.move(ids["a"], None, 3)
    assert titles(made, None) == ["b", "c", "a"]
    made.move(ids["a"], ids["b"], 1)
    assert titles(made, None) == ["b", "c"]
    assert titles(made, ids["b"]) == ["a", "under"]
