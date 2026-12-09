"""Rules 28 to 35: deleting and bringing back, in every order."""

from copy import deepcopy
from itertools import permutations

import pytest
from calls import (
    change,
    delete,
    good,
    ids,
    listed,
    make,
    move,
    past,
    read,
    refused,
    restore,
    restore_version,
)
from checks import everything_matches, gone_view, holds, kept, sound
from conftest import NOW, App
from model import Notes

LATER = "2027-03-22T09:00:00Z"
START = "2027-03-01T09:00:00Z"


class Both:
    """The app and the model, given the same actions and compared after each."""

    def __init__(self, app: App) -> None:
        self.app = app
        self.model = Notes(NOW)

    def make(self, title: str, parent: str | None = None) -> str:
        assert self.model.create_page(title, "", parent) is None
        return str(make(self.app, title, parent_id=parent)["id"])

    def delete(self, page: str) -> None:
        answer = delete(self.app, page)
        code = self.model.delete_page(page)
        if code:
            refused(answer, code)
        else:
            gone = [gone_view(self.model, one) for one in self.model.tree(self.model.named(page))]
            assert good(answer) == {"deleted": gone}

    def restore(self, page: str) -> None:
        answer = restore(self.app, page)
        code = self.model.restore_page(page)
        if code:
            refused(answer, code)
        else:
            assert good(answer) == read(self.app, page)

    def match(self) -> None:
        assert kept(self.app) == self.model.records()
        sound(self.app)


def family(both: Both) -> list[str]:
    """top > (a, b > (c, d)), and a page before and after top."""
    both.make("Before")
    top = both.make("Top")
    a = both.make("A", top)
    b = both.make("B", top)
    c, d = both.make("C", b), both.make("D", b)
    both.make("After")
    return [top, a, b, c, d]


def test_rule_28_deleting_takes_every_living_page_below(app: App) -> None:
    both = Both(app)
    top, a, b, c, d = family(both)
    app.time(LATER).raise_for_status()
    gone = good(delete(app, top))["deleted"]
    assert ids(gone) == [top, a, b, c, d]
    assert {(one["deleted_at"], one["deleted_with"]) for one in gone} == {(LATER, top)}
    assert gone[3]["path"] == ["Top", "B"]
    assert [(one["title"], one["position"]) for one in listed(app)] == [("Before", 1), ("After", 2)]
    assert (read(app, top)["position"], read(app, d)["position"]) == (2, 2)
    assert read(app, d)["parent_id"] == b


@pytest.mark.parametrize("outside", [True, False])
def test_rule_29_a_page_deleted_before_stays_as_it_was(app: App, outside: bool) -> None:
    both = Both(app)
    top, a, b, c, d = family(both)
    good(delete(app, b))
    app.time(LATER).raise_for_status()
    answer = app.happen("delete_page", page=top) if outside else delete(app, top)
    assert ids(good(answer)["deleted"]) == [top, a]
    for page in (b, c, d):
        found = read(app, page)
        assert (found["deleted_at"], found["deleted_with"]) == (NOW, b)
    assert ids(listed(app, "/deleted-pages")) == [top, a, b, c, d]
    good(restore(app, top))
    assert ids(listed(app, "/deleted-pages")) == [b, c, d]
    assert ids(good(restore(app, b))["subpages"]) == [c, d]
    assert ids(read(app, top)["subpages"]) == [a, b]
    sound(app)


@pytest.mark.parametrize("first", list(permutations(range(5), 2)))
def test_rules_28_to_33_two_deletions_restored_in_every_order(
    app: App, first: tuple[int, int]
) -> None:
    app.reset()
    start = Both(app)
    pages = family(start)
    for one in first:
        start.delete(pages[one])
    history = [
        past(NOW, "create_page", title=one["title"], parent_id=one["parent_id"])
        for one in start.model.pages
    ]
    gone = [pages[one] for one in first]
    history += [
        past(NOW, "delete_page", page=page)
        for page in gone
        if start.model.named(page)["deleted_with"] == page
    ]
    for order in permutations(range(5), 3):
        app.reset(*history)
        both = Both(app)
        both.model = deepcopy(start.model)
        for one in order:
            both.restore(pages[one])
        assert kept(app) == both.model.records()
        holds(kept(app))
    everything_matches(app, both.model)


