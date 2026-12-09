"""Sign-in: the code with PKCE, the hour a token lasts, renewing it, and losing it."""

import copy
from pathlib import Path
from urllib.parse import urlsplit

import pytest
from calls import OPERATIONS, query_of, refused
from conftest import BACK, SMALL, App, signed_in, started
from httpx import Response

from app.signin import challenge

VERIFIER = "w" * 50
CLIENT = {"client_id": "test-client", "client_secret": "test-secret"}


def asked(app: App, **changes: str) -> Response:
    """The browser at /oauth/authorize; an empty value leaves the field out."""
    query = {
        "response_type": "code",
        "client_id": "test-client",
        "redirect_uri": BACK,
        "state": "s 1&x=ü#",
        "code_challenge": challenge(VERIFIER),
        "code_challenge_method": "S256",
        **changes,
    }
    given = {name: value for name, value in query.items() if value}
    return app.bare.get("/oauth/authorize", params=given, follow_redirects=False)


def code(app: App) -> str:
    return query_of(asked(app).headers["location"])["code"]


def token(app: App, **changes: str) -> Response:
    form = {
        "grant_type": "authorization_code",
        "redirect_uri": BACK,
        "code_verifier": VERIFIER,
        **CLIENT,
        **changes,
    }
    given = {name: value for name, value in form.items() if value}
    return app.bare.post("/oauth/token", data=given)


def renew(app: App, refresh: str, **changes: str) -> Response:
    form = {"grant_type": "refresh_token", "refresh_token": refresh, **CLIENT, **changes}
    return app.bare.post("/oauth/token", data=form)


def opens(app: App, access: str) -> bool:
    answer = app.bare.get("/titles", headers={"Authorization": f"Bearer {access}"})
    if answer.status_code != 200:
        refused(answer, "not_signed_in")
    return answer.status_code == 200


def denied(answer: Response, *errors: str) -> None:
    """OAuth's own form, with no token in it."""
    assert answer.status_code in (400, 401), answer.text
    assert isinstance(answer.json()["error"], str)
    assert answer.json()["error"] in errors or not errors, answer.text
    assert "token" not in set(answer.json())


def test_sign_in_sends_the_browser_back_with_a_code_and_the_state(app: App) -> None:
    answer = asked(app)
    assert answer.is_redirect
    where = answer.headers["location"]
    assert where.startswith(f"{BACK}?")
    given = query_of(where)
    assert (set(given), given["state"]) == ({"code", "state"}, "s 1&x=ü#")
    tokens = token(app, code=given["code"])
    assert tokens.status_code == 200
    assert tokens.json()["expires_in"] == 3600
    assert tokens.json()["token_type"].lower() == "bearer"
    assert opens(app, tokens.json()["access_token"])


def test_sign_in_keeps_the_query_of_the_address_to_go_back_to(app: App) -> None:
    where = asked(app, redirect_uri=f"{BACK}?a=1").headers["location"]
    assert urlsplit(where).path == "/back"
    assert set(query_of(where)) == {"a", "code", "state"}


@pytest.mark.parametrize(
    "changes",
    [
        {"code_verifier": "x" * 50},
        {"code_verifier": ""},
        {"client_secret": "wrong"},
        {"client_secret": ""},
        {"client_id": "wrong"},
        {"redirect_uri": "http://127.0.0.1:9/other"},
        {"code": "wrong"},
        {"code": ""},
        {"grant_type": "password"},
        {"grant_type": ""},
    ],
)
def test_sign_in_a_code_is_worth_nothing_with_a_wrong_part(
    app: App, changes: dict[str, str]
) -> None:
    denied(token(app, **{"code": code(app), **changes}))


@pytest.mark.parametrize(
    "changes",
    [
        {"code_challenge": ""},
        {"client_id": "wrong"},
        {"client_id": ""},
        {"response_type": "token"},
        {"code_challenge_method": "plain"},
        {"redirect_uri": ""},
    ],
)
def test_sign_in_gives_no_code_for_a_wrong_request(app: App, changes: dict[str, str]) -> None:
    answer = asked(app, **changes)
    assert "code=" not in answer.headers.get("location", "")
    assert answer.status_code < 500


def test_sign_in_a_code_works_once(app: App) -> None:
    once = code(app)
    assert token(app, code=once).status_code == 200
    denied(token(app, code=once), "invalid_grant")


