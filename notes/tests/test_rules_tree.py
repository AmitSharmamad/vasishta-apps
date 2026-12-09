"""Rules 20 to 27: levels, positions and moving."""

import pytest
from calls import delete, good, ids, listed, make, move, past, read, refused
from checks import kept, sound
from conftest import App

START = "2027-03-01T09:00:00Z"


def chain(app: App, length: int, parent: str | None = None) -> list[str]:
    """Pages each under the one before."""
    made: list[str] = []
    for number in range(length):
        parent = make(app, f"Level {number + 1}", parent_id=parent)["id"]
        made.append(parent)
    return made


def full(app: App, parent: bool) -> None:
    """100 pages at the top, or 100 under pg_1."""
    under = "pg_1" if parent else None
    first = [past(START, "create_page", title="Parent")] if parent else []
    many = [past(START, "create_page", title=str(one), parent_id=under) for one in range(100)]
    app.reset(*first, *many)


def order(app: App, parent: str | None = None) -> list[str]:
    """The pages right under a parent, whose positions must be 1, 2, 3 and so on."""
    found = [one for one in listed(app) if one["parent_id"] == parent]
    assert [one["position"] for one in found] == list(range(1, len(found) + 1))
    return ids(found)


def test_rule_20_no_page_is_below_level_6(app: App) -> None:
    made = chain(app, 6)
    assert read(app, made[5])["path"] == [f"Level {number}" for number in range(1, 6)]
    refused(app.api.post("/pages", json={"title": "A", "parent_id": made[5]}), "too_deep")
    refused(app.happen("create_page", title="A", parent_id=made[5]), "too_deep")
    assert make(app)["id"] == "pg_7"


def test_rules_20_and_26_the_lowest_living_page_counts_in_a_move(app: App) -> None:
    long = chain(app, 4)
    short = chain(app, 3)
    refused(move(app, short[0], long[3]), "too_deep")
    good(move(app, short[0], long[2]))
    assert len(read(app, short[2])["path"]) == 5
    good(move(app, short[0], None))
    good(delete(app, short[2]))
    good(move(app, short[0], long[3]))
    assert len(read(app, short[1])["path"]) == 5
    assert len(read(app, short[2])["path"]) == 6
    sound(app)


@pytest.mark.parametrize("parent", [True, False])
def test_rule_21_at_most_100_living_pages_have_one_parent(app: App, parent: bool) -> None:
    full(app, parent)
    under = "pg_1" if parent else None
    before = kept(app)
    for position in (None, 1, 500):
        given = {"title": "A", "parent_id": under, "position": position}
        refused(app.api.post("/pages", json=given), "too_many")
    if parent:
        other = make(app, "Other")["id"]
        refused(move(app, other, under), "too_many")
        good(delete(app, "pg_50"))
        good(move(app, other, under))
    else:
        child = make(app, "Child", parent_id="pg_5")["id"]
        refused(move(app, child, None), "too_many")
        assert len(kept(app)) == len(before) + 2
        good(delete(app, "pg_50"))
        good(move(app, child, None))
    assert len(order(app, under)) == 100


def test_rules_21_and_24_a_page_moves_within_a_full_parent(app: App) -> None:
    full(app, False)
    good(move(app, "pg_1", None))
    assert order(app)[-2:] == ["pg_100", "pg_1"]
    good(move(app, "pg_1", None, position=1))
    assert refused(move(app, "pg_1", None, position=101), "bad_position")["last"] == 100


def test_rules_22_and_23_a_new_page_goes_to_its_position(app: App) -> None:
    assert refused(app.api.post("/pages", json={"title": "A", "position": 2}), "bad_position") == {
        "last": 1
    }
    one = make(app, position=1)["id"]
    two = make(app)["id"]
    three = make(app, position=1)["id"]
    four = make(app, position=2)["id"]
    five = make(app, position=5)["id"]
    assert order(app) == [three, four, one, two, five]
    for position in (7, 0, -1, 10**30):
        refusal = app.api.post("/pages", json={"title": "A", "position": position})
        assert refused(refusal, "bad_position")["last"] == 6
    for wrong in ("x", 1.5, [1]):
        refused(app.api.post("/pages", json={"title": "A", "position": wrong}), "malformed")
    assert make(app)["id"] == "pg_6"
    sound(app)


