"""Rule 42: the list of claims, its order, pages and filters."""

from typing import Any

import pytest
from calls import file, good, receipt, refused
from claims import CHECKED, filed
from conftest import App


def ids(app: App, **filters: object) -> list[str]:
    params = {name: str(value) for name, value in filters.items()}
    return [one["id"] for one in good(app.api.get("/claims", params=params))["claims"]]


def many(count: int, first: int = 2001) -> list[dict[str, Any]]:
    """Claims filed at the same time on different days of February and March 2027."""
    days = [f"2027-02-{day:02}" for day in range(20, 29)]
    days += [f"2027-03-{day:02}" for day in range(1, 22)]
    local = "2027-03-21T10:00:00"
    claims = [filed(local, f"CLM-{first + one}", days[one]) for one in range(count)]
    return [one for claim in claims for one in claim]


def test_rule_42_the_last_filed_first(app: App) -> None:
    history = [
        *filed("2027-03-18T09:00:00", "CLM-7305", "2027-03-08"),
        *filed("2027-03-19T09:00:00", "CLM-7288", "2027-03-09"),
        *filed("2027-03-19T09:00:00", "CLM-7290", "2027-03-10"),
    ]
    good(app.reset(history=history))
    assert ids(app) == ["CLM-7290", "CLM-7288", "CLM-7305"]


def test_rule_42_numbers_are_compared_as_numbers(app: App) -> None:
    good(app.reset(history=many(3, 9998)))
    assert ids(app) == ["CLM-10000", "CLM-9999", "CLM-9998"]


@pytest.mark.parametrize(
    ("count", "sizes"), [(0, [0]), (19, [19, 0]), (20, [20, 0]), (21, [20, 1]), (30, [20, 10, 0])]
)
def test_rule_42_pages_of_twenty(app: App, count: int, sizes: list[int]) -> None:
    good(app.reset(history=many(count)))
    pages = [
        good(app.api.get("/claims", params={"page": number})) for number in range(1, len(sizes) + 1)
    ]
    assert [len(one["claims"]) for one in pages] == sizes
    assert [one["page"] for one in pages] == list(range(1, len(sizes) + 1))
    more = [count > 20 * number for number in range(1, len(sizes) + 1)]
    assert [one["more"] for one in pages] == more
    seen = [claim["id"] for one in pages for claim in one["claims"]]
    assert seen == [f"CLM-{2000 + one}" for one in range(count, 0, -1)]


def test_rule_42_pages_of_a_narrowed_list(app: App) -> None:
    good(app.reset(history=many(25)))
    file(app, policy="POL-2")
    found = good(app.api.get("/claims", params={"policy": "POL-1", "page": 2}))
    assert (len(found["claims"]), found["more"]) == (5, False)


@pytest.mark.parametrize("page", ["0", "-1", "x", "1.5", ""])
def test_rule_42_a_bad_page(app: App, page: str) -> None:
    refused(app.api.get("/claims", params={"page": page}), "malformed")


def test_rule_42_filters(app: App) -> None:
    broken = file(app, receipt(20000), description="The PHONE broke, 100% of it")
    bike = file(app, cover="repair", description="Fahrrad für Öl")
    ended = file(app, policy="POL-2", description="A phone, too")
    app.to(CHECKED)
    assert ids(app, policy="POL-1") == [bike, broken]
    assert ids(app, policy="pol-1") == ids(app, policy="POL") == ids(app, policy="POL-9") == []
    assert ids(app, status="in_review") == [broken]
    assert ids(app, status="waiting_for_documents") == [ended, bike]
    assert ids(app, status="paid") == []
    assert ids(app, q="phone") == ids(app, q="Phone") == [ended, broken]
    assert ids(app, q="öL") == ids(app, q="REPAIR") == ids(app, q="clm-1002") == [bike]
    assert ids(app, q="clm-100") == [ended, bike, broken]
    assert ids(app, q="0%") == [broken]
    assert ids(app, q="phone%of") == ids(app, q="CLM_1001") == ids(app, q="things") == []
    assert ids(app, q="phone", policy="POL-1") == [broken]
    assert ids(app, q="phone", policy="POL-1", status="waiting_for_documents") == []


def test_rule_42_an_unknown_status(app: App) -> None:
    refused(app.api.get("/claims", params={"status": "open"}), "malformed")
    refused(app.api.get("/claims", params={"status": "PAID"}), "malformed")
