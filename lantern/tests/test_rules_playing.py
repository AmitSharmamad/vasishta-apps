"""Rules 1 to 11: times, what plays, and links."""

import copy
from pathlib import Path

import pytest
from calls import query_of, read, refused, signature, signed
from conftest import BYTES, SMALL, App, signed_in, started, title

DAY = 86_400


@pytest.mark.parametrize(
    ("given", "shown"),
    [
        ("2027-03-28T00:59:59Z", "2027-03-28T01:59:59+01:00"),
        ("2027-03-28T01:00:00Z", "2027-03-28T03:00:00+02:00"),
        ("2027-10-31T00:30:00Z", "2027-10-31T02:30:00+02:00"),
        ("2027-10-31T01:30:00Z", "2027-10-31T02:30:00+01:00"),
        ("2027-06-01T00:00:00-11:00", "2027-06-01T13:00:00+02:00"),
        ("1971-06-01T00:00:00Z", "1971-06-01T01:00:00+01:00"),
        ("2998-06-01T00:00:00Z", "2998-06-01T02:00:00+02:00"),
    ],
)
def test_rule_2_times_have_the_offset_of_their_day(app: App, given: str, shown: str) -> None:
    app.reset(titles=[title(1, "One", "one.mp4", out_at=given, made_on="1970-01-01")], series=[])
    assert read(app, "/titles/ti_1")["out_at"] == shown


def test_rule_2_the_users_time_zone_is_that_of_the_data(app: App) -> None:
    zone = {"local": "2027-03-22T13:45:00", "time_zone": "Asia/Kathmandu"}
    app.reset(now=zone)
    assert app.controls.get("/health").json() == {"now": "2027-03-22T08:00:00Z"}
    app.happen("watch", title="ti_5", at=7).raise_for_status()
    found = read(app, "/titles/ti_5")
    assert found["leaves_at"] == "2027-03-30T17:45:00+05:45"
    assert found["place"] == {"at": 7, "on": "2027-03-22T13:45:00+05:45", "watched": False}


@pytest.mark.parametrize("out_at", ["1970-12-30T00:00:00Z", "2999-01-02T00:00:00Z"])
def test_rule_2_other_years_are_refused(app: App, out_at: str) -> None:
    one = title(1, "One", "one.mp4", out_at=out_at, made_on="1970-01-01")
    refused(app.controls.post("/reset", json={**SMALL, "titles": [one]}), "malformed")


def test_rule_3_a_title_changes_state_at_its_exact_moments(app: App) -> None:
    one = title(
        1, "One", "one.mp4", out_at="2027-04-01T16:00:00Z", leaves_at="2027-04-01T16:00:01Z"
    )
    app.reset(titles=[one], series=[])
    for now, state in [
        ("2027-04-01T15:59:59Z", "coming"),
        ("2027-04-01T16:00:00Z", "out"),
        ("2027-04-01T16:00:01Z", "left"),
    ]:
        app.time(now).raise_for_status()
        assert read(app, "/titles/ti_1")["state"] == state


def test_rule_3_the_real_clock_does_not_decide(app: App) -> None:
    app.clock.at += 400 * DAY
    tokens = signed_in(app.bare)
    app.api.headers["Authorization"] = f"Bearer {tokens['access_token']}"
    assert read(app, "/titles/ti_3")["state"] == "coming"
    assert read(app, "/titles/ti_5")["state"] == "out"


@pytest.mark.parametrize(
    ("title_id", "code", "details"),
    [
        ("ti_3", "not_out_yet", {"out_at": "2027-04-01T18:00:00+02:00"}),
        ("ti_4", "has_left", {"leaves_at": "2027-03-10T13:00:00+01:00"}),
    ],
)
def test_rule_4_only_what_is_out_has_a_link_captions_and_plays(
    app: App, title_id: str, code: str, details: dict[str, str]
) -> None:
    until = int(app.clock.at) + 60
    for answer in (
        app.api.get(f"/titles/{title_id}/link"),
        app.api.get(f"/titles/{title_id}/captions"),
        app.bare.get(signed(f"{title_id}.mp4", until)),
        app.bare.get(signed(f"{title_id}.vtt", until)),
    ):
        assert refused(answer, code) == details


def test_rule_5_every_state_is_shown(app: App) -> None:
    states = {one["id"]: one["state"] for one in read(app, "/titles")["titles"]}
    assert states == {"ti_1": "out", "ti_2": "out", "ti_3": "coming", "ti_4": "left", "ti_5": "out"}
    found = read(app, "/search", q="walk")["hits"]
    assert {one["title"]["state"] for one in found} == {"out", "coming", "left"}
    assert [one["state"] for one in read(app, "/series")["series"][0]["parts"]][-1] == "coming"
    assert read(app, "/titles/ti_4")["state"] == "left"


def test_rule_6_a_link_starts_at_a_moment_only_when_given_one(app: App) -> None:
    plain = app.link("ti_1")
    assert "#" not in plain["media_url"] + plain["captions_url"]
    for at in (0, 1, 99):
        link = app.link("ti_1", at=at)
        assert link["media_url"] == f"{plain['media_url']}#t={at}"
        assert link["captions_url"] == plain["captions_url"]
    for at in (100, 101, 999_999_999):
        refused(app.api.get("/titles/ti_1/link", params={"at": at}), "bad_range")


@pytest.mark.parametrize(("title_id", "ending"), [("ti_1", "mp4"), ("ti_5", "m4a")])
def test_rule_7_the_address_and_its_signature(app: App, title_id: str, ending: str) -> None:
    link = app.link(title_id)
    until = int(app.clock.at) + DAY
    for url, file in (("media_url", f"{title_id}.{ending}"), ("captions_url", f"{title_id}.vtt")):
        assert link[url] == f"http://127.0.0.1:4113{signed(file, until)}"


