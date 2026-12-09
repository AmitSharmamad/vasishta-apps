"""The app of the tests in a process of its own, so that a test can kill it: served.py PORT."""

import sys

import uvicorn
from conftest import ADDRESS, KEY, NOTES, NOW, PRIVATE, ROOT

from app.actions import Data
from app.api import api
from app.store import Store, connect

if __name__ == "__main__":
    store = Store(connect(ROOT), Data(now=NOW, history=[]), NOTES, PRIVATE)
    served = api(store, KEY, ADDRESS)
    uvicorn.run(served, host="127.0.0.1", port=int(sys.argv[1]), log_level="warning")
