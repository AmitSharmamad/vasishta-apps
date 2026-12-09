"""The words of a text, without regard to capitals and accents (23)."""

from unicodedata import combining, normalize


def plain(text: str) -> str:
    """The text in small letters with no accents."""
    apart = normalize("NFKD", text.casefold())
    return "".join(sign for sign in apart if not combining(sign)).casefold()


def words(text: str) -> set[str]:
    return set("".join(sign if sign.isalnum() else " " for sign in plain(text)).split())
