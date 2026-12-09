"""The folder of films, read once at the start: only files found there are ever opened."""

import hashlib
from collections.abc import AsyncIterator
from dataclasses import dataclass
from pathlib import Path

import anyio
from fastapi import Request
from fastapi.responses import JSONResponse, Response, StreamingResponse

from app.errors import Refused
from app.ranges import Outside, asked

PIECE = 64 * 1024
TYPES = {"mp4": "video/mp4", "m4a": "audio/mp4"}
#: A copy in a browser would go on playing after the title has left.
NOT_KEPT = {"Cache-Control": "no-store"}


@dataclass(frozen=True)
class File:
    path: Path
    size: int
    tag: str


def files(folder: Path) -> dict[str, File]:
    """Every film and sound file, by its name."""
    found = {}
    for path in sorted(folder.iterdir()):
        if path.suffix.removeprefix(".") in TYPES:
            with path.open("rb") as opened:
                digest = hashlib.file_digest(opened, "sha256").hexdigest()
            found[path.name] = File(path, path.stat().st_size, f'"{digest[:32]}"')
    return found


async def pieces(path: Path, first: int, count: int) -> AsyncIterator[bytes]:
    async with await anyio.open_file(path, "rb") as opened:
        await opened.seek(first)
        while count > 0 and (piece := await opened.read(min(PIECE, count))):
            count -= len(piece)
            yield piece


def sent(request: Request, file: File) -> Response:
    """The file, or the bytes of it that were asked for."""
    kind = TYPES[file.path.suffix.removeprefix(".")]
    headers = {**NOT_KEPT, "Accept-Ranges": "bytes", "ETag": file.tag}
    if request.method == "HEAD":
        return Response(headers={**headers, "Content-Length": str(file.size)}, media_type=kind)
    wanted = request.headers.getlist("range")
    counts = len(wanted) == 1 and request.headers.get("if-range", file.tag) == file.tag
    try:
        part = asked(wanted[0], file.size) if counts else None
    except Outside:
        error = Refused("bad_range", f"the file has {file.size} bytes; ask for some of those")
        return JSONResponse(error.body(), 416, {**headers, "Content-Range": f"bytes */{file.size}"})
    first, last = part or (0, file.size - 1)
    headers["Content-Length"] = str(last - first + 1)
    if part:
        headers["Content-Range"] = f"bytes {first}-{last}/{file.size}"
    body = pieces(file.path, first, last - first + 1)
    return StreamingResponse(body, 206 if part else 200, headers, kind)