def test_sign_in_a_code_works_within_five_minutes(app: App) -> None:
    early, late = code(app), code(app)
    app.clock.at += 299
    assert token(app, code=early).status_code == 200
    app.clock.at += 2
    denied(token(app, code=late), "invalid_grant")


@pytest.mark.parametrize(
    "header", [None, "Bearer wrong", "Bearer ", "Bearer", "", "x", "Basic dGVzdDp0ZXN0", "Bearer é"]
)
def test_sign_in_a_missing_or_wrong_token_gets_401_on_every_operation(
    app: App, header: str | None
) -> None:
    headers = {} if header is None else {b"Authorization": header.encode()}
    for path in OPERATIONS:
        refused(app.bare.get(path, headers=headers), "not_signed_in")


def test_sign_in_only_the_header_and_the_whole_token_count(app: App) -> None:
    access = app.tokens["access_token"]
    assert opens(app, access)
    for other in (access[:-1], f"{access}x", access.swapcase(), app.tokens["refresh_token"]):
        assert not opens(app, other)
    refused(app.bare.get(f"/titles?access_token={access}"), "not_signed_in")


def test_sign_in_a_token_lasts_one_hour_and_is_renewed(app: App) -> None:
    app.clock.at += 3599
    assert opens(app, app.tokens["access_token"])
    app.clock.at += 2
    assert not opens(app, app.tokens["access_token"])
    app.clock.at += 90 * 86_400
    fresh = renew(app, app.tokens["refresh_token"])
    assert fresh.status_code == 200
    access = fresh.json()["access_token"]
    app.clock.at += 3599
    assert opens(app, access)
    app.clock.at += 2
    assert not opens(app, access)


def test_sign_in_is_not_aged_by_the_apps_own_time(app: App) -> None:
    app.time("2028-03-25T09:00:00+01:00").raise_for_status()
    assert opens(app, app.tokens["access_token"])


def test_sign_in_is_not_renewed_with_a_wrong_part(app: App) -> None:
    refresh = app.tokens["refresh_token"]
    denied(renew(app, "wrong"), "invalid_grant")
    denied(renew(app, app.tokens["access_token"]), "invalid_grant")
    denied(renew(app, refresh, client_secret="wrong"))
    denied(renew(app, refresh, client_id="wrong"))
    assert renew(app, refresh).status_code == 200


def test_sign_in_expired_tokens_can_still_be_renewed(app: App) -> None:
    other = signed_in(app.bare)
    assert app.happen("expire_tokens").json() == {"done": "expire_tokens"}
    assert not opens(app, app.tokens["access_token"])
    assert not opens(app, other["access_token"])
    assert opens(app, renew(app, app.tokens["refresh_token"]).json()["access_token"])


def test_sign_in_a_revoked_one_cannot_be_renewed(app: App) -> None:
    fresh = renew(app, app.tokens["refresh_token"]).json()
    assert app.happen("revoke_sign_in").json() == {"done": "revoke_sign_in"}
    for tokens in (app.tokens, fresh):
        assert not opens(app, tokens["access_token"])
        if "refresh_token" in tokens:
            denied(renew(app, tokens["refresh_token"]), "invalid_grant")
    assert opens(app, signed_in(app.bare)["access_token"])


def test_sign_in_outlives_a_reset(app: App) -> None:
    app.controls.post("/reset").raise_for_status()
    assert opens(app, app.tokens["access_token"])
    assert renew(app, app.tokens["refresh_token"]).status_code == 200


def test_sign_in_does_not_outlive_a_restart(tmp_path: Path, media: Path) -> None:
    kept = tmp_path / "kept.db"
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        before = app.tokens
    with started(kept, media, copy.deepcopy(SMALL), "http://x") as app:
        assert not opens(app, before["access_token"])
        denied(renew(app, before["refresh_token"]), "invalid_grant")


def test_sign_in_and_links_open_nothing_of_each_other(app: App) -> None:
    link = query_of(app.link("ti_1")["media_url"])
    assert not opens(app, link["signature"])
    refused(app.api.get("/media/ti_1.mp4"), "bad_link")
    refused(app.bare.get(f"/titles?until={link['until']}&signature={link['signature']}"),
            "not_signed_in")  # fmt: skip
