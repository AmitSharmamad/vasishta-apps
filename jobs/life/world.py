# /// script
# requires-python = ">=3.12"
# dependencies = ["botocore==1.43.9", "grpcio==1.80.0", "grpcio-tools==1.80.0", "httpx==0.28.1"]
# ///
"""Maya's world as the thirteen running apps show it, read through their own APIs.

    uv run jobs/life/world.py

Puts every app back to its starting data, reads all that is there and writes world.jsonl: one
record a line, with its app, its kind and its id. Nothing in it is written by hand.
"""

import base64
import hashlib
import json
import sys
import tempfile
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, urlsplit

import grpc
import httpx
from botocore.auth import SigV4Auth
from botocore.awsrequest import AWSRequest
from botocore.credentials import Credentials
from google.protobuf import descriptor_pb2, descriptor_pool, json_format, message_factory
from grpc_tools import protoc

ROOT = Path(__file__).parents[2]
PORTS = {
    "calendar": 4101,
    "chat": 4102,
    "clock": 4103,
    "mail": 4104,
    "travel": 4105,
    "bank": 4106,
    "insurance": 4107,
    "tasks": 4108,
    "notes": 4109,
    "sheets": 4110,
    "hearth": 4111,
    "pigeon": 4112,
    "lantern": 4113,
}
#: An app's test controls are this far above its API's port.
CONTROLS = 100
#: The bank's first day; and the days of the calendar and the clock, which repeat without end.
OPENED = "2026-09-01"
DAYS = {"from": "2027-03-01T00:00:00+01:00", "to": "2027-05-31T00:00:00+02:00"}
WEB = "https://example.com/back"
VERIFIER = "a-verifier-that-is-long-enough-for-the-rules-of-pkce"

type Record = dict[str, Any]
type Found = Iterator[tuple[str, Record]]


def address(app: str) -> str:
    return f"http://127.0.0.1:{PORTS[app]}"


def oauth(app: str, scope: str = "") -> str:
    """A token got as a browser gets it: the sign-in page approves the one test user at once."""
    digest = hashlib.sha256(VERIFIER.encode()).digest()
    client = {"client_id": f"{app}-test-client", "redirect_uri": WEB}
    page = {
        **client,
        "response_type": "code",
        "scope": scope,
        "state": "world",
        "code_challenge": base64.urlsafe_b64encode(digest).decode().rstrip("="),
        "code_challenge_method": "S256",
    }
    sent = httpx.get(f"{address(app)}/oauth/authorize", params=page)
    code = parse_qs(urlsplit(sent.headers["location"]).query)["code"][0]
    form = {
        **client,
        "grant_type": "authorization_code",
        "client_secret": f"{app}-test-secret",
        "code": code,
        "code_verifier": VERIFIER,
    }
    return str(httpx.post(f"{address(app)}/oauth/token", data=form).json()["access_token"])


def signed(request: httpx.Request) -> httpx.Request:
    """Travel's signature, the one of Amazon's services."""
    plain = AWSRequest(method=request.method, url=str(request.url), headers={})
    SigV4Auth(Credentials("skylark-test-key", "skylark-test-secret"), "skylark", "eu-1").add_auth(
        plain
    )
    request.headers.update(dict(plain.headers.items()))
    return request


def client(app: str) -> httpx.Client:
    auth: tuple[str, str] | Callable[[httpx.Request], httpx.Request] | None = None
    headers, params = {}, {}
    if app in ("calendar", "mail", "lantern"):
        headers = {"Authorization": f"Bearer {oauth(app)}"}
    elif app in ("chat", "pigeon"):
        headers = {"Authorization": f"Bearer {app}-test-token"}
    elif app == "hearth":
        headers = {"X-Hearth-Key": "hearth-test-key"}
    elif app == "notes":
        params = {"key": "notes-test-key"}
    elif app == "insurance":
        auth = ("maya@halden.example", "insurance-test-password")
    elif app == "travel":
        auth = signed
    return httpx.Client(base_url=address(app), headers=headers, params=params, auth=auth)


def listed(web: httpx.Client, path: str, name: str, **query: str | int) -> Iterator[Record]:
    """Every record under `name`, page after page, in each way the apps have of giving pages."""
    while True:
        answer = web.get(path, params=query)
        if answer.is_error:
            raise SystemExit(f"{path}: {answer.text}")
        page = answer.json()
        yield from page[name]
        if page.get("next_page"):
            query["page"] = page["next_page"]
        elif page.get("next_cursor"):
            query["cursor"] = page["next_cursor"]
        elif page.get("more"):
            query["page"] = int(query.get("page", 1)) + 1
        elif page.get("next_before"):
            query["before"] = page["next_before"]
        else:
            return


