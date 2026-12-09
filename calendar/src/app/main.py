"""Both servers in one process: the API on one port, the test controls on another."""

import asyncio
import json
import os
from pathlib import Path

import uvicorn

from app.api import api
from app.controls import controls
from app.signin import SignIn
from app.store import Store
from app.webhooks import Sender

API_PORT, CONTROLS_PORT = 4101, 4201


async def serve() -> None:
    data = json.loads(Path(os.environ["CALENDAR_DATA"]).read_bytes())
    store = Store(Path(os.environ["CALENDAR_FILE"]), data)
    signin = SignIn(os.environ["CALENDAR_CLIENT_ID"], os.environ["CALENDAR_CLIENT_SECRET"])
    sender = Sender()
    apps = {
        API_PORT: api(store, signin, sender, os.environ["CALENDAR_ADDRESS"]),
        CONTROLS_PORT: controls(store, signin, sender),
    }
    servers = [
        uvicorn.Server(
            uvicorn.Config(app, host="0.0.0.0", port=port, date_header=False, log_level="warning")
        )
        for port, app in apps.items()
    ]
    await asyncio.gather(*(server.serve() for server in servers))


if __name__ == "__main__":
    asyncio.run(serve())
