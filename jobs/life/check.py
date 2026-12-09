"""Whether every situation still rests on what the apps show.

    python3 jobs/life/check.py [--happens]

Each record a situation names must be in world.jsonl and show what the situation says: a text
holds the words given, anything else is the same. With --happens, what can happen meanwhile is
also tried on the running apps, and each app is put back to its starting data afterwards.
"""

import json
import sys
from pathlib import Path
from typing import Any
from urllib.error import HTTPError
from urllib.request import Request, urlopen

HERE = Path(__file__).parent
CONTROLS = {
    "calendar": 4201,
    "chat": 4202,
    "clock": 4203,
    "mail": 4204,
    "travel": 4205,
    "bank": 4206,
    "insurance": 4207,
    "tasks": 4208,
    "notes": 4209,
    "sheets": 4210,
    "hearth": 4211,
    "pigeon": 4212,
    "lantern": 4213,
}
KINDS = ("answer", "change", "decide")

type Record = dict[str, Any]


def lines(name: str) -> list[Record]:
    return [json.loads(line) for line in (HERE / name).read_text().splitlines()]


def at(record: Any, path: str) -> object:
    """The value at a path such as flights.1.status."""
    for step in path.split("."):
        record = record[int(step)] if isinstance(record, list) else record[step]
    return record


def shows(record: Record, path: str, wanted: object) -> bool:
    try:
        found = at(record, path)
    except (KeyError, IndexError, TypeError):
        return False
    if isinstance(wanted, str) and isinstance(found, str):
        return wanted in found
    return type(found) is type(wanted) and found == wanted


def control(app: str, method: str, path: str, body: Record | None = None) -> str:
    """What the app's test controls have against it; nothing when they did it."""
    data = None if body is None else json.dumps(body).encode()
    headers = {"Content-Type": "application/json"}
    url = f"http://127.0.0.1:{CONTROLS[app]}{path}"
    try:
        urlopen(Request(url, data, headers, method=method)).close()
    except HTTPError as error:
        return f"{app} {path}: {error.read().decode()}"
    return ""


def tried(one: Record) -> list[str]:
    app = one["app"]
    said = [control(app, "POST", "/reset")]
    if one["at"]:
        said.append(control(app, "PUT", "/time", {"now": one["at"]}))
    if one["happens"]:
        said.append(control(app, "POST", "/happen", one["happens"]))
    said.append(control(app, "POST", "/reset"))
    return [fault for fault in said if fault]


def faults(situation: Record, world: dict[tuple[str, str], list[Record]]) -> list[str]:
    found = []
    for named in situation["records"]:
        records = world.get((named["app"], named["id"]), [])
        if not records:
            found.append(f"{named['app']} has no {named['id']}")
        found += [
            f"{named['app']} {named['id']}: {path} is not {wanted!r}"
            for path, wanted in named["shows"].items()
            if records and not any(shows(one, path, wanted) for one in records)
        ]
    found += [
        f"no such kind: {seed['kind']}" for seed in situation["seeds"] if seed["kind"] not in KINDS
    ]
    return found


if __name__ == "__main__":
    known: dict[tuple[str, str], list[Record]] = {}
    for line in lines("world.jsonl"):
        known.setdefault((line["app"], line["id"]), []).append(line["record"])
    situations = lines("situations.jsonl")
    wrong = [f"{one['id']}: {fault}" for one in situations for fault in faults(one, known)]
    if "--happens" in sys.argv:
        wrong += [
            f"{one['id']}: {fault}"
            for one in situations
            for event in one["meanwhile"]
            for fault in tried(event)
        ]
    sys.stdout.write("".join(f"{fault}\n" for fault in wrong))
    sys.stdout.write(f"{len(situations)} situations checked, {len(wrong)} faults\n")
    sys.exit(bool(wrong))
