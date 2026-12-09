"""Sign-in: the code with PKCE, the hour a token lasts, renewing it, and losing it."""

from typing import Any

import pytest
from calls import refused
from conftest import BACK, App, signed_in
from httpx import Response

from app.signin import challenge

VERIFIER = "w" * 50
CLIENT = {"client_id": "test-client", "client_secret": "test-secret"}


def asked(app: App, **changes: str) -> Response:
    query = {
        "response_type": "code",
        "client_id": "test-client",
        "redirect_uri": BACK,
        "state": "s 1&x",
        "code_challenge": challenge(VERIFIER),
        "code_challenge_method": "S256",
        **changes,
    }
    given = {name: value for name, value in query.items() if value}
    return app.bare.get("/oauth/authorize", params=given, follow_redirects=False)


def code(app: App) -> str:
    where = asked(app).next_request
    assert where is not None
    return where.url.params["code"]


def token(app: App, **changes: str) -> Response:
    form = {
        "grant_type": "authorization_code",
        "redirect_uri": BACK,
        "code_verifier": VERIFIER,
        **CLIENT,
        **changes,
    }
    return app.bare.post("/oauth/token", data=form)


def renew(app: App, refresh: str) -> Response:
    form = {"grant_type": "refresh_token", "refresh_token": refresh, **CLIENT}
    return app.bare.post("/oauth/token", data=form)


def rooms(app: App, access: str) -> int:
    return app.bare.get("/rooms", headers={"Authorization": f"Bearer {access}"}).status_code


def test_the_page_sends_the_browser_back_with_a_code_and_the_state(app: App) -> None:
    """Sign-in."""
    sent = asked(app)
    assert sent.is_redirect
    assert sent.next_request is not None
    assert str(sent.next_request.url).startswith(BACK)
    assert sent.next_request.url.params["state"] == "s 1&x"
    given = token(app, code=sent.next_request.url.params["code"])
    assert given.status_code == 200
    assert given.json()["expires_in"] == 3600
    assert rooms(app, given.json()["access_token"]) == 200


@pytest.mark.parametrize(
    "changes",
    [
        {"code_verifier": "x" * 50},
        {"client_secret": "wrong"},
        {"client_id": "wrong"},
        {"redirect_uri": "http://127.0.0.1:9/other"},
        {"code": "wrong"},
        {"code_verifier": ""},
    ],
)
def test_a_code_is_worth_nothing_with_a_wrong_part(app: App, changes: dict[str, str]) -> None:
    """Sign-in: PKCE and the client."""
    sent = token(app, **{"code": code(app), **changes})
    assert sent.status_code in (400, 401)
    assert "access_token" not in sent.text


def test_a_code_works_once(app: App) -> None:
    """Sign-in."""
    once = code(app)
    assert token(app, code=once).status_code == 200
    assert token(app, code=once).status_code == 400


@pytest.mark.parametrize("changes", [{"code_challenge": ""}, {"client_id": "wrong"}])
def test_no_code_is_given_without_pkce_or_to_another_client(
    app: App, changes: dict[str, str]
) -> None:
    """Sign-in."""
    sent = asked(app, **changes)
    assert "code=" not in sent.headers.get("location", "")


@pytest.mark.parametrize(
    "headers",
    [{}, {"Authorization": "Bearer wrong"}, {"Authorization": "Bearer "}, {"Authorization": "x"}],
)
def test_a_missing_or_wrong_token_gets_401_on_every_operation(
    app: App, headers: dict[str, str]
) -> None:
    """Sign-in: before anything else about the request is said."""
    calls: list[tuple[str, str]] = [
        ("GET", "/events"),
        ("GET", "/events/ev_1"),
        ("POST", "/events"),
        ("PATCH", "/events/ev_1"),
        ("POST", "/events/ev_1/cancel"),
        ("POST", "/events/ev_1/reply"),
        ("GET", "/people"),
        ("GET", "/rooms"),
        ("POST", "/free-times"),
        ("POST", "/webhooks"),
        ("DELETE", "/webhooks/wh_1"),
    ]
    for method, path in calls:
        refused(app.bare.request(method, path, headers=headers), "not_signed_in")


def test_a_refresh_token_is_no_access_token(app: App) -> None:
    """Sign-in."""
    assert rooms(app, app.tokens["refresh_token"]) == 401


def test_a_token_lasts_one_hour_and_is_renewed(app: App) -> None:
    """Sign-in."""
    app.clock.at += 3599
    assert app.api.get("/rooms").status_code == 200
    app.clock.at += 2
    refused(app.api.get("/rooms"), "not_signed_in")
    fresh = renew(app, app.tokens["refresh_token"])
    assert fresh.status_code == 200
    assert rooms(app, fresh.json()["access_token"]) == 200
    app.clock.at += 3601
    assert rooms(app, fresh.json()["access_token"]) == 401


def test_the_apps_own_date_does_not_age_a_token(app: App) -> None:
    """Sign-in: one hour of real time."""
    app.controls.put("/time", json={"now": "2027-03-25T09:00:00+01:00"}).raise_for_status()
    assert app.api.get("/rooms").status_code == 200


def test_expired_tokens_can_still_be_renewed(app: App) -> None:
    """What can happen from outside: expire_tokens."""
    other = signed_in(app.bare)
    app.happen("expire_tokens").raise_for_status()
    refused(app.api.get("/rooms"), "not_signed_in")
    assert rooms(app, other["access_token"]) == 401
    fresh: dict[str, Any] = renew(app, app.tokens["refresh_token"]).json()
    assert rooms(app, fresh["access_token"]) == 200


def test_a_revoked_sign_in_cannot_be_renewed(app: App) -> None:
    """What can happen from outside: revoke_sign_in."""
    app.happen("revoke_sign_in").raise_for_status()
    refused(app.api.get("/rooms"), "not_signed_in")
    sent = renew(app, app.tokens["refresh_token"])
    assert sent.status_code == 400
    assert "invalid_grant" in sent.text
    again = signed_in(app.bare)
    assert rooms(app, again["access_token"]) == 200