def read(web: httpx.Client, path: str) -> Record:
    return dict(web.get(path).raise_for_status().json())


def calendar(web: httpx.Client) -> Found:
    for event in listed(web, "/events", "events", **DAYS):
        yield "event", event
    for room in listed(web, "/rooms", "rooms"):
        yield "room", room


def chat(web: httpx.Client) -> Found:
    for one in listed(web, "/conversations", "conversations"):
        yield "conversation", one
        for message in listed(web, f"/conversations/{one['id']}/messages", "messages"):
            yield "message", {"conversation_id": one["id"], **message}
            if message.get("replies"):
                for reply in listed(web, f"/messages/{message['id']}/thread", "replies"):
                    yield "reply", {"conversation_id": one["id"], **reply}
    for message in listed(web, "/scheduled", "scheduled"):
        yield "scheduled", message


def clock(web: httpx.Client) -> Found:
    for alarm in listed(web, "/alarms", "alarms"):
        yield str(alarm["kind"]), alarm
    for timer in listed(web, "/timers", "timers"):
        yield "timer", timer
    for ring in listed(web, "/rings", "rings", **DAYS):
        if ring["id"] is not None:  # one still to come has none yet; its alarm says when it rings
            yield "ring", ring


def mail(web: httpx.Client) -> Found:
    threads = dict.fromkeys(
        one["thread_id"]
        for place in ("inbox", "archive", "sent", "drafts", "trash")
        for one in listed(web, "/mails", "mails", **{"in": place})
    )
    for thread in threads:
        found = read(web, f"/threads/{thread}")
        for one in found["mails"]:
            yield "mail", {"thread_id": thread, "labels": found.get("labels"), **one}


def travel(web: httpx.Client) -> Found:
    for booking in listed(web, "/bookings", "bookings"):
        yield "booking", read(web, f"/bookings/{booking['id']}")


def insurance(web: httpx.Client) -> Found:
    for policy in listed(web, "/policies", "policies"):
        yield "policy", read(web, f"/policies/{policy['id']}")
    for claim in listed(web, "/claims", "claims"):
        yield "claim", read(web, f"/claims/{claim['id']}")


def notes(web: httpx.Client) -> Found:
    for page in listed(web, "/pages", "pages"):
        yield "page", read(web, f"/pages/{page['id']}")
    for page in listed(web, "/deleted-pages", "pages"):
        yield "deleted page", page


def hearth(web: httpx.Client) -> Found:
    home = read(web, "/home")
    yield "electricity", {"id": "electricity", **home["electricity"]}
    for kind, name in (("device", "devices"), ("rule", "rules")):
        for one in home[name]:
            yield kind, one
    for kind, name in (("event", "events"), ("alert", "alerts"), ("command", "commands")):
        for one in listed(web, f"/{name}", name):
            yield kind, one


def pigeon(web: httpx.Client) -> Found:
    for one in listed(web, "/contacts", "contacts"):
        yield "contact", one
    for one in listed(web, "/chats", "chats"):
        yield "chat", one
        for message in listed(web, f"/chats/{one['id']}/messages", "messages"):
            yield "message", message
    for call in listed(web, "/calls", "calls"):
        yield "call", call


def lantern(web: httpx.Client) -> Found:
    for title in listed(web, "/titles", "titles"):
        found = read(web, f"/titles/{title['id']}")
        if found["state"] == "out":
            found["captions"] = read(web, f"/titles/{title['id']}/captions")["captions"]
        yield "title", found


TASKS = """
query World($after: String) {
  tasks(first: 100, after: $after) {
    nodes {
      id title description state dueDate workDays blocked overdue createdAt changedAt
      project { id name } owner { name email }
      blockedBy(first: 100) { nodes { id title state dueDate } }
      comments(first: 100) { nodes { id author { email } text createdAt } }
    }
    pageInfo { hasNextPage endCursor }
  }
}"""
PROJECTS = "{ projects(first: 100) { nodes { id name description lead { email } createdAt } } }"


def asked(web: httpx.Client, query: str, after: str | None = None) -> Record:
    answer = web.post("/graphql", json={"query": query, "variables": {"after": after}}).json()
    if "errors" in answer:
        raise SystemExit(f"tasks: {answer['errors']}")
    return dict(answer["data"])


def tasks(web: httpx.Client) -> Found:
    form = {
        "grant_type": "client_credentials",
        "client_id": "tasks-test-client",
        "client_secret": "tasks-test-secret",
    }
    token = web.post("/oauth/token", data=form).json()["access_token"]
    web.headers["Authorization"] = f"Bearer {token}"
    for project in asked(web, PROJECTS)["projects"]["nodes"]:
        yield "project", project
    after = None
    while True:
        page = asked(web, TASKS, after)["tasks"]
        for task in page["nodes"]:
            flat = {name: task[name]["nodes"] for name in ("blockedBy", "comments")}
            yield "task", {**task, **flat}
        if not page["pageInfo"]["hasNextPage"]:
            return
        after = page["pageInfo"]["endCursor"]