def test_rule_23_deleted_pages_do_not_count_for_the_position(app: App) -> None:
    made = [make(app)["id"] for number in range(3)]
    good(delete(app, made[0]))
    refusal = app.api.post("/pages", json={"title": "A", "position": 4})
    assert refused(refusal, "bad_position")["last"] == 3
    assert make(app, position=3)["position"] == 3


def test_rule_24_a_page_moves_with_all_that_is_under_it(app: App) -> None:
    home = make(app, "Home")["id"]
    first, last = (make(app, parent_id=home)["id"] for number in range(2))
    top = chain(app, 3)
    after = make(app, "After")["id"]
    moved = good(move(app, top[0], home, position=2))
    assert (moved["parent_id"], moved["position"], moved["path"]) == (home, 2, ["Home"])
    assert order(app, home) == [first, top[0], last]
    assert order(app) == [home, after]
    assert ids(listed(app, under=top[0])) == top[1:]
    assert read(app, top[2])["path"] == ["Home", "Level 1", "Level 2"]
    sound(app)


@pytest.mark.parametrize(
    ("page", "position", "result"),
    [
        (0, 3, [1, 2, 0, 3]),
        (0, 4, [1, 2, 3, 0]),
        (0, None, [1, 2, 3, 0]),
        (3, 1, [3, 0, 1, 2]),
        (2, 2, [0, 2, 1, 3]),
        (1, 2, [0, 1, 2, 3]),
    ],
)
def test_rule_24_a_page_moves_under_the_same_parent(
    app: App, page: int, position: int | None, result: list[int]
) -> None:
    home = make(app)["id"]
    made = [make(app, parent_id=home)["id"] for number in range(4)]
    for wrong in (0, 5):
        assert refused(move(app, made[page], home, position=wrong), "bad_position")["last"] == 4
    good(move(app, made[page], home, position=position))
    assert order(app, home) == [made[one] for one in result]


def test_rule_24_under_another_parent_one_more_position_is_allowed(app: App) -> None:
    home = make(app)["id"]
    make(app, parent_id=home)
    page = make(app)["id"]
    assert refused(move(app, page, home, position=3), "bad_position")["last"] == 2
    assert good(move(app, page, home, position=2))["position"] == 2


def test_rules_24_and_44_a_move_needs_a_parent_id_that_may_be_null(app: App) -> None:
    page = make(app, parent_id=make(app)["id"])["id"]
    for given in ({}, {"position": 1}):
        refused(app.api.post(f"/pages/{page}/move", json=given), "malformed")
        refused(app.happen("move_page", page=page, **given), "malformed")
    assert good(move(app, page, None))["parent_id"] is None


def test_rule_25_a_page_can_not_go_under_itself_or_below(app: App) -> None:
    made = chain(app, 3)
    for parent in made:
        refused(move(app, made[0], parent), "bad_parent")
        refused(move(app, made[0], parent, position=99), "bad_parent")
        refused(app.happen("move_page", page=made[0], parent_id=parent), "bad_parent")
    good(move(app, made[2], made[0]))
    good(move(app, made[1], made[2]))
    assert ids(listed(app)) == [made[0], made[2], made[1]]


def test_rule_27_a_move_to_the_same_place_changes_nothing(app: App) -> None:
    home = make(app)["id"]
    make(app, parent_id=home)
    page = make(app, parent_id=home)["id"]
    before = kept(app)
    app.time("2027-03-23T08:00:00Z").raise_for_status()
    for given in ({}, {"position": 2}):
        good(move(app, page, home, **given))
        assert kept(app) == before


def test_rule_27_a_move_takes_no_version(app: App) -> None:
    page = make(app)["id"]
    refused(move(app, page, None, version=1), "malformed")


def test_rule_23_and_25_a_parent_that_can_not_be_used(app: App) -> None:
    gone, page = make(app)["id"], make(app)["id"]
    good(delete(app, gone))
    for parent, code in (("pg_77", "unknown_page"), ("", "unknown_page"), (gone, "page_deleted")):
        refused(app.api.post("/pages", json={"title": "A", "parent_id": parent}), code)
        refused(move(app, page, parent), code)