def test_rules_28_to_33_the_whole_tree_deleted_and_restored_in_every_order(app: App) -> None:
    for order in permutations(range(5)):
        app.reset()
        both = Both(app)
        pages = family(both)
        for one in order:
            both.delete(pages[one])
        for one in reversed(order):
            both.restore(pages[one])
        assert kept(app) == both.model.records()
        for one in order:
            both.delete(pages[one])
        for one in order:
            both.restore(pages[one])
        assert kept(app) == both.model.records()
    both.match()


def test_rule_31_a_page_goes_back_to_the_position_it_had(app: App) -> None:
    made = [make(app)["id"] for number in range(4)]
    good(delete(app, made[1]))
    new = make(app, position=1)["id"]
    assert good(restore(app, made[1]))["position"] == 2
    assert ids(listed(app)) == [new, made[1], made[0], made[2], made[3]]


def test_rule_31_a_page_goes_last_when_there_are_fewer_pages(app: App) -> None:
    made = [make(app)["id"] for number in range(4)]
    good(delete(app, made[3]))
    good(delete(app, made[0]))
    good(delete(app, made[1]))
    assert good(restore(app, made[3]))["position"] == 2
    assert ids(listed(app)) == [made[2], made[3]]


def test_rule_31_a_page_goes_back_under_a_parent_that_moved(app: App) -> None:
    home, other = make(app, "Home")["id"], make(app, "Other")["id"]
    page = make(app, "Page", parent_id=home)["id"]
    good(delete(app, page))
    good(move(app, home, other))
    assert read(app, page)["path"] == ["Other", "Home"]
    good(change(app, home, 1, title="Flat"))
    assert good(restore(app, page))["path"] == ["Other", "Flat"]


def test_rule_32_a_page_whose_parent_is_deleted_goes_to_the_top_and_stays(app: App) -> None:
    both = Both(app)
    top, a, b, c, d = family(both)
    both.delete(top)
    back = good(restore(app, b))
    assert (back["parent_id"], back["position"], back["path"]) == (None, 3, [])
    assert ids(back["subpages"]) == [c, d]
    assert ids(good(restore(app, top))["subpages"]) == [a]
    assert read(app, b)["parent_id"] is None
    assert [one["title"] for one in listed(app)] == ["Before", "Top", "A", "After", "B", "C", "D"]
    good(delete(app, top))
    assert read(app, b)["deleted_at"] is None


def test_rule_33_pages_restored_below_are_counted_again_from_1(app: App) -> None:
    home = make(app)["id"]
    made = [make(app, parent_id=home)["id"] for number in range(4)]
    good(delete(app, home))
    good(restore(app, made[0]))
    good(restore(app, made[2]))
    good(restore(app, home))
    assert ids(read(app, home)["subpages"]) == [made[1], made[3]]
    assert [read(app, made[one])["position"] for one in (1, 3)] == [1, 2]
    sound(app)


@pytest.mark.parametrize("astray", [True, False])
def test_rule_33_a_restore_with_no_room_is_refused(app: App, astray: bool) -> None:
    at_top = [past(START, "create_page", title=str(one)) for one in range(99)]
    home = past(START, "create_page", title="Home")
    under = past(START, "create_page", title="Under", parent_id="pg_100")
    gone = past(START, "delete_page", page="pg_100")
    one_more = past(START, "create_page", title="One more")
    app.reset(*at_top, home, under, gone, one_more)
    before = kept(app)
    page = "pg_101" if astray else "pg_100"
    refused(restore(app, page), "too_many")
    assert kept(app) == before
    good(delete(app, "pg_1"))
    assert good(restore(app, page))["position"] == 100


