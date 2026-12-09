"""The films in media/ fit the starting data: their lengths, their form and their size."""

import json
from collections.abc import Iterator
from pathlib import Path
from typing import Any

import pytest
from conftest import HERE

TITLES = json.loads((HERE / "data/lantern.json").read_bytes())["titles"]


def boxes(body: bytes) -> Iterator[tuple[str, bytes]]:
    """The parts of an MP4 file, each with its name and what it holds."""
    at = 0
    while at < len(body):
        size = int.from_bytes(body[at : at + 4])
        yield body[at + 4 : at + 8].decode("latin-1"), body[at + 8 : at + size]
        at += size


def seconds(path: Path) -> float:
    """The length that the file itself gives, for which every player goes."""
    header = dict(boxes(dict(boxes(path.read_bytes()))["moov"]))["mvhd"]
    assert header[0] == 0
    return int.from_bytes(header[16:20]) / int.from_bytes(header[12:16])


@pytest.mark.parametrize("title", TITLES, ids=lambda one: one["file"])
def test_a_file_has_the_length_of_its_title_and_its_index_in_front(title: dict[str, Any]) -> None:
    path = HERE / "media" / title["file"]
    assert seconds(path) == title["seconds"]
    names = [name for name, _ in boxes(path.read_bytes())]
    assert names.index("moov") < names.index("mdat")
    body = path.read_bytes()
    assert (b"avc1" in body, b"mp4a" in body) == (title["kind"] == "film", True)


def test_the_folder_has_the_titles_files_alone_and_is_small() -> None:
    found = list((HERE / "media").iterdir())
    assert {one.name for one in found} == {one["file"] for one in TITLES}
    assert sum(one.stat().st_size for one in found) < 20_000_000
