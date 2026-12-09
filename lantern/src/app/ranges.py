"""Which bytes a Range header asks for (13 to 15)."""


class Outside(Exception):
    """The range has no byte of the file."""


def number(text: str) -> int | None:
    """Plain digits only; None for anything else, and for more digits than Python reads."""
    if not (text.isascii() and text.isdigit()):
        return None
    try:
        return int(text)
    except ValueError:
        return None


def asked(header: str | None, size: int) -> tuple[int, int] | None:
    """The first and last byte asked for, both included; None when the whole file is the answer."""
    unit, _, text = (header or "").partition("=")
    if unit.strip().lower() != "bytes":
        return None
    start, dash, end = text.strip().partition("-")
    first, last = number(start), number(end)
    if not dash or (first is None and start) or (last is None and end):
        return None
    if first is None:
        return None if last is None else tail(last, size)
    if last is not None and last < first:
        return None
    if first >= size:
        raise Outside
    return first, size - 1 if last is None else min(last, size - 1)


def tail(count: int, size: int) -> tuple[int, int]:
    if count == 0 or size == 0:
        raise Outside
    return max(size - count, 0), size - 1
