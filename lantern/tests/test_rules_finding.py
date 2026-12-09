"""Rules 19 to 30: lists, captions over a period, search, and series."""

from typing import Any

import pytest
from calls import hits, ids, listed, read, refused
from conftest import HERE, App, said, title

NEW = "2027-03-20T12:00:00Z"
LEFT = "2027-03-21T12:00:00Z"
COMING = "2027-04-20T12:00:00Z"


def file(number: int) -> str:
    """The small library has files for five titles."""
    return ("one.mp4", "two.mp4", "three.mp4", "four.mp4", "talk.m4a")[number - 1]


def library(app: App, *titles: dict[str, Any]) -> None:
    app.reset(titles=list(titles), series=[])


def test_rule_19_the_latest_out_comes_first_then_the_lower_number(app: App) -> None:
    library(
        app,
        title(10, "Ten", file(1)),
        title(9, "Nine", file(2)),
        title(2, "Two", file(3), out_at=NEW),
        title(1, "One", file(4), out_at="2027-03-01T11:59:59Z"),
        title(30, "Thirty", file(5), out_at=COMING),
    )
    assert listed(app) == ["ti_30", "ti_2", "ti_9", "ti_10", "ti_1"]


def test_rule_19_all_filters_must_fit(app: App) -> None:
    assert listed(app, kind="sound") == ["ti_5"]
    assert listed(app, kind="film", state="out") == ["ti_1", "ti_2"]
    assert listed(app, series="se_1", state="coming") == ["ti_3"]
    assert listed(app, channel="Channel A", state="left") == ["ti_4"]
    assert listed(app, channel="Channel A", kind="sound") == []
    assert listed(app, channel="Channel B", series="se_1") == []


def test_rule_19_lengths_are_included(app: App) -> None:
    lengths = {1: 9, 2: 10, 3: 11}
    library(
        app,
        *(
            title(one, "T", file(one), seconds=seconds, chapters=[{"start": 0, "name": "A"}])
            for one, seconds in lengths.items()
        ),
    )
    assert listed(app, min_seconds=10) == ["ti_2", "ti_3"]
    assert listed(app, max_seconds=10) == ["ti_1", "ti_2"]
    assert listed(app, min_seconds=10, max_seconds=10) == ["ti_2"]
    assert listed(app, min_seconds=0) == ["ti_1", "ti_2", "ti_3"]
    assert listed(app, max_seconds=0) == []
    refused(app.api.get("/titles?min_seconds=11&max_seconds=10"), "bad_range")


def test_rule_20_a_channel_is_its_whole_name(app: App) -> None:
    library(
        app,
        title(1, "One", file(1), channel="Café Zürich"),
        title(2, "Two", file(2), channel="Café"),
    )
    for name in ("Café Zürich", "CAFÉ ZÜRICH", "cafe zurich", "Café Zürich"):
        assert listed(app, channel=name) == ["ti_1"], name
    assert listed(app, channel="cafe") == ["ti_2"]
    for name in ("Zürich", "Zürich Café", "Café-Zürich", "CaféZürich", "Café Zürich!", "Caf"):
        details = refused(app.api.get("/titles", params={"channel": name}), "unknown_channel")
        assert [sorted(one) for one in details.values()] == [["Café", "Café Zürich"]], name


def test_rule_20_a_series_is_an_id(app: App) -> None:
    assert listed(app, series="se_1") == ["ti_3", "ti_1", "ti_2"]
    for one in ("se_2", "se_01", "SE_1", "Walks", "ti_1"):
        details = refused(app.api.get("/titles", params={"series": one}), "unknown_series")
        assert "se_1" in str(details)


def test_rule_21_ten_to_a_page(real: App) -> None:
    pages = [read(real, "/titles", page=page) for page in (1, 2, 3, 4, 999_999_999)]
    assert [len(one["titles"]) for one in pages] == [10, 10, 6, 0, 0]
    assert [one["more"] for one in pages] == [True, True, False, False, False]
    assert len({one for page in pages for one in ids(page["titles"])}) == 26
    assert read(real, "/titles") == pages[0]


