"""HTTP basic for the one user."""

import base64
import binascii
import hmac


class SignIn:
    def __init__(self, username: str, password: str) -> None:
        self.wanted = f"{username}:{password}".encode()

    def valid(self, header: str | None) -> bool:
        kind, _, value = (header or "").partition(" ")
        try:
            given = base64.b64decode(value.strip(), validate=True)
        except (binascii.Error, ValueError):
            return False
        return kind.lower() == "basic" and hmac.compare_digest(given, self.wanted)
