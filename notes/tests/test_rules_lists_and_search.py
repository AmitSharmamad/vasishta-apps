"""Rules 36 to 41: the list of pages and search."""

import pytest
from calls import change, delete, good, ids, listed, make, move, past, read, refused
from conftest import NOW, App

START = "2027-03-01T09:00:00Z"
LATER = "2027-03-22T09:00:00Z"


def found(app: App, q: str) -> list[str]:
    return ids(listed(app, "/search", q=q))


def line(app: App, q: str) -> str | None:
    (only,) = listed(app, "/search", q=q)
    given: str | None = only["line"]
    return given


def test_rule_36_the_list_goes_down_the_tree(app: App) -> None:
    last = make(app, "Last")["id"]
    first = make(app, "First", position=1)["id"]
    under_last = make(app, "Under last", parent_id=last)["id"]
    second = make(app, "Second", parent_id=first)["id"]
    lowest = make(app, "Lowest", parent_id=second)["id"]
    before_second = make(app, "Before second", parent_id=first, position=1)["id"]
    assert ids(listed(app)) == [first, before_second, second, lowest, last, under_last]
    assert ids(listed(app, under=first)) == [before_second, second, lowest]
    assert listed(app, under=lowest) == []
    assert listed(app, under=second) == [
        {
            "id": lowest,
            "title": "Lowest",
            "path": ["First", "Second"],
            "parent_id": second,
            "position": 1,
            "edited_at": NOW,
        }
    ]


def test_rule_36_under_must_be_a_living_page(app: App) -> None:
    page = make(app)["id"]
    good(delete(app, page))
    refused(app.api.get("/pages", params={"under": page}), "page_deleted")
    refused(app.api.get("/pages", params={"under": "pg_77"}), "unknown_page")


def test_rule_36_positions_are_ordered_as_numbers(app: App) -> None:
    made = [make(app)["id"] for number in range(12)]
    assert ids(listed(app)) == made
    top = make(app)["id"]
    for page in made:
        good(move(app, page, top))
    assert ids(read(app, top)["subpages"]) == made


@pytest.mark.parametrize(
    "q",
    [
        "atlantico",
        "ATLÂNTICO",
        "Atla\u0302ntico",
        "lanti",
        "lisbon atlantico",
        "  atlantico   lisbon ",
        "atlantico atlantico",
        "o'neill",
        '"tomorrow"',
        "50%",
        "a.*b",
        "(draft",
        "c:\\temp",
        "$where",
        "pg_1",
        "[[pg_1]]",
        "-",
        "SAO",
    ],
)
def test_rule_37_a_page_is_found_by_every_word(app: App, q: str) -> None:
    make(app, "Harbour")
    text = 'Lisbon with O\'Neill, "tomorrow" - 50% a.*b (draft c:\\temp $where [[pg_1]] São'
    page = make(app, "Workshop Atlântico", text=text)["id"]
    make(app, "Other", text="aXXb 500 tomorrow draft pg1")
    assert found(app, q) == [page]


@pytest.mark.parametrize(
    "q",
    ["atlantico porto", '"lisbon"', "harbour", "a.b", "lis%", "lisbon-", "pg_2", "workshoplisbon"],
)
def test_rule_37_a_page_without_every_word_is_not_found(app: App, q: str) -> None:
    other = make(app, "Harbour", text="aXb")["id"]
    make(app, "Workshop Atlântico", text="Lisbon [[pg_1]]")
    assert found(app, q) == ([other] if q == "harbour" else [])


def test_rule_37_accents_written_apart_are_found(app: App) -> None:
    page = make(app, text="Atla\u0302ntico")["id"]
    for q in ("atlantico", "Atlântico", "Atla\u0302ntico"):
        assert found(app, q) == [page]
        assert line(app, q) == "Atla\u0302ntico"


def test_rule_37_a_korean_letter_is_not_found_inside_another(app: App) -> None:
    """Accents are left out of the comparison, but these are two whole letters, not one."""
    page = make(app, "\uac01")["id"]
    assert found(app, "\uac01") == [page]
    assert found(app, "\uac00") == []


def test_rule_37_only_the_newest_text_is_searched(app: App) -> None:
    page = make(app, "Page", text="apples")["id"]
    good(change(app, page, 1, text="pears"))
    assert found(app, "apples") == []
    assert found(app, "pears") == [page]
    good(delete(app, page))
    assert found(app, "pears") == []


