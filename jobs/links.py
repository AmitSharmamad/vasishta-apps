"""Whether the apps' starting data still tells one story.

    python3 jobs/links.py [app ...]

Reads story.json and the JSON files in each app's own data folder. Every value a link names must
be in each app the link names, and every email in an app must belong to someone in the story.
With no app named, all are checked, and one that has no data yet counts as a fault.
"""

import json
import sys
from collections.abc import Iterator
from pathlib import Path

HERE = Path(__file__).parent
APPS = (
    "calendar",
    "chat",
    "clock",
    "mail",
    "travel",
    "bank",
    "insurance",
    "tasks",
    "notes",
    "sheets",
    "hearth",
    "pigeon",
    "lantern",
)
#: The ending of every made-up address; no real one can end this way.
MADE_UP = ".example"
#: What may stand around an address inside a text.
AROUND = "<>()[]{}\"',;:.!?"


def scalars(value: object) -> Iterator[str | int | float]:
    if isinstance(value, dict):
        for one in value.values():
            yield from scalars(one)
    elif isinstance(value, list):
        for one in value:
            yield from scalars(one)
    elif isinstance(value, str | int | float) and not isinstance(value, bool):
        yield value


def held(app: str) -> list[str | int | float]:
    """Every plain value in the app's starting data."""
    files = sorted((HERE.parent / app / "data").glob("*.json"))
    return [one for file in files for one in scalars(json.loads(file.read_text()))]


def forms(value: str | int) -> tuple[list[str], list[int | float]]:
    """How a value may be written: a text inside a text; cents as a number, or as euros."""
    if isinstance(value, str):
        return [value], []
    euros = f"{value // 100}.{value % 100:02}"
    grouped = f"{value // 100:,}.{value % 100:02}"
    return [euros, grouped], [value, value / 100]


def has(values: list[str | int | float], wanted: str | int) -> bool:
    texts, numbers = forms(wanted)
    return any(
        any(text in one for text in texts) if isinstance(one, str) else one in numbers
        for one in values
    )


def emails(values: list[str | int | float]) -> set[str]:
    words = (word.strip(AROUND) for one in values if isinstance(one, str) for word in one.split())
    return {word for word in words if "@" in word and word.endswith(MADE_UP)}


def faults(story: dict, app: str) -> list[str]:
    values = held(app)
    if not values:
        return [f"{app}: no data yet"]
    known = {one["email"] for one in story["people"] + story["senders"]}
    found = [f"{app}: {email} is nobody in the story" for email in sorted(emails(values) - known)]
    for link in story["links"]:
        for name in link["apps"].get(app, []):
            if not has(values, link["values"][name]):
                found.append(f"{app}: {link['id']} needs {name} {link['values'][name]}")
        if app not in link["apps"]:
            for name in link.get("nowhere_else", []):
                if has(values, link["values"][name]):
                    found.append(f"{app}: {link['id']} must not have {name} here")
    return found


def main() -> None:
    story = json.loads((HERE / "story.json").read_text())
    wanted = sys.argv[1:] or APPS
    found = [fault for app in wanted for fault in faults(story, app)]
    for fault in found:
        print(fault)
    print(f"{len(wanted)} apps checked, {len(found)} faults")
    sys.exit(1 if found else 0)


if __name__ == "__main__":
    main()
