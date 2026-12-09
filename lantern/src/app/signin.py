"""OAuth for the one test user: a code with PKCE, a token for an hour, a refresh token.

Tokens live by the real clock, never by the app's own date, and outlive a reset.
"""

import base64
import hashlib
import hmac
import secrets
import time
from collections.abc import Callable
from dataclasses import dataclass, field

TOKEN_S = 3600
CODE_S = 300


class Denied(Exception):
    """A sign-in step turned down, by OAuth's own name for the reason."""


@dataclass(frozen=True)
class Code:
    redirect: str
    challenge: str
    until: float


def challenge(verifier: str) -> str:
    digest = hashlib.sha256(verifier.encode()).digest()
    return base64.urlsafe_b64encode(digest).decode().rstrip("=")


def same(one: str, other: str) -> bool:
    return hmac.compare_digest(one.encode(), other.encode())


@dataclass
class SignIn:
    client_id: str
    client_secret: str
    clock: Callable[[], float] = time.time
    codes: dict[str, Code] = field(default_factory=dict)
    access: dict[str, float] = field(default_factory=dict)
    refresh: set[str] = field(default_factory=set)

    def authorize(self, client_id: str, redirect: str, asked: str, method: str) -> str:
        """The code the browser goes back with."""
        if client_id != self.client_id:
            raise Denied("unauthorized_client")
        if method != "S256" or not asked:
            raise Denied("invalid_request")
        code = secrets.token_urlsafe(24)
        self.codes[code] = Code(redirect, asked, self.clock() + CODE_S)
        return code

    def client(self, client_id: str, client_secret: str) -> None:
        if not (same(client_id, self.client_id) and same(client_secret, self.client_secret)):
            raise Denied("invalid_client")

    def exchange(self, code: str, redirect: str, verifier: str) -> dict[str, object]:
        """A code works once, for its own address and verifier."""
        held = self.codes.pop(code, None)
        if held is None or held.until <= self.clock():
            raise Denied("invalid_grant")
        if held.redirect != redirect or held.challenge != challenge(verifier):
            raise Denied("invalid_grant")
        refresh = secrets.token_urlsafe(32)
        self.refresh.add(refresh)
        return {**self.issue(), "refresh_token": refresh}

    def renew(self, refresh: str) -> dict[str, object]:
        if refresh not in self.refresh:
            raise Denied("invalid_grant")
        return self.issue()

    def issue(self) -> dict[str, object]:
        token = secrets.token_urlsafe(32)
        self.access[token] = self.clock() + TOKEN_S
        return {"access_token": token, "token_type": "Bearer", "expires_in": TOKEN_S}

    def valid(self, header: str | None) -> bool:
        kind, _, token = (header or "").partition(" ")
        return kind.lower() == "bearer" and self.access.get(token, 0) > self.clock()

    def expire(self) -> None:
        self.access.clear()

    def revoke(self) -> None:
        self.access.clear()
        self.refresh.clear()
        self.codes.clear()
