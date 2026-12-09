"""The library's rules: every read, and what happens to it from outside.

The numbers in the comments are the rules in RULES.md.
"""

from collections.abc import Callable, Iterable
from datetime import datetime
from typing import Any

from app.errors import Refused
from app.shapes import ENDINGS, Caption, Data, Place, State, Title
from app.times import shown, zone
from app.words import plain, words

PAGE = 10
Record = dict[str, Any]


def number(one: str) -> int:
    """What an id such as ti_12 counts to."""
    return int(one.split("_")[1])


def page_of(found: list[Record], page: int) -> tuple[list[Record], bool]:
    return found[(page - 1) * PAGE : page * PAGE], len(found) > page * PAGE


class Book:
    def __init__(self, data: Data, files: Iterable[str]) -> None:
        """Filled through the rules, so data that breaks one is refused."""
        self.zone = zone(data.now.time_zone)
        self.titles = {one.id: one.model_copy() for one in data.titles}
        self.series = {one.id: one.name for one in data.series}
        self.places: dict[str, Place] = {}
        self.check(data, set(files))
        now = data.now.moment()
        self.now = min((one.on for one in data.places), default=now)
        for one in data.places:
            self.forward(one.on)
            self.watch(one.title, one.at)
        self.forward(now)

    def check(self, data: Data, files: set[str]) -> None:
        """What one title alone can't show: ids, files, parts and days."""
        used = [one.file for one in data.titles]
        if len(self.titles) < len(used) or len(self.series) < len(data.series):
            raise Refused("malformed", "two titles or two series share an id")
        if len(set(used)) < len(used) or not files.issuperset(used):
            raise Refused("malformed", "each title needs a file of its own that is in media/")
        parts = sorted((one.series, one.part) for one in data.titles if one.series and one.part)
        wanted = [(name, at + 1) for name in sorted(self.series) for at in range(self.size(name))]
        if parts != wanted or not all(self.size(name) for name in self.series):
            raise Refused("malformed", "the parts of each series are 1, 2, 3 with none missing")
        for one in data.titles:
            if one.made_on > one.out_at.astimezone(self.zone).date():
                raise Refused("malformed", f"{one.id}: made_on is after the day of out_at")

    def size(self, series: str) -> int:
        return sum(one.series == series for one in self.titles.values())

    # What is there, and what plays

    def get(self, title_id: str) -> Title:
        if title_id not in self.titles:
            raise Refused("not_found", f"there is no title '{title_id}'")
        return self.titles[title_id]

    def state(self, one: Title) -> State:
        """Whether it is there, by the app's own time (3)."""
        if one.leaves_at is not None and one.leaves_at <= self.now:
            return "left"
        return "out" if one.out_at <= self.now else "coming"

    def playable(self, title_id: str) -> Title:
        """The title, when it is out (4)."""
        one = self.get(title_id)
        state = self.state(one)
        if state == "coming":
            when = self.shown(one.out_at)
            raise Refused("not_out_yet", f"'{one.title}' comes out at {when}", {"out_at": when})
        if state == "left" and one.leaves_at is not None:
            when = self.shown(one.leaves_at)
            raise Refused("has_left", f"'{one.title}' left at {when}", {"leaves_at": when})
        return one

    def watched(self, title_id: str) -> bool:
        """Seen to the end: the place is in the last 5 % (33)."""
        place = self.places.get(title_id)
        return place is not None and place.at * 100 >= self.titles[title_id].seconds * 95

    # How it is shown

    def shown(self, at: datetime) -> str:
        """In the user's time zone, with the offset of that day (2)."""
        return at.astimezone(self.zone).isoformat()

    def view(self, one: Title) -> Record:
        place = self.places.get(one.id)
        return {
            **one.model_dump(exclude={"series", "part", "file", "chapters", "captions"}),
            "series": one.series
            and {
                "id": one.series,
                "name": self.series[one.series],
                "part": one.part,
                "parts": self.size(one.series),
            },
            "state": self.state(one),
            "out_at": self.shown(one.out_at),
            "leaves_at": one.leaves_at and self.shown(one.leaves_at),
            "place": place
            and {
                "at": place.at,
                "on": self.shown(place.on),
                "watched": self.watched(one.id),
            },
        }

    def whole(self, title_id: str) -> Record:
        one = self.get(title_id)
        return {**self.view(one), "chapters": one.chapters}

    # Lists

    def newest(self) -> list[Title]:
        """Every title, the latest out first, then by the number in its id (19)."""
        return sorted(
            self.titles.values(), key=lambda one: (-one.out_at.timestamp(), number(one.id))
        )

    def listed(self, asked: Record, page: int) -> Record:
        """The titles that fit every filter given (19, 20)."""
        low, high = asked["min_seconds"], asked["max_seconds"]
        if low is not None and high is not None and low > high:
            raise Refused("bad_range", "min_seconds is over max_seconds")
        self.known(asked["channel"], asked["series"])
        tests: dict[str, Callable[[Title], bool]] = {
            "channel": lambda one: plain(one.channel) == plain(asked["channel"]),
            "series": lambda one: one.series == asked["series"],
            "kind": lambda one: one.kind == asked["kind"],
            "state": lambda one: self.state(one) == asked["state"],
            "min_seconds": lambda one: one.seconds >= low,
            "max_seconds": lambda one: one.seconds <= high,
        }
        given = [test for name, test in tests.items() if asked[name] is not None]
        found = [self.view(one) for one in self.newest() if all(test(one) for test in given)]
        titles, more = page_of(found, page)
        return {"titles": titles, "more": more}

    def known(self, channel: str | None, series: str | None) -> None:
        channels = sorted({one.channel for one in self.titles.values()})
        if channel is not None and plain(channel) not in map(plain, channels):
            message = f"there is no channel '{channel}'; details lists those there are"
            raise Refused("unknown_channel", message, {"channels": channels})
        if series is not None and series not in self.series:
            message = f"there is no series '{series}'; details lists those there are"
            raise Refused("unknown_series", message, {"series": self.series})

    def all_series(self) -> Record:
        return {
            "series": [
                {"id": one, "name": self.series[one], "parts": [*map(self.view, self.parts(one))]}
                for one in sorted(self.series, key=number)
            ]
        }

    def parts(self, series: str) -> list[Title]:
        found = [one for one in self.titles.values() if one.series == series]
        return sorted(found, key=lambda one: one.part or 0)

    # What is said

    def captions(self, title_id: str, start: int, end: int | None) -> Record:
        """The captions that share any time with the range (22)."""
        one = self.playable(title_id)
        last = one.seconds if end is None else end
        if start >= one.seconds or start >= last:
            message = f"give from before to; '{one.title}' is {one.seconds} seconds long"
            raise Refused("bad_range", message, {"seconds": one.seconds})
        return {"captions": [cue for cue in one.captions if cue.start < last and cue.end > start]}

    def search(self, q: str, page: int) -> Record:
        """Titles where one place holds all the words (23 to 28)."""
        wanted = words(q)
        if not wanted:
            raise Refused("bad_search", "q has no word in it; give letters or digits")
        hits = [hit for one in self.newest() if (hit := self.hit(one, wanted))["found_in"]]
        order = ("title", "description", "captions")
        hits.sort(key=lambda hit: order.index(hit["found_in"][0]))
        found, more = page_of(hits, page)
        return {"hits": found, "more": more}

    def hit(self, one: Title, wanted: set[str]) -> Record:
        said = one.captions if self.state(one) == "out" else []
        moments: list[Caption] = [cue for cue in said if wanted <= words(cue.text)]
        places = {
            "title": wanted <= words(one.title),
            "description": wanted <= words(one.description),
            "captions": bool(moments),
        }
        found = [name for name, holds in places.items() if holds]
        return {"title": self.view(one), "found_in": found, "moments": moments}

    # Playing

    def file(self, title_id: str, at: int | None) -> tuple[Title, str]:
        """The title and the name its link has for the film or sound (6)."""
        one = self.playable(title_id)
        if at is not None and at >= one.seconds:
            message = f"'{one.title}' is {one.seconds} seconds long; give at below that"
            raise Refused("bad_range", message, {"seconds": one.seconds})
        return one, f"{one.id}.{ENDINGS[one.kind]}"

    # Where the user stopped

    def going_on(self) -> Record:
        """What the user can go on with, the last watched first (34 to 37)."""
        entries, seen = [], set()
        for place in sorted(self.places.values(), key=lambda one: -one.turn):
            one = self.titles[place.title]
            if one.series in seen:
                continue
            if one.series:
                seen.add(one.series)
            done = self.watched(one.id)
            following = self.following(one) if done else one
            if following is None or (not done and self.state(one) != "out"):
                continue
            own = self.places.get(following.id)
            entries.append(
                {
                    "title": self.view(following),
                    "start_at": own.at if own else 0,
                    "reason": "next_part" if done else "stopped",
                }
            )
        return {"entries": entries}

    def following(self, one: Title) -> Title | None:
        """The first later part that is neither watched nor left (35)."""
        later = self.parts(one.series)[one.part or 0 :] if one.series else []
        open_ones = (
            part for part in later if not self.watched(part.id) and self.state(part) != "left"
        )
        return next(open_ones, None)

    # What happens from outside

    def forward(self, to: datetime) -> None:
        if to < self.now:
            raise Refused("bad_time", f"time only moves forward; it is {shown(self.now)}")
        self.now = to

    def come_out(self, title_id: str) -> Record:
        one = self.get(title_id)
        if self.state(one) != "coming":
            raise Refused("not_coming", f"'{one.title}' is not a coming title")
        one.out_at = self.now
        return self.whole(title_id)

    def take_away(self, title_id: str) -> Record:
        self.playable(title_id).leaves_at = self.now
        return self.whole(title_id)

    def watch(self, title_id: str, at: int) -> Record:
        """The user watched up to this second (32)."""
        one = self.playable(title_id)
        if not 1 <= at <= one.seconds:
            raise Refused("bad_range", f"at is from 1 to {one.seconds} for '{one.title}'")
        last = max(self.places.values(), key=lambda place: place.turn, default=None)
        turn = 1 if last is None else last.turn + (last.title != title_id)
        self.places[title_id] = Place(title=title_id, at=at, on=self.now, turn=turn)
        return self.whole(title_id)