@pytest.mark.parametrize("count", [9, 10, 11, 20, 21])
def test_rule_21_more_is_true_only_when_there_is_more(real: App, count: int) -> None:
    files = sorted(one.name for one in (HERE / "media").iterdir())[:count]
    titles = [title(number, "Same", one) for number, one in enumerate(files, 1)]
    real.reset(titles=titles, series=[])
    for path, name, query in (("/titles", "titles", {}), ("/search", "hits", {"q": "same"})):
        for page in (1, 2, 3):
            answer = read(real, path, page=page, **query)
            assert len(answer[name]) == min(10, max(0, count - 10 * (page - 1)))
            assert answer["more"] == (count > 10 * page)


def starts(app: App, **query: int) -> list[int]:
    return [one["start"] for one in read(app, "/titles/ti_1/captions", **query)["captions"]]


def test_rule_22_captions_that_share_time_with_the_range(app: App) -> None:
    spoken = said((0, 2, "a"), (5, 10, "b"), (10, 15, "c"), (98, 100, "d"))
    library(app, title(1, "One", file(1), captions=spoken))
    assert read(app, "/titles/ti_1/captions") == {"captions": spoken}
    assert starts(app, to=1) == [0]
    assert starts(app, from_=1, to=5) == [0]
    assert starts(app, from_=2, to=5) == []
    assert starts(app, from_=2, to=6) == [5]
    assert starts(app, from_=9, to=10) == [5]
    assert starts(app, from_=9, to=11) == [5, 10]
    assert starts(app, from_=10, to=11) == [10]
    assert starts(app, from_=15) == [98]
    assert starts(app, from_=99) == [98]
    assert starts(app, from_=99, to=100) == [98]
    assert starts(app, from_=6, to=7) == [5]
    assert starts(app, to=999_999_999) == [0, 5, 10, 98]


@pytest.mark.parametrize(
    "query", ["from=100", "from=100&to=200", "from=5&to=5", "from=6&to=5", "to=0", "from=999999999"]
)
def test_rule_22_ranges_without_time(app: App, query: str) -> None:
    refused(app.api.get(f"/titles/ti_1/captions?{query}"), "bad_range")


@pytest.mark.parametrize(
    ("text", "q"),
    [
        ("Pastéis", "PASTEIS"),
        ("pasteis", "PASTÉIS"),
        ("Pastéis", "pastéis"),
        ("pastéis", "pastéis"),
        ("Große Straße", "GROSSE STRASSE"),
        ("GROẞE", "große"),
        ("Strasse", "straße"),
        ("ΟΔΟΣ", "οδός"),
        ("don't", "don t"),
        ("don't", "t'don"),
        ("one_two", "two"),
        ("1.5 bar", "5"),
        ("mp3", "MP3"),
        ("a—b…c", "c b a"),
        ("left/right", "right"),
        ("🐈cat🐈", "cat"),
        ("猫が好き", "猫が好き"),
        ("Đà Nẵng ở đây", "nang"),
    ],
)
def test_rule_23_the_same_words(app: App, text: str, q: str) -> None:
    library(app, title(1, text, file(1)))
    assert hits(app, q) == ["ti_1"]


@pytest.mark.parametrize(
    ("text", "q"),
    [
        ("radiators", "radiator"),
        ("radiator", "radiators"),
        ("radiator", "radi"),
        ("radiator", "iator"),
        ("mp3", "mp"),
        ("mp3", "3"),
        ("don't", "dont"),
        ("1.5", "15"),
        ("foot path", "footpath"),
        ("radiator", "radiator key"),
        ("radiator", "%radiator% x"),
    ],
)
def test_rule_24_only_whole_words_count(app: App, text: str, q: str) -> None:
    library(app, title(1, text, file(1)))
    assert hits(app, q) == []


def test_rule_24_order_and_repeats_do_not_matter(app: App) -> None:
    assert hits(app, "walk one") == hits(app, "ONE, walk! one one walk") == ["ti_1"]


def test_rule_25_all_words_stand_in_one_place(app: App) -> None:
    library(
        app,
        title(
            1,
            "Alpha beta",
            file(1),
            channel="Kanal",
            description="Gamma delta",
            chapters=[{"start": 0, "name": "Kapitel"}],
            captions=said((0, 5, "epsilon zeta"), (5, 9, "eta theta")),
        ),
    )
    for q in ("alpha beta", "delta gamma", "epsilon zeta", "theta eta"):
        assert hits(app, q) == ["ti_1"], q
    for q in ("beta gamma", "alpha epsilon", "zeta eta", "Kanal", "Kapitel", "film", "ti_1", "en"):
        assert hits(app, q) == [], q