def test_rule_7_a_link_lasts_to_the_edge_of_its_24_hours(app: App) -> None:
    url = app.link("ti_1")["media_url"]
    made = app.clock.at
    for later in (0.0, DAY - 1, DAY - 0.001):
        app.clock.at = made + later
        assert app.bare.get(url).status_code == 200, later
    for later in (float(DAY), DAY + 0.001, DAY * 400.0):
        app.clock.at = made + later
        refused(app.bare.get(url), "link_expired")


def test_rule_8_a_signature_changed_by_one_character_anywhere_is_refused(app: App) -> None:
    url = app.link("ti_1")["media_url"]
    start, mark = url.split("signature=")
    for at, one in enumerate(mark):
        other = "0" if one != "0" else "1"
        refused(app.bare.get(f"{start}signature={mark[:at]}{other}{mark[at + 1 :]}"), "bad_link")
    for wrong in (
        "",
        mark[:-1],
        f"{mark}0",
        f"{mark}%20",
        f"%20{mark}",
        f"{mark}%0A",
        f"{mark}%00",
    ):
        refused(app.bare.get(f"{start}signature={wrong}"), "bad_link")
    assert app.bare.get(url).status_code == 200


def test_rule_8_a_signature_fits_one_file_and_one_end(app: App) -> None:
    until = int(app.clock.at) + 60
    fits = signature("ti_1.mp4", until)
    for file, end in [
        ("ti_2.mp4", str(until)),
        ("ti_1.vtt", str(until)),
        ("ti_1.m4a", str(until)),
        ("ti_1.MP4", str(until)),
        ("ti_1", str(until)),
        ("one.mp4", str(until)),
        ("ti_1.mp4", str(until + 1)),
        ("ti_1.mp4", str(until - 1)),
        ("ti_1.mp4", f"+{until}"),
        ("ti_1.mp4", f"%20{until}"),
        ("ti_1.mp4", f"{until}.0"),
        ("ti_1.mp4", ""),
    ]:
        refused(app.bare.get(f"/media/{file}?until={end}&signature={fits}"), "bad_link")
    refused(app.bare.get(f"/media/ti_1.mp4?signature={fits}"), "bad_link")
    refused(app.bare.get(signed("ti_1.mp4", until, key="other-key")), "bad_link")


def test_rule_8_the_order_of_the_fields_and_the_number_of_uses_do_not_matter(app: App) -> None:
    given = query_of(app.link("ti_1")["media_url"])
    turned = f"/media/ti_1.mp4?signature={given['signature']}&until={given['until']}"
    for _ in range(20):
        assert app.bare.get(turned).content == BYTES["one.mp4"]


def test_rule_9_links_outlive_reset_sign_in_and_restart(tmp_path: Path, media: Path) -> None:
    kept, address = tmp_path / "kept.db", "http://127.0.0.1:4113"
    with started(kept, media, copy.deepcopy(SMALL), address) as app:
        link = app.link("ti_1", at=5)
        assert app.changes() == []
        assert read(app, "/titles/ti_1")["place"] is None
        app.controls.post("/reset").raise_for_status()
        app.happen("expire_tokens").raise_for_status()
        assert app.bare.get(link["media_url"]).content == BYTES["one.mp4"]
        app.happen("revoke_sign_in").raise_for_status()
        assert app.bare.get(link["media_url"]).content == BYTES["one.mp4"]
    with started(kept, media, copy.deepcopy(SMALL), address) as app:
        assert app.bare.get(link["media_url"]).content == BYTES["one.mp4"]
        assert app.bare.get(link["captions_url"]).status_code == 200
        app.clock.at += DAY
        refused(app.bare.get(link["media_url"]), "link_expired")


def test_rule_10_the_first_reason_is_given(app: App) -> None:
    now = int(app.clock.at)
    wrong = f"/media/ti_99.mp4?until={now - 1}&signature=0"
    for extra in ("&x=1", "&x=", "&x", "&until=1", "&signature=0", "&at=5"):
        refused(app.bare.get(wrong + extra), "malformed")
        refused(app.bare.get(signed("ti_1.mp4", now + 60) + extra), "malformed")
    refused(app.bare.request("GET", wrong, content=b"x"), "malformed")
    refused(app.bare.get(wrong), "bad_link")
    refused(app.bare.get(signed("ti_99.mp4", now)), "link_expired")
    refused(app.bare.get(signed("ti_4.mp4", now)), "link_expired")
    refused(app.bare.get(signed("ti_99.mp4", now + 1)), "not_found")
    refused(app.bare.get(signed("ti_99.vtt", now + 1)), "not_found")
    refused(app.bare.get(signed("ti_4.mp4", now + 1)), "has_left")
    refused(
        app.bare.get(signed("ti_3.mp4", now + 1), headers={"Range": "bytes=999999999-"}),
        "not_out_yet",
    )


def test_rule_11_an_open_film_is_cut_off_at_its_next_request(app: App) -> None:
    link = app.link("ti_1")
    first = app.bare.get(link["media_url"], headers={"Range": "bytes=0-9"})
    assert first.content == BYTES["one.mp4"][:10]
    app.happen("take_away", title="ti_1").raise_for_status()
    for headers in ({"Range": "bytes=10-19"}, {}, {"If-Range": first.headers["etag"]}):
        refused(app.bare.get(link["media_url"], headers=headers), "has_left")
    refused(app.bare.get(link["captions_url"]), "has_left")
    assert app.bare.head(link["media_url"]).status_code == 410
    assert app.bare.get(app.link("ti_2")["media_url"]).status_code == 200
    app.controls.post("/reset").raise_for_status()
    assert app.bare.get(link["media_url"]).status_code == 200