def test_rules_20_and_33_a_restore_below_level_6_is_refused(app: App) -> None:
    parent = make(app)["id"]
    branch = make(app, parent_id=parent)["id"]
    leaf = make(app, parent_id=branch)["id"]
    good(delete(app, branch))
    deep = None
    for number in range(4):
        deep = make(app, str(number), parent_id=deep)["id"]
    good(move(app, parent, deep))
    before = kept(app)
    refused(restore(app, branch), "too_deep")
    assert kept(app) == before
    good(restore(app, leaf))
    assert read(app, leaf)["parent_id"] is None
    assert len(good(restore(app, branch))["path"]) == 5
    sound(app)


def test_rule_34_a_deleted_page_can_be_read_but_not_changed(app: App) -> None:
    home = make(app, "Home", text="one")["id"]
    first = make(app, "First", parent_id=home)["id"]
    second = make(app, "Second", parent_id=home)["id"]
    good(change(app, home, 1, text="two"))
    good(delete(app, first))
    good(delete(app, home))
    before = kept(app)
    found = read(app, home)
    assert (found["text"], found["deleted_at"], found["deleted_with"]) == ("two", NOW, home)
    assert found["subpages"] == [{"id": second, "title": "Second"}]
    assert read(app, second)["path"] == ["Home"]
    assert len(listed(app, f"/pages/{home}/versions")) == 2
    assert good(app.api.get(f"/pages/{home}/versions/1"))["text"] == "one"
    for answer in (
        change(app, home, 2, title="A"),
        change(app, home, 1, title=""),
        move(app, home, None),
        move(app, home, "pg_77"),
        delete(app, home),
        delete(app, second),
        app.api.post("/pages", json={"title": "A", "parent_id": home}),
        restore_version(app, home, 1, 2),
        restore_version(app, home, 1, 1),
        app.happen("change_page", page=home, title="A"),
        app.happen("delete_page", page=home),
        app.happen("move_page", page=home, parent_id=None),
    ):
        refused(answer, "page_deleted")
    refused(app.api.get("/pages", params={"under": home}), "page_deleted")
    assert kept(app) == before


def test_rule_34_a_living_page_can_not_be_restored(app: App) -> None:
    page = make(app)["id"]
    refused(restore(app, page), "not_deleted")
    refused(app.happen("restore_page", page=page), "not_deleted")
    good(delete(app, page))
    good(restore(app, page))
    refused(restore(app, page), "not_deleted")


def test_rule_35_deleted_pages_come_latest_first_then_by_number(app: App) -> None:
    made = [make(app, f"Page {number}")["id"] for number in range(12)]
    good(move(app, made[1], made[11]))
    good(delete(app, made[5]))
    app.time(LATER).raise_for_status()
    good(delete(app, made[11]))
    good(delete(app, made[9]))
    good(delete(app, made[0]))
    found = listed(app, "/deleted-pages")
    assert ids(found) == [made[one] for one in (0, 1, 9, 11, 5)]
    assert found[1] == {
        "id": made[1],
        "title": "Page 1",
        "path": ["Page 11"],
        "deleted_at": LATER,
        "deleted_with": made[11],
    }
    assert not set(ids(found)) & set(ids(listed(app)))
    assert not set(ids(found)) & set(ids(listed(app, "/search", q="page")))


def test_rules_35_and_41_deleted_pages_come_50_at_a_time(app: App) -> None:
    top = [past(START, "create_page", title="Top")]
    under = [past(START, "create_page", title="A", parent_id="pg_1") for number in range(50)]
    app.reset(*top, *under, past(START, "delete_page", page="pg_1"))
    first = good(app.api.get("/deleted-pages"))
    assert (len(first["pages"]), first["page"], first["more"]) == (50, 1, True)
    second = good(app.api.get("/deleted-pages", params={"page": 2}))
    assert (ids(second["pages"]), second["page"], second["more"]) == (["pg_51"], 2, False)
    third = good(app.api.get("/deleted-pages", params={"page": 3}))
    assert third == {"pages": [], "page": 3, "more": False}
