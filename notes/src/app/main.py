"""Both servers in one process: the API on one port, the test controls on another."""

import asyncio
import os
from pathlib import Path

import uvicorn

from app.actions import Data
from app.api import api
from app.controls import controls
from app.store import Store, connect

API_PORT, CONTROLS_PORT = 4109, 4209


async def serve() -> None:
    data = Data.model_validate_json(Path(os.environ["NOTES_DATA"]).read_bytes())
    store = Store(connect(os.environ["NOTES_DATABASE"]), data)
    apps = {
        API_PORT: api(store, os.environ["NOTES_KEY"], os.environ["NOTES_ADDRESS"]),
        CONTROLS_PORT: controls(store),
    }
    # No access log: it would hold the key, which is in every address.
    servers = [
        uvicorn.Server(
            uvicorn.Config(
                app,
                host="0.0.0.0",
                port=port,
                date_header=False,
                log_level="warning",
                access_log=False,
            )
        )
        for port, app in apps.items()
    ]
    await asyncio.gather(*(server.serve() for server in servers))


if __name__ == "__main__":
    asyncio.run(serve())
