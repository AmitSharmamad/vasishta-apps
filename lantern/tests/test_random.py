"""Thousands of things that happen, from a fixed seed, each held against the model of the rules."""

import random
from datetime import timedelta
from itertools import pairwise
from typing import Any

import pytest
from calls import STATUS, ids, read, refused
from conftest import HERE, App, code_of, said, title
from model import Model, utc, words, written

SERIES = {1: "se_1", 2: "se_1", 3: "se_1", 4: "se_1", 5: "se_2", 6: "se_2", 7: "se_2"}
WORDS = ["cat", "Dog", "béta", "Straße", "STRASSE", "don't", "left-right", "1.5", "two", "Über"]
START = utc("2027-03-22T08:00:00Z")


def text(dice: random.Random) -> str:
    return " ".join(dice.choices(WORDS, k=dice.randint(1, 4)))


def library(dice: random.Random) -> dict[str, Any]:
    """14 titles, half of them in two series, around the app's date."""
    titles = []
    files = sorted(one.name for one in (HERE / "media").iterdir())
    for number, file in enumerate(dice.sample(files, 14), 1):
        seconds = dice.randint(10, 130)
        out_at = START + timedelta(hours=dice.randint(-300, 200))
        leaves = dice.choice([None, None, out_at + timedelta(hours=dice.randint(1, 500))])
        cuts = sorted(dice.sample(range(seconds + 1), 8))
        changes: dict[str, object] = {
            "seconds": seconds,
            "chapters": [{"start": 0, "name": "All"}],
            "channel": ["Café", "Other", "Third one"][number % 3],
            "description": text(dice),
            "out_at": written(out_at),
            "leaves_at": leaves and written(leaves),
            "captions": said(*((start, end, text(dice)) for start, end in pairwise(cuts))),
        }
        if series := SERIES.get(number):
            members = [one for one, name in SERIES.items() if name == series]
            changes |= {"series": series, "part": members.index(number) + 1}
        titles.append(title(number, text(dice), file, **changes))
    return {
        "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"},
        "user": "ann@test.example",
        "series": [{"id": "se_1", "name": "First"}, {"id": "se_2", "name": "Second"}],
        "titles": titles,
        "places": [],
    }


def step(app: App, model: Model, dice: random.Random) -> None:
    """One thing happens to both; the answers must agree."""
    one = dice.choice(list(model.titles))
    kind = dice.choices(["watch", "time", "come_out", "take_away"], [70, 22, 5, 3])[0]
    if kind == "time":
        edges = [title.out_at for title in model.titles.values()]
        edges += [title.leaves_at for title in model.titles.values() if title.leaves_at]
        later = [edge - timedelta(seconds=dice.randint(0, 1)) for edge in edges]
        ahead = [edge for edge in later if edge >= model.now]
        soon = model.now + timedelta(seconds=dice.randint(0, 9000))
        model.now = min(ahead) if ahead and dice.random() < 0.3 else soon
        app.time(written(model.now)).raise_for_status()
        return
    if kind == "watch":
        seconds = model.titles[one].given["seconds"]
        edge = seconds * 95 // 100
        at = dice.choice([0, 1, edge, edge + 1, seconds, seconds + 1, dice.randint(1, seconds)])
        code = model.watch(one, at)
        answer = app.happen("watch", title=one, at=at)
    else:
        code = model.come_out(one) if kind == "come_out" else model.take_away(one)
        answer = app.happen(kind, title=one)
    if code:
        refused(answer, code)
    else:
        assert answer.status_code == 200
        assert {**answer.json(), "chapters": None} == {**model.view(one), "chapters": None}


def held(app: App, model: Model, dice: random.Random) -> None:
    """What must always hold, and one random question of each kind."""
    assert app.changes() == model.changes()
    entries = read(app, "/continue")["entries"]
    assert entries == model.entries()
    assert all(one["title"]["state"] != "left" for one in entries)
    series = [one["title"]["series"]["id"] for one in entries if one["title"]["series"]]
    assert len(series) == len(set(series))
    for one in model.titles.values():
        assert one.leaves_at is None or one.leaves_at >= one.out_at
    asked(app, model, dice)
    title_id = dice.choice(list(model.titles))
    plays(app, model, title_id)


def asked(app: App, model: Model, dice: random.Random) -> None:
    """A list with random filters and a search, all their pages."""
    choices: dict[str, list[Any]] = {
        "channel": ["CAFE", "Other", "third ONE"],
        "series": ["se_1", "se_2"],
        "kind": ["film", "sound"],
        "state": ["coming", "out", "left"],
        "min_seconds": [10, 60],
        "max_seconds": [60, 130],
    }
    names = dice.sample(list(choices), dice.choice([0, 1, 1, 2]))
    wanted = {name: dice.choice(choices[name]) for name in names}
    views = [model.view(one) for one in model.listed(wanted)]
    q = dice.choice([text(dice), dice.choice(WORDS).upper(), "strasse"])
    for path, name, query, expected in (
        ("/titles", "titles", wanted, views),
        ("/search", "hits", {"q": q}, model.hits(q)),
    ):
        page = dice.choice([1, 1, 2])
        answer = read(app, path, page=page, **query)
        assert answer[name] == expected[10 * (page - 1) : 10 * page], query
        assert answer["more"] == (len(expected) > 10 * page)
    assert all(words(q) <= words(one["text"]) for hit in model.hits(q) for one in hit["moments"])


def plays(app: App, model: Model, title_id: str) -> None:
    """Nothing plays, has a link or shows captions unless it is out."""
    code = model.closed(title_id)
    for path in (f"/titles/{title_id}/link", f"/titles/{title_id}/captions"):
        answer = app.api.get(path)
        assert (answer.status_code == 200) == (code is None)
        if code:
            assert code_of(answer) == (STATUS[code], code)


@pytest.mark.parametrize("seed", [1, 2, 3, 4])
def test_always_1_to_6_and_8_after_every_random_action(real: App, seed: int) -> None:
    dice = random.Random(seed)
    for _ in range(5):
        data = library(dice)
        real.controls.post("/reset", json=data).raise_for_status()
        model = Model(data)
        for _ in range(200):
            step(real, model, dice)
            held(real, model, dice)
        assert ids(read(real, "/titles")["titles"]) == model.listed({})[:10]
