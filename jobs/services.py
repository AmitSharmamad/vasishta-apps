"""Write each app's service file, as Vasishta keeps a service, from what the running app says.

Start the apps, then run it with Vasishta's own Python, so the cut is Vasishta's own:

    <vasishta>/vasishta/.venv/bin/python jobs/services.py [app ...]

An app's address, sign-in and operations come from its API file. Only two things are written
here: which operations ask the user first, and the sign-in an API file can't describe.
"""

import json
import sys
from pathlib import Path
from urllib.request import urlopen

from vasishta.world.core.described import Document
from vasishta.world.services.publish import describe

HERE = Path(__file__).parent
ROOT = HERE.parent
GRAPHQL = "http://127.0.0.1:4108/graphql"

#: Each app's protocol and where its API file is.
APPS = {
    "calendar": ("rest", "http://127.0.0.1:4101/openapi.json"),
    "chat": ("rest", "http://127.0.0.1:4102/openapi.json"),
    "clock": ("rest", "http://127.0.0.1:4103/openapi.json"),
    "mail": ("rest", "http://127.0.0.1:4104/openapi.json"),
    "travel": ("rest", "http://127.0.0.1:4105/openapi.json"),
    "bank": ("grpc", "http://127.0.0.1:4106/spec.json"),
    "insurance": ("rest", "http://127.0.0.1:4107/openapi.json"),
    "tasks": ("graphql", None),
    "notes": ("rest", "http://127.0.0.1:4109/openapi.json"),
    "sheets": ("grpc", "http://127.0.0.1:4110/spec.json"),
    "hearth": ("rest", "http://127.0.0.1:4111/openapi.json"),
    "pigeon": ("rest", "http://127.0.0.1:4112/openapi.json"),
    "lantern": ("rest", "http://127.0.0.1:4113/openapi.json"),
    "quill": ("rest", "http://127.0.0.1:4114/openapi.json"),
}

#: What an API file can't say: OpenAPI has no word for a signed request.
AUTH = {
    "travel": {
        "type": "signed",
        "algorithm": "aws_sigv4",
        "region": "eu-1",
        "service": "skylark",
        "allowed_hosts": ["127.0.0.1"],
    },
}

#: The operations that change nothing for the user, besides every GET: these don't ask first.
READS = {
    "calendar": {"POST /free-times"},
    "travel": {"POST /flight-searches", "POST /hotel-searches", "POST /change-searches"},
    "bank": {
        "GetAccounts",
        "GetStatement",
        "ListPayees",
        "GetPayment",
        "ListPayments",
        "ListStandingOrders",
    },
    "sheets": {"ListWorkbooks", "ReadRows"},
    "pigeon": {"POST /live-ticket"},
    "quill": {"POST /stream/tickets"},
}


def spec(app: str) -> str:
    """The text Vasishta installs the app from; a gRPC app's with its .proto file as text."""
    tool, address = APPS[app]
    if tool == "grpc" and address is not None:
        with urlopen(address) as answer:
            served = json.loads(answer.read())
        proto = (ROOT / app / "proto" / f"{app}.proto").read_text()
        kept = {name: served[name] for name in ("url", "version", "auth")}
        return json.dumps({**kept, "proto": proto})
    if address is not None:
        with urlopen(address) as answer:
            return answer.read().decode()
    auth = {
        "type": "oauth",
        "grant": "client_credentials",
        "token_url": GRAPHQL.replace("/graphql", "/oauth/token"),
    }
    schema = (ROOT / app / "src" / "schema.graphql").read_text()
    return json.dumps({"url": GRAPHQL, "version": "1.0.0", "auth": auth, "schema": schema})


def asks(app: str, document: Document) -> bool:
    """Whether the user is asked before a call that rests on this document."""
    if document.key.startswith(("GET ", "query ", "type ")):
        return False
    reads = READS.get(app, set())
    return document.key not in reads and document.key.rpartition("/")[2] not in reads


def written(app: str) -> int:
    """The service file, and how many operations it holds."""
    described = describe(APPS[app][0], spec(app))
    auth = AUTH.get(app) or described.auth.model_dump(mode="json", exclude_none=True)
    documents = [
        {**one.model_dump(exclude_none=True), "hitl": asks(app, one)} for one in described.documents
    ]
    service = {
        "config": described.config.model_dump(mode="json", exclude={"hash"}),
        "auth": auth,
        "documents": documents,
    }
    target = ROOT / app / "service" / "service.json"
    target.parent.mkdir(exist_ok=True)
    target.write_text(json.dumps(service, indent=1, ensure_ascii=False) + "\n")
    return len(documents)


if __name__ == "__main__":
    for name in sys.argv[1:] or APPS:
        sys.stdout.write(f"{name}: {written(name)} operations\n")
