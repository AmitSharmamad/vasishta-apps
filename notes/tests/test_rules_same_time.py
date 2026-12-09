"""Requests at the same time, and an app that is stopped in the middle of its work."""

import subprocess
import sys
import time
from collections import Counter
from collections.abc import Callable, Iterator
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from functools import partial
from pathlib import Path
from threading import Barrier

import httpx
from calls import change, delete, good, ids, listed, make, move, past, read, restore
from checks import sound
from conftest import KEY, NOTES, ROOT, App
from httpx import Response

from app.store import connect

START = "2027-03-01T09:00:00Z"
SERVED = Path(__file__).parent / "served.py"
PORT = 4199


def together(*calls: Callable[[], Response]) -> list[str]:
    """The calls sent at one moment: the code of each, or "done"."""
    barrier = Barrier(len(calls))

    def send(call: Callable[[], Response]) -> str:
        barrier.wait()
        answer = call()
        assert answer.status_code < 500, answer.text
        return "done" if answer.is_success else str(answer.json()["error"]["code"])

    with ThreadPoolExecutor(len(calls)) as pool:
        return list(pool.map(send, calls))


def test_rule_9_of_edits_at_the_same_time_one_wins(app: App) -> None:
    page = make(app, text="start")["id"]
    for version in range(1, 11):
        edits = [partial(change, app, page, version, append=str(one)) for one in range(8)]
        assert Counter(together(*edits)) == {"done": 1, "old_version": 7}
        assert read(app, page)["version"] == version + 1
    sound(app)


def test_rule_9_no_edit_is_lost_when_each_reads_again(app: App) -> None:
    page = make(app)["id"]

    def write(name: int) -> None:
        for number in range(5):
            while True:
                version = read(app, page)["version"]
                if change(app, page, version, append=f"{name}.{number}").is_success:
                    break

    with ThreadPoolExecutor(6) as pool:
        list(pool.map(write, range(6)))
    lines = read(app, page)["text"].split("\n")
    assert sorted(lines) == sorted(f"{one}.{number}" for one in range(6) for number in range(5))
    assert read(app, page)["version"] == 31
    sound(app)


def test_rules_9_and_18_outside_changes_at_the_same_time_as_edits(app: App) -> None:
    page = make(app, text="start")["id"]
    mine = [partial(change, app, page, 1, append=f"mine {one}") for one in range(4)]
    phone = [
        partial(app.happen, "change_page", page=page, append=f"phone {one}") for one in range(4)
    ]
    codes = together(*mine, *phone)
    assert codes[4:] == ["done"] * 4
    assert codes[:4].count("done") <= 1
    text = read(app, page)["text"]
    assert all(f"phone {one}" in text for one in range(4))
    assert read(app, page)["version"] == 1 + codes.count("done")
    sound(app)


def test_rule_22_pages_created_at_the_same_time(app: App) -> None:
    creates = [
        partial(app.api.post, "/pages", json={"title": str(one), "position": 1})
        for one in range(20)
    ]
    assert together(*creates) == ["done"] * 20
    assert sorted(ids(listed(app))) == sorted(f"pg_{one}" for one in range(1, 21))
    sound(app)


def test_rule_21_the_last_place_is_given_once(app: App) -> None:
    app.reset(*[past(START, "create_page", title="A") for number in range(99)])
    creates = [lambda: app.api.post("/pages", json={"title": "B"})] * 6
    assert Counter(together(*creates)) == {"done": 1, "too_many": 5}
    assert len(listed(app)) == 100


def test_rule_42_the_same_request_at_the_same_time_is_done_once(app: App) -> None:
    given = {"title": "A", "request_id": "r1"}
    assert together(*[lambda: app.api.post("/pages", json=given)] * 10) == ["done"] * 10
    edits = [lambda: change(app, "pg_1", 1, append="a", request_id="r2")] * 10
    assert together(*edits) == ["done"] * 10
    assert len(sound(app)) == 3


def test_rule_25_two_pages_can_not_go_under_each_other(app: App) -> None:
    for number in range(10):
        a, b = make(app, f"A {number}")["id"], make(app, f"B {number}")["id"]
        codes = together(partial(move, app, a, b), partial(move, app, b, a))
        assert sorted(codes) == ["bad_parent", "done"]
    sound(app)


