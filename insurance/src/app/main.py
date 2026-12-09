"""Both servers in one process: the API on one port, the test controls on another."""

import asyncio
import json
import os
from pathlib import Path

import uvicorn

from app.api import api
from app.controls import controls
from app.data import Data
from app.signin import SignIn
from app.store import Store
from app.webhooks import Sender

API_PORT, CONTROLS_PORT = 4107, 4207


async def serve() -> None:
    data = Data.model_validate(json.loads(Path(os.environ["INSURANCE_DATA"]).read_bytes()))
    store = Store(Path(os.environ["INSURANCE_FILE"]), data, Sender())
    signin = SignIn(os.environ["INSURANCE_USERNAME"], os.environ["INSURANCE_PASSWORD"])
    apps = {
        API_PORT: api(store, signin, os.environ["INSURANCE_ADDRESS"]),
        CONTROLS_PORT: controls(store),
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
