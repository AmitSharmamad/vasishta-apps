"""Real playback: a headless Chrome with a fresh profile opens the links that the app gives."""

from collections.abc import Iterator
from urllib.parse import urlencode

import pytest
from conftest import HERE, App
from playwright.sync_api import Error, Page, Response, sync_playwright

#: The second the film is at, once it has a picture and has moved on from `from`.
MOVED = """from => { const v = document.querySelector('video');
  return v && v.readyState >= 2 && v.currentTime > from && v.currentTime }"""
#: How many different colours the picture now shown has, so that black alone does not pass.
COLOURS = """() => { const v = document.querySelector('video');
  const c = document.createElement('canvas');
  c.width = 64; c.height = 36; const pen = c.getContext('2d'); pen.drawImage(v, 0, 0, 64, 36);
  return new Set(new Uint32Array(pen.getImageData(0, 0, 64, 36).data.buffer)).size }"""


@pytest.fixture
def page() -> Iterator[Page]:
    with sync_playwright() as play:
        try:
            browser = play.chromium.launch(channel="chrome")
        except Error as error:
            if "is not found" not in str(error):
                raise
            pytest.skip("there is no Chrome on this machine")
        yield browser.new_page(viewport={"width": 640, "height": 360})
        browser.close()


def moved(page: Page, start: float) -> float:
    """Plays until the film is past this second."""
    page.evaluate("() => { const v = document.querySelector('video'); v.muted = true; v.play() }")
    found: float = page.wait_for_function(MOVED, arg=start, timeout=10_000).json_value()
    return found


def jump(page: Page, to: float) -> None:
    page.evaluate("to => { document.querySelector('video').currentTime = to }", to)


def test_a_film_opens_plays_and_jumps(real: App, page: Page) -> None:
    answers: list[Response] = []
    page.on("response", lambda one: answers.append(one))
    page.goto(real.link("ti_8")["media_url"])
    first = moved(page, 0)
    assert first < 5
    assert moved(page, first + 1) < 10
    assert page.evaluate("document.querySelector('video').duration") == 61
    size = "(v => [v.videoWidth, v.videoHeight])(document.querySelector('video'))"
    assert page.evaluate(size) == [640, 360]
    jump(page, 50)
    assert 50 < moved(page, 50.5) < 55
    assert page.evaluate(COLOURS) > 20
    jump(page, 20)
    assert 20 < moved(page, 20.5) < 25
    jump(page, 59.5)
    page.wait_for_function("document.querySelector('video').ended", timeout=10_000)
    assert 206 in {one.status for one in answers if "/media/" in one.url} <= {200, 206}


def test_a_link_to_a_moment_starts_there(real: App, page: Page) -> None:
    page.goto(real.link("ti_12", at=30)["media_url"])
    assert 30 <= moved(page, 30.2) < 35


def test_sound_alone_plays_from_a_moment(real: App, page: Page) -> None:
    page.goto(real.link("ti_21", at=20)["media_url"])
    assert 20 <= moved(page, 20.5) < 25
    assert page.evaluate("document.querySelector('video').duration") == 37


def test_a_link_that_cannot_play_shows_the_error(real: App, page: Page) -> None:
    url = real.link("ti_8")["media_url"]
    real.happen("take_away", title="ti_8").raise_for_status()
    answer = page.goto(url)
    assert answer is not None
    assert (answer.status, answer.json()["error"]["code"]) == (410, "has_left")


def test_captions_show_at_their_time(real: App, page: Page) -> None:
    link = real.link("ti_16", at=8)
    address = link["media_url"].split("/media/")[0]
    html = (HERE / "tests/player.html").read_text()
    page.route("**/player.html", lambda route: route.fulfill(body=html, content_type="text/html"))
    given = urlencode({"media": link["media_url"], "captions": link["captions_url"]})
    page.goto(f"{address}/player.html#{given}")
    expected = real.api.get("/titles/ti_16/captions").json()["captions"]
    cues = "[...document.querySelector('video').textTracks[0].cues]"
    page.wait_for_function("(document.querySelector('video').textTracks[0].cues || []).length")
    read = f"{cues}.map(c => ({{start: c.startTime, end: c.endTime, text: c.text}}))"
    assert page.evaluate(read) == expected
    for one in (expected[3], expected[-1]):
        jump(page, one["start"] + 0.2)
        moved(page, one["start"] + 0.5)
        active = "document.querySelector('video').textTracks[0].activeCues[0].text"
        assert page.evaluate(active) == one["text"]
