"""Thousands of actions from a fixed seed, on the app and on the model, compared after each."""

from random import Random
from typing import Any

import pytest
from calls import good, listed, read, refused
from checks import (
    applied,
    everything_matches,
    gone_view,
    holds,
    kept,
    lists_match,
    page_view,
    same,
)
from conftest import NOW, App
from httpx import Response
from model import Notes

ACTIONS = 1500
WORDS = ["Lisbon", "Évora", "são", "Plan", "plan B", "red", "fox", "a", "aa", "12"]
CHOICES = ["create"] * 4 + ["change"] * 6 + ["move"] * 5 + ["delete"] * 2 + ["restore"] * 3
CHOICES += ["version"] * 2 + ["time"]


class Run:
    """The app and the model, given the same random actions."""

    def __init__(self, app: App, seed: int, most: int) -> None:
        self.app = app
        self.model = Notes(NOW)
        self.random = Random(seed)
        self.most = most
        self.codes: set[str | None] = set()

    def any_page(self) -> str:
        """Mostly a page that exists, and more often one of the newest."""
        if not self.model.pages or self.random.random() < 0.02:
            return "pg_9999"
        newest = self.random.random() < 0.5
        return str(self.random.choice(self.model.pages[-12:] if newest else self.model.pages)["id"])

    def any_parent(self) -> str | None:
        return None if self.random.random() < 0.2 else self.any_page()

    def position(self) -> int | None:
        return self.random.choice([None, None, 1, 1, 2, 3, 5, 0])

    def title(self) -> str:
        if self.random.random() < 0.03:
            return self.random.choice(["", " ", "a\nb", "x" * 201])
        return self.random.choice(["", " "]) + " ".join(self.random.sample(WORDS, 2))

    def text(self) -> str:
        pieces = [*WORDS, "[[", "]]", "[[pg_", "\n", "\r\n", " ", "\U0001f600"]
        found = self.random.choices(pieces, k=self.random.randrange(1, 8))
        found += [f"[[{self.any_page()}]]" for number in range(self.random.randrange(3))]
        if self.random.random() < 0.02:
            found.append("x" * self.random.choice([19_900, 20_000]))
        self.random.shuffle(found)
        return "".join(found)

    def edit(self, page: str) -> dict[str, Any]:
        found = self.model.page(page)
        text = found["text"] if found else ""
        at = self.random.randrange(len(text) + 1)
        piece = text[at : at + self.random.randrange(1, 6)] or "Lisbon"
        edits: list[dict[str, Any]] = [
            {"text": self.text()},
            {"append": self.text()},
            {"replace": {"old": piece, "new": self.random.choice(["", piece, self.text()])}},
            {},
        ]
        edit = self.random.choice(edits)
        return edit if edit and self.random.random() < 0.7 else {**edit, "title": self.title()}

    def version(self, page: str) -> int:
        found = self.model.page(page)
        return (found["version"] if found else 1) - (self.random.random() < 0.1)

    def act(self) -> None:
        name = self.random.choice(CHOICES)
        if name == "create" and len(self.model.pages) >= self.most:
            name = "restore"
        outside = self.random.random() < 0.25
        page = self.any_page()
        if name == "create":
            given: dict[str, Any] = {
                "title": self.title(),
                "text": self.text(),
                "parent_id": self.any_parent(),
                "position": self.position(),
            }
            code = self.model.create_page(**given)
            self.compare(self.send(outside, "create_page", "POST", "/pages", given), code)
            return
        if name == "time":
            hour = self.random.randrange(3)
            self.later(hour)
            return
        if name == "version":
            number = self.random.randrange(1, 5)
            version = self.version(page)
            code = self.model.restore_version(page, number, version)
            address = f"/pages/{page}/versions/{number}/restore"
            self.compare(self.app.api.post(address, json={"version": version}), code, page)
            return
        self.compare(*self.on_page(name, page, outside), page)

    def on_page(self, name: str, page: str, outside: bool) -> tuple[Response, str | None]:
        """A change, a move, a delete or a restore."""
        address = f"/pages/{page}"
        if name == "change":
            edit = self.edit(page)
            version = None if outside else self.version(page)
            code = self.model.change_page(page, version, **edit)
            given = edit if outside else {**edit, "version": version}
            return self.send(outside, "change_page", "PATCH", address, given, page), code
        if name == "move":
            place: dict[str, Any] = {"parent_id": self.any_parent(), "position": self.position()}
            code = self.model.move_page(page, **place)
            return self.send(outside, "move_page", "POST", f"{address}/move", place, page), code
        if name == "restore":
            code = self.model.restore_page(page)
            return self.send(outside, "restore_page", "POST", f"{address}/restore", {}, page), code
        code = self.model.delete_page(page)
        answer = (
            self.app.happen("delete_page", page=page) if outside else self.app.api.delete(address)
        )
        if not code:
            gone = self.model.tree(self.model.named(page))
            assert good(answer) == {"deleted": [gone_view(self.model, one) for one in gone]}
        return answer, code

    def send(
        self,
        outside: bool,
        name: str,
        method: str,
        address: str,
        given: dict[str, Any],
        page: str | None = None,
    ) -> Response:
        if outside:
            named = {} if page is None else {"page": page}
            return self.app.happen(name, **named, **given)
        return self.app.api.request(method, address, json=given)

    def later(self, hours: int) -> None:
        day, hour = int(self.model.now[8:10]), int(self.model.now[11:13]) + hours
        if hour > 23:
            day, hour = day + 1, hour - 24
        if day < 32:
            self.model.now = f"2027-03-{day:02}T{hour:02}:00:00Z"
        good(self.app.time(self.model.now))

    def compare(self, answer: Response, code: str | None, page: str | None = None) -> None:
        """The answer, all the data and the page itself are as the model has them."""
        self.codes.add(code)
        if code:
            refused(answer, code)
        else:
            good(answer)
        data = kept(self.app)
        assert data == self.model.records()
        holds(data)
        same(applied([], self.app.changes()), data)
        for one in {page or "pg_1", self.any_page()}:
            found = self.model.page(one)
            if found:
                assert read(self.app, one) == page_view(self.model, found)


def run(app: App, seed: int, most: int, actions: int) -> Run:
    found = Run(app, seed, most)
    for number in range(actions):
        found.act()
        if number % 10 == 0:
            lists_match(found.app, found.model)
            q = " ".join(found.random.sample(WORDS, found.random.randrange(1, 3)))
            hits = listed(found.app, "/search", q=q)
            assert [(one["id"], one["line"]) for one in hits] == found.model.search(q)
        if number % 50 == 0:
            found.app = found.app.restarted()
        if number % 300 == 299:
            everything_matches(found.app, found.model)
    return found


@pytest.mark.parametrize(("seed", "most"), [(1, 12), (2, 25), (3, 60)])
def test_random_actions_keep_what_must_always_hold(app: App, seed: int, most: int) -> None:
    codes = run(app, seed, most, ACTIONS).codes
    expected = {None, "not_found", "page_deleted", "not_deleted", "old_version", "bad_title"}
    expected |= {"many_matches", "too_long", "unknown_page", "bad_parent", "bad_position"}
    assert expected <= codes


def test_the_same_actions_give_the_same_data(app: App) -> None:
    first = run(app, 4, 30, 200)
    before = (kept(app), first.app.changes())
    first.app.reset()
    second = run(first.app, 4, 30, 200)
    assert (kept(app), second.app.changes()) == before