def caller(app: str, service: str, metadata: tuple[str, str]) -> Callable[..., list[Record]]:
    """Calls a gRPC method by name and gives its answers as plain data."""
    with tempfile.TemporaryDirectory() as folder:
        out = Path(folder) / "set"
        proto = ROOT / app / "proto"
        protoc.main(["", f"-I{proto}", f"--descriptor_set_out={out}", str(proto / f"{app}.proto")])
        files = descriptor_pb2.FileDescriptorSet.FromString(out.read_bytes())
    pool = descriptor_pool.DescriptorPool()
    for file in files.file:
        pool.Add(file)
    methods = pool.FindServiceByName(service).methods_by_name
    channel = grpc.insecure_channel(f"127.0.0.1:{PORTS[app]}")

    def call(name: str, /, **given: str | int) -> list[Record]:
        method = methods[name]
        asks, answers = (
            message_factory.GetMessageClass(one) for one in (method.input_type, method.output_type)
        )
        ask = json_format.ParseDict(given, asks())
        path, sent = f"/{service}/{name}", (metadata,)
        how = (asks.SerializeToString, answers.FromString)
        said = (
            list(channel.unary_stream(path, *how)(ask, metadata=sent))
            if method.server_streaming
            else [channel.unary_unary(path, *how)(ask, metadata=sent)]
        )
        return [json_format.MessageToDict(one, preserving_proto_field_name=True) for one in said]

    return call


def bank(_web: httpx.Client) -> Found:
    token = oauth("bank", "bank")
    call = caller("bank", "linden.bank.v1.Bank", ("authorization", f"Bearer {token}"))
    accounts = call("GetAccounts")[0]
    yield "accounts", {"id": "accounts", **accounts}
    for payee in call("ListPayees")[0]["payees"]:
        yield "payee", payee
    for order in call("ListStandingOrders")[0]["orders"]:
        yield "standing order", order
    page, more = 1, True
    while more:
        found = call("ListPayments", page=page)[0]
        for payment in found.get("payments", []):
            yield "payment", payment
        for payment in found.get("card_payments", []):
            yield "card payment", payment
        page, more = page + 1, bool(found.get("more"))
    for account in ("CURRENT", "SAVINGS"):
        days = {"from_day": OPENED, "to_day": accounts["today"]}
        for entry in call("GetStatement", account=account, **days):
            yield "entry", {**entry, "account": account}


def shown(cell: Record) -> Record:
    value = next((cell[one] for one in ("number", "text", "truth", "error") if one in cell), "")
    return {"value": value, "formula": cell["formula"]} if "formula" in cell else {"value": value}


def sheets(_web: httpx.Client) -> Found:
    call = caller("sheets", "gridline.sheets.v1.Sheets", ("x-api-key", "sheets-test-key"))
    for workbook in call("ListWorkbooks")[0]["workbooks"]:
        for sheet in workbook["sheets"]:
            for row in call("ReadRows", sheet_id=sheet["id"]):
                yield (
                    "row",
                    {
                        "id": f"{sheet['id']}:{row['row']}",
                        "workbook": workbook["name"],
                        "sheet": sheet["name"],
                        "cells": {one["cell"]: shown(one) for one in row.get("cells", [])},
                    },
                )


READERS: dict[str, Callable[[httpx.Client], Found]] = {
    "calendar": calendar,
    "chat": chat,
    "clock": clock,
    "mail": mail,
    "travel": travel,
    "bank": bank,
    "insurance": insurance,
    "tasks": tasks,
    "notes": notes,
    "sheets": sheets,
    "hearth": hearth,
    "pigeon": pigeon,
    "lantern": lantern,
}


def world(app: str) -> list[Record]:
    """Everything in one app, just after its reset."""
    httpx.post(f"http://127.0.0.1:{PORTS[app] + CONTROLS}/reset", timeout=60).raise_for_status()
    with client(app) as web:
        return [
            {"app": app, "kind": kind, "id": one["id"], "record": one}
            for kind, one in READERS[app](web)
        ]


if __name__ == "__main__":
    lines = []
    for name in READERS:
        found = world(name)
        lines += [json.dumps(one, ensure_ascii=False) for one in found]
        sys.stdout.write(f"{name}: {len(found)} records\n")
    (Path(__file__).parent / "world.jsonl").write_text("\n".join(lines) + "\n")
