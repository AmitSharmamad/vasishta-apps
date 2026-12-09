"""Links that open one file for 24 hours with no other sign-in (6 to 10).

They live by the real clock, never by the app's own date, and are not kept anywhere.
"""

import hashlib
import hmac
import time
from collections.abc import Callable
from dataclasses import dataclass

from app.errors import Refused

LINK_S = 24 * 3600


@dataclass
class Links:
    key: str
    address: str
    clock: Callable[[], float] = time.time

    def signature(self, file: str, until: str) -> str:
        return hmac.new(self.key.encode(), f"{file}\n{until}".encode(), hashlib.sha256).hexdigest()

    def make(self, file: str) -> str:
        until = str(int(self.clock()) + LINK_S)
        signature = self.signature(file, until)
        return f"{self.address}/media/{file}?until={until}&signature={signature}"

    def check(self, file: str, until: str, signature: str) -> None:
        if not hmac.compare_digest(self.signature(file, until).encode(), signature.encode()):
            message = "this link is not whole or was changed; use it exactly as it was given"
            raise Refused("bad_link", message)
        if int(until) <= self.clock():
            raise Refused("link_expired", "this link is over 24 hours old; ask for a new one")
