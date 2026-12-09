"""The starting data against RULES.md and the model, and the films over a real network."""

import json
import socket
from concurrent.futures import ThreadPoolExecutor
from itertools import pairwise
from urllib.parse import urlsplit

import httpx
import pytest
from calls import hits, ids, read, sent
from conftest import HERE, App
from model import Model, utc
from test_rules_bytes import cues

DATA = json.loads((HERE / "data/lantern.json").read_bytes())
FILMS = {one["id"]: (HERE / "media" / one["file"]).read_bytes() for one in DATA["titles"]}


def test_the_counts_of_the_starting_data(real: App) -> None:
    titles = [one for page in (1, 2, 3) for one in read(real, "/titles", page=page)["titles"]]
    assert len(titles) == 26
    assert len({one["channel"] for one in titles}) == 10
    kinds, states = ([one[name] for one in titles] for name in ("kind", "state"))
    assert (kinds.count("film"), kinds.count("sound")) == (23, 3)
    assert (states.count("coming"), states.count("left")) == (3, 1)
    assert len([one for one in titles if one["state"] == "out" and one["leaves_at"]]) == 2
    assert {one["language"] for one in titles} == {"en", "de"}
    assert real.controls.get("/health").json() == {"now": "2027-03-22T08:00:00Z"}
    (hut,) = [one for one in read(real, "/series")["series"] if one["name"] == "From Hut to Hut"]
    assert len(hut["parts"]) == 4


def test_the_starting_data_by_the_model(real: App) -> None:
    model = Model(DATA)
    pages = [read(real, "/titles", page=page)["titles"] for page in (1, 2, 3)]
    assert [one for page in pages for one in page] == [model.view(one) for one in model.listed({})]
    assert read(real, "/continue")["entries"] == model.entries()
    assert [one["title"]["state"] for one in model.entries()].count("coming") == 1
    assert read(real, "/series")["series"] == [
        {**one, "parts": [model.view(part) for part in model.parts(one["id"])]}
        for one in DATA["series"]
    ]
    for one in DATA["titles"]:
        shown = read(real, f"/titles/{one['id']}")
        assert shown == {**model.view(one["id"]), "chapters": one["chapters"]}


@pytest.mark.parametrize(
    "q",
    ["radiator", "bar", "pressure", "soca", "pasteis nata", "heizkorper", "sink", "cat", "tram",
     "hut to hut", "the", "a", "water", "lisbon", "key", "SLOVENIA", "piano left hand", "valve"],
)  # fmt: skip
def test_searches_of_the_starting_data_by_the_model(real: App, q: str) -> None:
    expected = Model(DATA).hits(q)
    for page in range(1, len(expected) // 10 + 2):
        answer = read(real, "/search", q=q, page=page)
        assert answer["hits"] == expected[10 * (page - 1) : 10 * page]
        assert answer["more"] == (len(expected) > 10 * page)


def test_the_captions_of_every_film_are_webvtt_within_its_length(real: App) -> None:
    real.time("2027-05-01T00:00:00Z").raise_for_status()
    opened = 0
    for one in DATA["titles"]:
        if one.get("leaves_at") and utc(one["leaves_at"]) < utc("2027-05-01T00:00:00Z"):
            continue
        opened += 1
        found = cues(real.bare.get(real.link(one["id"])["captions_url"]).content.decode())
        assert found == one["captions"]
        assert found
        assert found[0]["start"] >= 0
        assert found[-1]["end"] <= one["seconds"]
        assert all(cue["start"] < cue["end"] for cue in found)
        assert all(before["end"] <= after["start"] for before, after in pairwise(found))
    assert opened == 23


def test_every_film_comes_over_the_network_as_it_is(real: App) -> None:
    for one in Model(DATA).listed({"state": "out"}):
        link = real.link(one)["media_url"]
        answer = httpx.get(link)
        assert (answer.status_code, answer.content) == (200, FILMS[one])
        last = httpx.get(link, headers={"Range": "bytes=-1"})
        assert (last.status_code, last.content) == (206, FILMS[one][-1:])


def test_head_over_the_network_leaves_the_line_usable(real: App) -> None:
    url = real.link("ti_1")["media_url"]
    with httpx.Client() as line:
        for _ in range(3):
            head = line.head(url, headers={"Range": "bytes=0-4"})
            assert head.headers["content-length"] == str(len(FILMS["ti_1"]))
            assert line.get(url, headers={"Range": "bytes=4-7"}).content == b"ftyp"


def test_head_of_captions_over_the_network(real: App) -> None:
    url = real.link("ti_1")["captions_url"]
    with httpx.Client() as line:
        whole, head = line.get(url), line.head(url)
        assert (head.status_code, head.content) == (200, b"")
        assert head.headers["content-length"] == str(len(whole.content))


def test_many_clients_read_one_film_at_once(real: App) -> None:
    url, film = real.link("ti_12")["media_url"], FILMS["ti_12"]

    def client(number: int) -> bytes:
        with httpx.Client(timeout=60) as line:
            if number % 4 == 0:
                return bytes(line.get(url).content)
            step = 50_021 + number * 997
            parts = [
                line.get(url, headers={"Range": f"bytes={first}-{first + step - 1}"})
                for first in range(0, len(film), step)
            ]
            assert {one.status_code for one in parts} == {206}
            return b"".join(one.content for one in parts)

    with ThreadPoolExecutor(64) as pool:
        assert all(one == film for one in pool.map(client, range(64)))


def test_clients_that_stop_reading_hold_up_nobody(real: App) -> None:
    where = urlsplit(real.link("ti_9")["media_url"])
    request = f"GET {where.path}?{where.query} HTTP/1.1\r\nHost: x\r\n\r\n".encode()
    lines = []
    for _ in range(100):
        line = socket.socket()
        line.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4096)
        line.settimeout(20)
        line.connect((where.hostname, where.port))
        line.sendall(request)
        lines.append(line)
    for line in lines:
        assert line.recv(15) == b"HTTP/1.1 200 OK"
    answer = httpx.get(real.link("ti_1")["media_url"], timeout=10)
    assert answer.content == FILMS["ti_1"]
    assert sent(real, "/titles")[0].status == 200
    for line in lines:
        line.close()
    assert sent(real, "/titles")[0].status == 200


def test_reading_while_things_happen(real: App) -> None:
    """Each answer is either from before or from after; the places end as the last ones sent."""
    url = real.link("ti_8")["media_url"]

    def watch(title_id: str) -> None:
        for at in range(1, 31):
            real.happen("watch", title=title_id, at=at).raise_for_status()

    def look(number: int) -> None:
        for _ in range(15):
            assert len(read(real, "/continue")["entries"]) >= 5
            assert "ti_8" in hits(real, "lisbon")
            part = real.bare.get(url, headers={"Range": f"bytes={number}-{number + 9}"})
            assert part.content == FILMS["ti_8"][number : number + 10]

    watched = ["ti_1", "ti_5", "ti_12", "ti_15"]
    with ThreadPoolExecutor(12) as pool:
        jobs = [pool.submit(watch, one) for one in watched]
        jobs += [pool.submit(look, number) for number in range(8)]
        for job in jobs:
            job.result()
    places = [one for one in real.changes() if one["kind"] == "place"]
    assert ids(places) == watched
    assert [one["after"]["at"] for one in places] == [30] * 4
    turns = [one["after"]["turn"] for one in places]
    assert len(set(turns)) == 4