def test_rule_38_the_length_of_q(app: App) -> None:
    page = make(app, "x" * 200)["id"]
    assert found(app, "x" * 200) == [page]
    assert found(app, "x" + " " * 199) == [page]
    for q in ("", " ", " " * 200, "x" * 201, "x" + " " * 200):
        refused(app.api.get("/search", params={"q": q}), "malformed")
    refused(app.api.get("/search"), "malformed")
    assert found(app, "\U0001f600" * 200) == []


def test_rule_39_titles_first_then_the_latest_edited_then_the_lowest_number(app: App) -> None:
    texts = [make(app, "Note", text="red fox")["id"] for number in range(3)]
    half = make(app, "Red", text="fox")["id"]
    titles = [make(app, "Fox, red")["id"] for number in range(8)]
    assert titles[-1] == "pg_12"
    assert found(app, "red fox") == [*titles, *texts, half]
    app.time(LATER).raise_for_status()
    good(change(app, half, 1, append="more"))
    good(change(app, titles[5], 1, append="red"))
    good(move(app, texts[1], None))
    expected = [titles[5], *titles[:5], *titles[6:], half, *texts]
    assert found(app, "red fox") == expected


def test_rule_40_the_line_is_the_first_with_one_of_the_words(app: App) -> None:
    page = make(app, "Trip", text="Intro\n  Porto, then Évora \nLisbon and Porto")["id"]
    assert line(app, "lisbon porto") == "  Porto, then Évora "
    assert line(app, "evora") == "  Porto, then Évora "
    assert line(app, "lisbon") == "Lisbon and Porto"
    assert line(app, "trip") is None
    assert line(app, "trip intro") == "Intro"
    (only,) = listed(app, "/search", q="trip")
    assert only == {
        "id": page,
        "title": "Trip",
        "path": [],
        "parent_id": None,
        "position": 1,
        "edited_at": NOW,
        "line": None,
    }


def test_rule_40_the_line_is_cut_after_200_characters(app: App) -> None:
    smile = "\U0001f600"
    make(app, "A", text=f"first\n{smile * 250} word")
    make(app, "B", text="é" * 194 + " exact")
    make(app, "C", text="e\u0301" * 150 + " apart")
    assert line(app, "word") == smile * 200
    assert line(app, "exact") == "é" * 194 + " exact"
    assert line(app, "apart") == "e\u0301" * 100


def test_rule_41_pages_come_50_and_search_20_at_a_time(app: App) -> None:
    app.reset(*[past(START, "create_page", title=f"Page {one}") for one in range(60)])
    for address, query, size in (("/pages", {}, 50), ("/search", {"q": "page"}, 20)):
        first = good(app.api.get(address, params=query))
        assert (len(first["pages"]), first["page"], first["more"]) == (size, 1, True)
        assert good(app.api.get(address, params={**query, "page": 1})) == first
        last = good(app.api.get(address, params={**query, "page": 60 // size + (size == 50)}))
        assert last["more"] is False
        assert last["pages"][-1]["title"] == "Page 59"
        for past_the_end in (9, 10**30):
            empty = good(app.api.get(address, params={**query, "page": past_the_end}))
            assert empty == {"pages": [], "page": past_the_end, "more": False}
    assert ids(listed(app)) == [f"pg_{one}" for one in range(1, 61)]
    assert found(app, "page") == [f"pg_{one}" for one in range(1, 61)]


def test_rule_41_exactly_full_lists_have_no_more(app: App) -> None:
    app.reset(*[past(START, "create_page", title="Page") for one in range(50)])
    assert good(app.api.get("/pages"))["more"] is False
    for page in range(1, 31):
        good(delete(app, f"pg_{page}"))
    assert good(app.api.get("/search", params={"q": "page"}))["more"] is False


def test_rule_41_a_page_of_a_list_is_a_number_from_1(app: App) -> None:
    make(app)
    for address in ("/pages", "/deleted-pages", "/pages/pg_1/versions", "/search?q=a"):
        for wrong in ("0", "-1", "x", "1.5", ""):
            parts = address.split("?q=")
            query = {"page": wrong, **({"q": parts[1]} if len(parts) > 1 else {})}
            refused(app.api.get(parts[0], params=query), "malformed")