def test_rules_28_to_34_delete_and_restore_at_the_same_time(app: App) -> None:
    for title in ("Home 1", "Home 2", "Home 3", "Home 4", "Home 5", "Home 6"):
        home = make(app, title)["id"]
        page = make(app, "Page", parent_id=home)["id"]
        codes = together(
            partial(delete, app, home),
            partial(delete, app, home),
            partial(app.api.post, "/pages", json={"title": "New", "parent_id": home}),
            partial(change, app, page, 1, append="late"),
            partial(move, app, page, None),
        )
        assert sorted(codes[:2]) == ["done", "page_deleted"]
        assert set(codes[2:]) <= {"done", "page_deleted"}
        sound(app)
        assert sorted(together(*[partial(restore, app, home)] * 3)) == [
            "done",
            "not_deleted",
            "not_deleted",
        ]
        sound(app)


def test_a_list_read_during_a_change_is_whole(app: App) -> None:
    top = [past(START, "create_page", title="Top")]
    under = [past(START, "create_page", title="A", parent_id="pg_1") for number in range(30)]
    app.reset(*top, *under)

    def changes() -> None:
        for turn in range(60):
            good(delete(app, "pg_1") if turn % 2 == 0 else restore(app, "pg_1"))

    seen: set[int] = set()
    with ThreadPoolExecutor() as pool:
        running = pool.submit(changes)
        while not running.done():
            seen.add(len(good(app.api.get("/pages"))["pages"]))
        running.result()
    assert seen == {0, 31}


@contextmanager
def served() -> Iterator[tuple[httpx.Client, subprocess.Popen[bytes]]]:
    """The app in a process of its own, on the databases of the tests."""
    process = subprocess.Popen([sys.executable, str(SERVED), str(PORT)])
    address = f"http://127.0.0.1:{PORT}"
    try:
        with httpx.Client(base_url=address, params={"key": KEY}, timeout=100) as client:
            until(lambda: answers(client))
            yield client, process
    finally:
        process.kill()
        process.wait()


def until(true: Callable[[], bool]) -> None:
    end = time.monotonic() + 20
    while not true():
        assert time.monotonic() < end
        time.sleep(0.01)


def answers(client: httpx.Client) -> bool:
    try:
        return client.get("/openapi.json").is_success
    except httpx.TransportError:
        return False


def reached(done: list[tuple[str, str]], count: int) -> bool:
    return len(done) >= count


def work(client: httpx.Client, name: int, done: list[tuple[str, str]]) -> None:
    """Pages made one after the other, each with a subpage and a delete, until the app is gone."""
    try:
        for number in range(1000):
            title = f"{name}.{number}"
            page = good(client.post("/pages", json={"title": title, "position": 1}))["id"]
            done.append((page, title))
            good(client.patch(f"/pages/{page}", json={"version": 1, "append": title}))
            good(client.post("/pages", json={"title": "Under", "parent_id": page}))
            good(client.delete(f"/pages/{page}"))
    except httpx.TransportError:
        return


def test_rule_45_an_app_killed_at_work_loses_and_halves_nothing(app: App) -> None:
    done: list[tuple[str, str]] = []
    for count in (5, 23, 48, 70):
        with served() as (client, process), ThreadPoolExecutor(4) as pool:
            running = [pool.submit(work, client, name, done) for name in range(4)]
            until(partial(reached, done, count))
            process.kill()
            for one in running:
                one.result()
        titles = {one["id"]: one["title"] for one in sound(app.restarted())}
        for page, title in done:
            assert titles[page] == title


def test_rule_45_a_change_left_open_by_a_killed_app_does_not_hold_up_the_next(app: App) -> None:
    page = make(app, "Page")["id"]
    with connect(ROOT) as killed, killed.start_session() as session:
        session.start_transaction()
        half = {"$set": {"title": "Half"}}
        killed[NOTES].pages.update_one({"_id": page}, half, session=session)
        again = app.restarted()
        began = time.monotonic()
        assert good(change(again, page, 1, append="more"))["title"] == "Page"
        assert time.monotonic() - began < 20
    sound(again)
