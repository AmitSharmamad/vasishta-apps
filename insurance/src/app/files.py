"""A document's file: its content, taken from the request and checked against its name (17-20)."""

import base64
import binascii

from app.errors import Refused
from app.shapes import NewDocument

LARGEST = 2_000_000
#: How a file of each kind starts; a text has no such sign.
SIGNS = {
    ".pdf": b"%PDF-",
    ".jpg": b"\xff\xd8\xff",
    ".jpeg": b"\xff\xd8\xff",
    ".png": b"\x89PNG\r\n\x1a\n",
    ".txt": b"",
}


def bad(message: str) -> Refused:
    return Refused("bad_document", message)


def decoded(given: NewDocument, ending: str) -> bytes:
    if given.text is not None and given.base64 is None:
        if ending != ".txt":
            raise bad(f"text is only for a .txt file; give the {ending} file in base64")
        return given.text.encode()
    if given.base64 is not None and given.text is None:
        try:
            return base64.b64decode(given.base64, validate=True)
        except (binascii.Error, ValueError) as error:
            message = "base64 can't be decoded; use the standard alphabet, padding, no line breaks"
            raise bad(message) from error
    raise bad("give the content in exactly one of text and base64")


def readable(content: bytes) -> bool:
    try:
        return bool(content.decode().strip())
    except UnicodeDecodeError:
        return False


def content_of(given: NewDocument) -> bytes:
    if given.kind == "receipt" and given.amount_cents is None:
        raise bad("a receipt needs amount_cents, its total in cents")
    if given.kind != "receipt" and given.amount_cents is not None:
        raise bad(f"only a receipt has amount_cents; leave it out for a {given.kind}")
    ending = next((one for one in SIGNS if given.file_name.lower().endswith(one)), None)
    if ending is None:
        raise bad(f"file_name must end with one of {', '.join(SIGNS)}")
    content = decoded(given, ending)
    if not 1 <= len(content) <= LARGEST:
        raise bad(f"the file has {len(content)} bytes; it must have 1 to {LARGEST}")
    if not content.startswith(SIGNS[ending]) or (ending == ".txt" and not readable(content)):
        raise bad(f"the content of '{given.file_name}' is not a {ending} file")
    return content
