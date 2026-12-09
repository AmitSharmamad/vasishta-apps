"""What a reader is shown of the notes. Nothing here changes a page."""

from collections.abc import Callable, Iterable

from app.book import Book
from app.errors import Refused
from app.pages import Page, Record, Version, number
from app.texts import fold, lines, words
from app.times import shown

LISTED = 50
FOUND = 20
LONGEST_LINE = 200


def path(book: Book, page: Page) -> list[str]:
    return [one.title for one in book.above(page)]


def whole(book: Book, page: Page) -> Record:
    """A page with everything around it, as it all is now (7, 8, 34)."""
    linked = [book.pages[one] for one in page.links]
    back = [one for one in book.pages.values() if page.id in one.links and one.deleted_at is None]
    return {
        **line(book, page),
        "text": page.text,
        "version": page.version,
        "subpages": [
            {"id": one.id, "title": one.title} for one in book.children(page.id, page.deleted_with)
        ],
        "links": [{**brief(book, one), "deleted": one.deleted_at is not None} for one in linked],
        "backlinks": [brief(book, one) for one in sorted(back, key=lambda one: one.order)],
        "created_at": shown(page.created_at),
        "deleted_at": page.deleted_at and shown(page.deleted_at),
        "deleted_with": page.deleted_with,
    }


def brief(book: Book, page: Page) -> Record:
    return {"id": page.id, "title": page.title, "path": path(book, page)}


def line(book: Book, page: Page) -> Record:
    return {
        **brief(book, page),
        "parent_id": page.parent_id,
        "position": page.position,
        "edited_at": shown(page.edited_at),
    }


def gone(book: Book, page: Page) -> Record:
    assert page.deleted_at is not None
    return {
        **brief(book, page),
        "deleted_at": shown(page.deleted_at),
        "deleted_with": page.deleted_with,
    }


def saved(version: Version) -> Record:
    return {
        "page_id": version.page_id,
        "number": version.number,
        "title": version.title,
        "saved_at": shown(version.saved_at),
        "restored_from": version.restored_from,
    }


def paged[One](
    name: str, found: Iterable[One], page: int, size: int, show: Callable[[One], Record]
) -> Record:
    """One page of a list, and whether there are others after it (41)."""
    every = list(found)
    first = (page - 1) * size
    return {
        name: [show(one) for one in every[first : first + size]],
        "page": page,
        "more": len(every) > first + size,
    }


def tree(book: Book, under: str | None, page: int) -> Record:
    if under is None:
        found = [one for top in book.children(None) for one in (top, *book.below(top))]
    else:
        found = list(book.below(book.named(under)))
    return paged("pages", found, page, LISTED, lambda one: line(book, one))


def deleted(book: Book, page: int) -> Record:
    found = [(one.deleted_at, one) for one in book.pages.values() if one.deleted_at is not None]
    found.sort(key=lambda pair: (-pair[0].timestamp(), number(pair[1].id)))
    return paged("pages", found, page, LISTED, lambda pair: gone(book, pair[1]))


def history(book: Book, page_id: str, page: int) -> Record:
    newest = book.get(page_id).version
    found = [book.version(page_id, count) for count in range(newest, 0, -1)]
    return paged("versions", found, page, LISTED, saved)


def search(book: Book, q: str, page: int) -> Record:
    """Pages with every word in the title first, then the latest edited (37 to 40)."""
    wanted = words(q)
    if not wanted:
        raise Refused("malformed", "q: give at least one word to look for")
    found = []
    for one in book.pages.values():
        title, text = fold(one.title), fold(one.text)
        if one.deleted_at is None and all(word in title or word in text for word in wanted):
            titled = all(word in title for word in wanted)
            found.append(((not titled, -one.edited_at.timestamp(), number(one.id)), one))
    found.sort(key=lambda pair: pair[0])
    return paged("pages", found, page, FOUND, lambda pair: hit(book, pair[1], wanted))


def hit(book: Book, page: Page, wanted: list[str]) -> Record:
    found = (
        one[:LONGEST_LINE] for one in lines(page.text) if any(word in fold(one) for word in wanted)
    )
    return {**line(book, page), "line": next(found, None)}