def test_rule_25_the_name_of_a_series_is_not_searched(app: App) -> None:
    assert hits(app, "Walks") == []


def test_rule_26_captions_are_searched_only_while_a_title_is_out(app: App) -> None:
    spoken = said((3, 5, "Same word"))
    library(
        app,
        title(1, "Left", file(1), captions=spoken, leaves_at=LEFT),
        title(2, "Coming", file(2), captions=spoken, out_at=COMING),
        title(3, "Coming same word", file(3), captions=spoken, out_at=COMING),
        title(4, "Out", file(4), captions=spoken, leaves_at="2027-03-25T12:00:00Z"),
    )
    found = read(app, "/search", q="same word")["hits"]
    assert [(one["title"]["id"], one["found_in"], one["moments"]) for one in found] == [
        ("ti_3", ["title"], []),
        ("ti_4", ["captions"], spoken),
    ]
    app.time("2027-03-25T12:00:00Z").raise_for_status()
    assert hits(app, "same word") == ["ti_3"]
    app.time(COMING).raise_for_status()
    assert hits(app, "same word") == ["ti_3", "ti_2"]


def test_rule_27_a_hit_says_where_and_gives_every_moment(app: App) -> None:
    spoken = said((1, 3, "Cat, dog."), (3, 4, "cat"), (6, 9, "DOG and cät"), (9, 12, "dog"))
    one = title(1, "Dog cat", file(1), description="A cat? A dog!", captions=spoken)
    library(app, one)
    (hit,) = read(app, "/search", q="cat dog")["hits"]
    assert hit["found_in"] == ["title", "description", "captions"]
    assert hit["moments"] == [spoken[0], spoken[2]]
    shown = read(app, "/titles/ti_1")
    del shown["chapters"]
    assert hit["title"] == shown


def test_rule_28_title_then_description_then_captions(app: App) -> None:
    library(
        app,
        title(1, "x", file(1), captions=said((0, 1, "word")), out_at=NEW),
        title(2, "x", file(2), description="word", out_at="2027-03-19T12:00:00Z"),
        title(3, "word", file(3), out_at="2027-02-01T12:00:00Z"),
        title(4, "Word", file(4), captions=said((0, 1, "word")), out_at="2027-02-02T12:00:00Z"),
        title(5, "x", file(5), description="word", captions=said((0, 1, "word")), out_at=NEW),
    )
    assert hits(app, "word") == ["ti_4", "ti_3", "ti_5", "ti_2", "ti_1"]


@pytest.mark.parametrize("q", [" ", "...", "'", "🐈", "_", "́", "+"])
def test_rule_29_a_search_without_a_word(app: App, q: str) -> None:
    refused(app.api.get("/search", params={"q": q}), "bad_search")


@pytest.mark.parametrize("one", ["a", "é", "猫", "\U00020000", "ß"])
def test_rule_29_up_to_200_characters(app: App, one: str) -> None:
    assert hits(app, one * 200) == []
    refused(app.api.get("/search", params={"q": one * 201}), "malformed")


def test_rule_30_series_and_parts_by_number(app: App) -> None:
    app.reset(
        series=[{"id": "se_10", "name": "A"}, {"id": "se_9", "name": "B"}],
        titles=[
            title(1, "Two", file(1), series="se_10", part=2, out_at="2027-02-01T12:00:00Z"),
            title(2, "Three", file(2), series="se_10", part=3, leaves_at=LEFT),
            title(3, "One", file(3), series="se_10", part=1, out_at=COMING),
            title(4, "Only", file(4), series="se_9", part=1),
        ],
    )
    found = read(app, "/series")["series"]
    assert [(one["id"], one["name"], ids(one["parts"])) for one in found] == [
        ("se_9", "B", ["ti_4"]),
        ("se_10", "A", ["ti_3", "ti_1", "ti_2"]),
    ]
    assert found[1]["parts"][0]["series"] == {"id": "se_10", "name": "A", "part": 1, "parts": 3}
