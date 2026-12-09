"""Both servers in one process: the API on one port, the test controls on another."""

import asyncio
import json
import os
from pathlib import Path

import h11
import uvicorn
from fastapi import FastAPI
from uvicorn.protocols.http.h11_impl import H11Protocol

from app.api import api
from app.controls import controls
from app.errors import Refused
from app.links import Links
from app.media import files
from app.shapes import Data
from app.signin import SignIn
from app.store import Store

API_PORT, CONTROLS_PORT = 4113, 4213


class Protocol(H11Protocol):
    def send_400_response(self, msg: str) -> None:
        """A request that is not HTTP, such as a raw ê in the address, gets the app's own error."""
        error = Refused("malformed", "the request can't be read; write ê in an address as %C3%AA")
        body = json.dumps(error.body()).encode()
        headers = [
            ("Content-Type", "application/json"),
            ("Content-Length", str(len(body))),
            ("Connection", "close"),
        ]
        for event in (
            h11.Response(status_code=error.status, headers=headers, reason=b"Bad Request"),
            h11.Data(data=body),
            h11.EndOfMessage(),
        ):
            self.transport.write(self.conn.send(event) or b"")
        self.transport.close()


def server(app: FastAPI, host: str, port: int) -> uvicorn.Server:
    """No access log: it would hold the links' signatures."""
    config = uvicorn.Config(
        app,
        host=host,
        port=port,
        http=Protocol,
        date_header=False,
        log_level="warning",
        access_log=False,
    )
    return uvicorn.Server(config)


async def serve() -> None:
    data = Data.model_validate(json.loads(Path(os.environ["LANTERN_DATA"]).read_bytes()))
    media = files(Path(os.environ["LANTERN_MEDIA"]))
    store = Store(Path(os.environ["LANTERN_FILE"]), data, media.keys())
    signin = SignIn(os.environ["LANTERN_CLIENT_ID"], os.environ["LANTERN_CLIENT_SECRET"])
    links = Links(os.environ["LANTERN_LINK_KEY"], os.environ["LANTERN_ADDRESS"])
    apps = {
        API_PORT: api(store, signin, links, media),
        CONTROLS_PORT: controls(store, signin),
    }
    servers = [server(app, "0.0.0.0", port) for port, app in apps.items()]
    await asyncio.gather(*(server.serve() for server in servers))


if __name__ == "__main__":
    asyncio.run(serve())
