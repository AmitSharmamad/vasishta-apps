"""What is inside a text: the links, the places of a piece of it, and the words of a search."""

import unicodedata

from app.errors import Refused

OPEN, CLOSE = "[[", "]]"
LINK = OPEN + "pg_"


def lines(text: str) -> list[str]:
    """The text cut at its line breaks: \\n, \\r, or the two together."""
    return text.replace("\r\n", "\n").replace("\r", "\n").split("\n")


def links(text: str) -> tuple[str, ...]:
    """The ids linked to, each once, in the order they first stand in the text (4)."""
    found: dict[str, None] = {}
    for line in lines(text):
        start = line.find(LINK)
        while start >= 0:
            end = line.find(CLOSE, start)
            if end < 0:
                break
            found[line[start + len(OPEN) : end]] = None
            start = line.find(LINK, end)
    return tuple(found)


def places(text: str, piece: str) -> int:
    """How often the piece stands in the text, places that overlap included."""
    count, at = 0, text.find(piece)
    while at >= 0:
        count, at = count + 1, text.find(piece, at + 1)
    return count


def replaced(text: str, old: str, new: str) -> str:
    count = places(text, old)
    if count == 0:
        message = "the text does not hold `old`; read the page and copy the piece exactly"
        raise Refused("no_match", message, {"count": 0})
    if count > 1:
        message = f"`old` stands {count} times in the text; give a longer piece that stands once"
        raise Refused("many_matches", message, {"count": count})
    return text.replace(old, new)


def appended(text: str, more: str) -> str:
    return text + more if text == "" or text.endswith("\n") else f"{text}\n{more}"


def fold(text: str) -> str:
    """The text with no capitals and no accents, in whole characters, as a search compares it."""
    parts = unicodedata.normalize("NFD", text.casefold())
    bare = "".join(one for one in parts if not unicodedata.combining(one))
    return unicodedata.normalize("NFC", bare)


def words(q: str) -> list[str]:
    return [word for word in (fold(one) for one in q.split()) if word]
