"""The library worked out from RULES.md alone, to hold against what the app answers."""

import unicodedata
from dataclasses import dataclass, field
from datetime import UTC, datetime
from typing import Any
from zoneinfo import ZoneInfo

Record = dict[str, Any]
#: The fields of a title that are told as they were given.
COPIED = ("id", "title", "channel", "kind", "description", "language", "seconds", "made_on")


def number(one_id: str) -> int:
    return int(one_id.split("_")[1])


def utc(text: str) -> datetime:
    return datetime.fromisoformat(text).astimezone(UTC)


def written(at: datetime) -> str:
    return at.astimezone(UTC).strftime("%Y-%m-%dT%H:%M:%SZ")


def plain(text: str) -> str:
    """Rule 23: without capitals and accents."""
    apart = unicodedata.normalize("NFD", text.casefold())
    return "".join(one for one in apart if unicodedata.category(one) != "Mn")


def words(text: str) -> set[str]:
    """Rule 23: unbroken runs of letters and digits."""
    return set("".join(one if one.isalnum() else " " for one in plain(text)).split())


@dataclass
class Place:
    at: int
    on: datetime
    turn: int


@dataclass
class Title:
    given: Record
    out_at: datetime
    leaves_at: datetime | None


@dataclass
class Model:
    """The starting data and all that happened since."""

    data: Record
    now: datetime = field(init=False)
    zone: ZoneInfo = field(init=False)
    titles: dict[str, Title] = field(init=False)
    places: dict[str, Place] = field(init=False)
    last: str = ""
    turn: int = 0
    start: dict[tuple[str, str], Record] = field(init=False)

    def __post_init__(self) -> None:
        self.zone = ZoneInfo(self.data["now"]["time_zone"])
        self.titles = {
            one["id"]: Title(
                one,
                utc(one["out_at"]),
                utc(one["leaves_at"]) if one.get("leaves_at") else None,
            )
            for one in self.data["titles"]
        }
        self.places = {}
        for one in self.data["places"]:
            self.now = utc(one["on"])
            assert self.watch(one["title"], one["at"]) is None
        local = datetime.fromisoformat(self.data["now"]["local"])
        self.now = local.replace(tzinfo=self.zone).astimezone(UTC)
        self.start = self.records()

    def state(self, title_id: str) -> str:
        """Rule 3."""
        title = self.titles[title_id]
        if title.leaves_at is not None and self.now >= title.leaves_at:
            return "left"
        return "out" if self.now >= title.out_at else "coming"

    def closed(self, title_id: str) -> str | None:
        """Rule 4: the code of a title that does not play."""
        return {"coming": "not_out_yet", "left": "has_left"}.get(self.state(title_id))

    def watch(self, title_id: str, at: int) -> str | None:
        """Rule 32: None, or the code of the refusal."""
        if closed := self.closed(title_id):
            return closed
        if not 1 <= at <= self.titles[title_id].given["seconds"]:
            return "bad_range"
        if self.last != title_id:
            self.turn += 1
            self.last = title_id
        self.places[title_id] = Place(at, self.now, self.turn)
        return None

    def come_out(self, title_id: str) -> str | None:
        if self.state(title_id) != "coming":
            return "not_coming"
        self.titles[title_id].out_at = self.now
        return None

    def take_away(self, title_id: str) -> str | None:
        if closed := self.closed(title_id):
            return closed
        self.titles[title_id].leaves_at = self.now
        return None

    def watched(self, title_id: str) -> bool:
        """Rule 33."""
        place = self.places.get(title_id)
        return bool(place and place.at * 100 >= self.titles[title_id].given["seconds"] * 95)

    def shown(self, at: datetime) -> str:
        """Rule 2."""
        return at.astimezone(self.zone).isoformat()

    def parts(self, series_id: str) -> list[str]:
        found = [one["id"] for one in self.data["titles"] if one.get("series") == series_id]
        return sorted(found, key=lambda one: int(self.titles[one].given["part"]))

    def view(self, title_id: str) -> Record:
        title = self.titles[title_id]
        given, place = title.given, self.places.get(title_id)
        series_id = given.get("series")
        names = {one["id"]: one["name"] for one in self.data["series"]}
        return {
            **{name: given[name] for name in COPIED},
            "series": series_id
            and {
                "id": series_id,
                "name": names[series_id],
                "part": given["part"],
                "parts": len(self.parts(series_id)),
            },
            "state": self.state(title_id),
            "out_at": self.shown(title.out_at),
            "leaves_at": title.leaves_at and self.shown(title.leaves_at),
            "place": place
            and {
                "at": place.at,
                "on": self.shown(place.on),
                "watched": self.watched(title_id),
            },
        }

    def ordered(self) -> list[str]:
        """Rule 19."""
        return sorted(
            self.titles, key=lambda one: (-self.titles[one].out_at.timestamp(), number(one))
        )

    def listed(self, wanted: Record) -> list[str]:
        """Rules 19 and 20."""

        def fits(title_id: str) -> bool:
            given = self.titles[title_id].given
            return (
                plain(str(wanted.get("channel", given["channel"]))) == plain(given["channel"])
                and wanted.get("series", given.get("series")) == given.get("series")
                and wanted.get("kind", given["kind"]) == given["kind"]
                and wanted.get("state", self.state(title_id)) == self.state(title_id)
                and wanted.get("min_seconds", 0) <= given["seconds"]
                and wanted.get("max_seconds", given["seconds"]) >= given["seconds"]
            )

        return [one for one in self.ordered() if fits(one)]

    def hits(self, q: str) -> list[Record]:
        """Rules 23 to 28."""
        found = []
        for title_id in self.ordered():
            given = self.titles[title_id].given
            spoken = given["captions"] if self.state(title_id) == "out" else []
            moments = [one for one in spoken if words(q) <= words(one["text"])]
            places = [one for one in ("title", "description") if words(q) <= words(given[one])]
            places += ["captions"] if moments else []
            if places:
                found.append({"title": self.view(title_id), "found_in": places, "moments": moments})
        order = ["title", "description", "captions"]
        return sorted(found, key=lambda one: order.index(one["found_in"][0]))

    def entry(self, latest: str) -> Record | None:
        """Rules 34 to 36, from the title or the part that was watched last."""
        if not self.watched(latest):
            going = [latest] if self.state(latest) == "out" else []
            reason = "stopped"
        else:
            parts = self.parts(self.titles[latest].given.get("series") or "none")
            later = parts[parts.index(latest) + 1 :] if parts else []
            going = [one for one in later if not self.watched(one) and self.state(one) != "left"]
            reason = "next_part"
        if not going:
            return None
        place = self.places.get(going[0])
        return {
            "title": self.view(going[0]),
            "start_at": place.at if place else 0,
            "reason": reason,
        }

    def entries(self) -> list[Record]:
        """Rules 34 to 37."""
        latest: dict[str, str] = {}
        for title_id in sorted(self.places, key=lambda one: self.places[one].turn):
            latest[self.titles[title_id].given.get("series") or title_id] = title_id
        order = sorted(latest.values(), key=lambda one: -self.places[one].turn)
        return [found for one in order if (found := self.entry(one))]

    def records(self) -> dict[tuple[str, str], Record]:
        """What GET /changes speaks of, in its order."""
        found: dict[tuple[str, str], Record] = {}
        for one in sorted(self.titles, key=number):
            title = self.titles[one]
            found["title", one] = {
                "id": one,
                "title": title.given["title"],
                "out_at": written(title.out_at),
                "leaves_at": title.leaves_at and written(title.leaves_at),
            }
        for one in sorted(self.places, key=number):
            place = self.places[one]
            found["place", one] = {
                "title": one,
                "at": place.at,
                "on": written(place.on),
                "turn": place.turn,
            }
        return found

    def changes(self) -> list[Record]:
        return [
            {
                "kind": kind,
                "id": one,
                "change": "changed" if (kind, one) in self.start else "added",
                "before": self.start.get((kind, one)),
                "after": after,
            }
            for (kind, one), after in self.records().items()
            if self.start.get((kind, one)) != after
        ]
