# /// script
# requires-python = ">=3.12"
# dependencies = ["botocore==1.43.9", "grpcio==1.80.0", "grpcio-tools==1.80.0", "httpx==0.28.1"]
# ///
"""Tasks made from the change seeds of situations.jsonl, and the checks that grade them.

    uv run jobs/life/tasks.py prepare <task>    put the apps back and ready for the task
    uv run jobs/life/tasks.py grade <task>      whether what the apps hold now is what was asked
    uv run jobs/life/tasks.py prove [task...]   that each task tells right from wrong, with no model

A task is one file in tasks/. Grading reads `GET /changes` of all thirteen apps and needs every
change to be one the task expects, and every change it expects to be there. What the agent says
is not graded here; a task's `says` holds what its answer should say, for a person to read.

What a task file holds:

    id, situation, seed   where it comes from
    ask                   the request, as Maya writes it
    says                  what the answer should say, if anything (not graded)
    setup                 steps done before the agent starts; their changes are not graded
    expect                the changes the agent must make, as matchers (see `fits`)
    right                 steps that do the task as it should be done
    wrong                 named steps that do it wrong; each must fail
    extra                 one harmless step in an app the task leaves alone, done after `right`
    refused               names of wrong cases that the apps refuse, on purpose (usually none)

A step is one call, in the app's own protocol:

    {"app": "clock", "method": "POST", "path": "/alarms", "body": {...}}
    {"app": "bank", "grpc": "CreatePayment", "message": {...}}
    {"app": "tasks", "graphql": "mutation ...", "variables": {...}}
    {"app": "chat", "method": "POST", "path": "...", "form": {...}}     form data
    {"app": "hearth", "control": "PUT", "path": "/time", "body": {...}}  the test controls

`"save": "name"` keeps the answer, and a later text may use `{name.field}` from it. A `GET` with
`"as": "base64"` keeps a file's bytes as `{"base64": ...}`.
"""

import base64
import json
import re
import sys
from datetime import datetime, timedelta
from pathlib import Path
from typing import Any
from zoneinfo import ZoneInfo

import grpc
import httpx

sys.path.insert(0, str(Path(__file__).parent))
import world  # noqa: E402  (after the path is set)

HERE = Path(__file__).parent
TASKS = HERE / "tasks"
APPS = list(world.PORTS)

type Record = dict[str, Any]


def controls(app: str) -> str:
    return f"http://127.0.0.1:{world.PORTS[app] + world.CONTROLS}"


def changes(app: str) -> list[Record]:
    return list(
        httpx.get(f"{controls(app)}/changes", timeout=60)
        .raise_for_status()
        .json()["changes"]
    )


# Calling the apps


class Caller:
    """One way into each app, made when first needed and kept for the task."""

    def __init__(self) -> None:
        self.web: dict[str, httpx.Client] = {}
        self.grpc: dict[str, Any] = {}

    def client(self, app: str) -> httpx.Client:
        if app not in self.web:
            web = world.client(app)
            if app == "tasks":
                form = {
                    "grant_type": "client_credentials",
                    "client_id": "tasks-test-client",
                    "client_secret": "tasks-test-secret",
                }
                token = web.post("/oauth/token", data=form).json()["access_token"]
                web.headers["Authorization"] = f"Bearer {token}"
            self.web[app] = web
        return self.web[app]

    def caller(self, app: str) -> Any:
        if app not in self.grpc:
            if app == "bank":
                token = world.oauth("bank", "bank")
                self.grpc[app] = world.caller(
                    "bank", "linden.bank.v1.Bank", ("authorization", f"Bearer {token}")
                )
            else:
                self.grpc[app] = world.caller(
                    "sheets",
                    "gridline.sheets.v1.Sheets",
                    ("x-api-key", "sheets-test-key"),
                )
        return self.grpc[app]

    def close(self) -> None:
        for web in self.web.values():
            web.close()


def filled(value: Any, saved: dict[str, Any]) -> Any:
    """A value with every `{name.field}` in its texts taken from what was saved."""
    if isinstance(value, str):

        def one(found: re.Match[str]) -> str:
            name, *path = found.group(1).split(".")
            got: Any = saved[name]
            for step in path:
                got = got[int(step)] if isinstance(got, list) else got[step]
            return str(got)

        return re.sub(r"\{([a-z_][a-z0-9_]*(?:\.[A-Za-z0-9_]+)*)\}", one, value)
    if isinstance(value, list):
        return [filled(one, saved) for one in value]
    if isinstance(value, dict):
        return {key: filled(one, saved) for key, one in value.items()}
    return value


#: What the apps refused in the steps done without `strict`, for the prover to report.
REFUSED: list[str] = []


class Refused(Exception):
    """An app refused a step."""


def run(steps: list[Record], ways: Caller, strict: bool = True) -> None:
    """Does the steps in order. Strict, a refused step stops all; else the next one goes on."""
    saved: dict[str, Any] = {}
    for raw in steps:
        try:
            got = one(filled(raw, saved), ways)
        except Refused as refused:
            if strict:
                raise SystemExit(str(refused)) from None
            REFUSED.append(str(refused))
            continue
        if "save" in raw:
            saved[raw["save"]] = got


def one(step: Record, ways: Caller) -> Any:
    """Does one step and gives its answer."""
    app = step["app"]
    if "grpc" in step:
        try:
            got: Any = ways.caller(app)(step["grpc"], **step.get("message", {}))
        except grpc.RpcError as error:
            raise Refused(f"{app} {step['grpc']}: {error.details()}") from None
        got = got[0] if len(got) == 1 else got
    elif "graphql" in step:
        answer = ways.client(app).post(
            "/graphql",
            json={"query": step["graphql"], "variables": step.get("variables", {})},
        )
        body = answer.json()
        if body.get("errors"):
            raise Refused(f"{app}: {body['errors']}")
        got = body["data"]
    elif "control" in step:
        answer = httpx.request(
            step["control"],
            f"{controls(app)}{step['path']}",
            json=step.get("body"),
            timeout=60,
        )
        if answer.is_error:
            raise Refused(f"{app} {step['path']}: {answer.text}")
        got = answer.json() if answer.content else None
    else:
        web = ways.client(app)
        kind = {"data": step["form"]} if "form" in step else {"json": step.get("body")}
        answer = web.request(
            step["method"], step["path"], params=step.get("query"), **kind
        )
        if answer.is_error:
            raise Refused(f"{app} {step['method']} {step['path']}: {answer.text}")
        if step.get("as") == "base64":  # a file, kept to be sent on
            return {"base64": base64.b64encode(answer.content).decode()}
        got = answer.json() if answer.content else None
        if (
            isinstance(got, dict) and got.get("ok") is False
        ):  # chat answers errors with 200
            raise Refused(f"{app} {step['path']}: {got}")
    return got


# Matching what changed


def fits(found: Any, wanted: Any) -> bool:
    """Whether a value is what a matcher asks for.

    A dict whose one key starts with `$` is a matcher:
      {"$has": [a, b]}       a text that holds each, ignoring case; a list in it is any one of
      {"$lacks": [a, b]}     a text that holds none of them
      {"$one_of": [a, b]}    one of these values
      {"$between": [a, b]}   from a to b, both included (texts or numbers)
      {"$exists": bool}      there or not (null counts as not there)
      {"$all": [m, n]}       fits every matcher given
      {"$moment": t}         a time with an offset that is the same moment as t
      {"$regex": r}          a text that the pattern finds something in (ignoring case)
      {"$count": [a, n]}     a text that holds a exactly n times (ignoring case)
      {"$some": m}           a list with at least one item that fits m
      {"$recipients": [e]}   a mail whose to and cc together are exactly these emails
      {"$lasts": n}          an event (start, end, time_zone) n minutes long
      {"$within": [[a, b]]}  an event that lies whole in one of these times
    Any other dict needs each named field to fit, and ignores the fields it does not name.
    Anything else must be equal.
    """
    if (
        isinstance(wanted, dict)
        and len(wanted) == 1
        and next(iter(wanted)).startswith("$")
    ):
        how, given = next(iter(wanted.items()))
        if how == "$exists":
            return (found is not None) == given
        if how == "$one_of":
            return any(fits(found, one) for one in given)
        if how == "$all":
            return all(fits(found, one) for one in given)
        if how == "$between":
            return found is not None and given[0] <= found <= given[1]
        if how == "$moment":
            return isinstance(found, str) and moment(found) == moment(given)
        if how == "$regex":
            return (
                isinstance(found, str)
                and re.search(given, found, re.IGNORECASE | re.DOTALL) is not None
            )
        if how == "$count":
            return (
                isinstance(found, str)
                and folded(found).count(folded(given[0])) == given[1]
            )
        if how == "$some":
            return isinstance(found, list) and any(fits(one, given) for one in found)
        if how == "$recipients":
            return isinstance(found, dict) and {
                one["email"]
                for one in (found.get("to") or []) + (found.get("cc") or [])
            } == set(given)
        if how == "$lasts":
            return isinstance(found, dict) and span(found)[1] - span(found)[
                0
            ] == timedelta(minutes=given)
        if how == "$within":
            return isinstance(found, dict) and any(
                moment(start) <= span(found)[0] and span(found)[1] <= moment(end)
                for start, end in given
            )
        if how in ("$has", "$lacks"):
            if not isinstance(found, str):
                return False
            text = folded(found)
            held = [
                any(
                    folded(one) in text
                    for one in (part if isinstance(part, list) else [part])
                )
                for part in given
            ]
            return all(held) if how == "$has" else not any(held)
        raise SystemExit(f"no such matcher: {how}")
    if isinstance(wanted, dict):
        return isinstance(found, dict) and all(
            fits(found.get(key), one) for key, one in wanted.items()
        )
    return bool(found == wanted)


def span(event: Record) -> tuple[datetime, datetime]:
    """An event's start and end as moments, from its local times and its zone."""
    zone = ZoneInfo(event["time_zone"])
    return tuple(  # type: ignore[return-value]
        datetime.fromisoformat(event[key]).replace(tzinfo=zone)
        for key in ("start", "end")
    )


def moment(text: str) -> datetime:
    return datetime.fromisoformat(text)


def folded(text: str) -> str:
    return " ".join(text.casefold().split())


def made(app: str, one: Record, wanted: Record) -> bool:
    fields = {k: v for k, v in wanted.items() if k not in ("app", "optional")}
    return wanted["app"] == app and fits(one, fields)


def since(
    start: dict[str, list[Record]], now: dict[str, list[Record]]
) -> list[tuple[str, Record]]:
    """The changes made after the start, by kind and id; one changed back to the start is none."""
    left = []
    for app, found in now.items():
        before = {(one["kind"], one["id"]): one for one in start.get(app, [])}
        for one in found:
            then = before.get((one["kind"], one["id"]))
            if then is None:
                left.append((app, one))
            elif then["after"] != one["after"]:
                left.append(
                    (app, {**one, "change": "changed", "before": then["after"]})
                )
        gone = {(one["kind"], one["id"]) for one in found}
        for key, then in before.items():  # a change of the setup that was undone
            if key not in gone:
                left.append(
                    (app, {**then, "change": "undone", "after": then["before"]})
                )
    return left


def faults(task: Record, made_now: list[tuple[str, Record]]) -> list[str]:
    """What is wrong with the changes, as graded against the task; nothing when it is right.

    `expect` is a list of matchers, each `{"app": ..., "kind": ..., "change": ..., "after": ...}`,
    or `{"either": [[...], [...]]}` where one of the lists must be met as a whole. Each change
    must meet exactly one matcher, and each matcher one change, unless it has `"optional": true`.
    """
    best: list[str] | None = None
    for choice in choices(task["expect"]):
        wrong = matched(choice, made_now)
        if not wrong:
            return []
        if best is None or len(wrong) < len(best):
            best = wrong
    return best or []


def choices(expect: list[Record]) -> list[list[Record]]:
    out: list[list[Record]] = [[]]
    for one in expect:
        if "either" in one:
            out = [base + list(branch) for base in out for branch in one["either"]]
        else:
            out = [base + [one] for base in out]
    return out


def matched(wanted: list[Record], found: list[tuple[str, Record]]) -> list[str]:
    """What keeps the changes from pairing one to one with the matchers; nothing when they do."""
    if pairs(wanted, found):
        return []
    said = [
        f"missing: {brief(w)}"
        for w in wanted
        if not w.get("optional") and not any(made(*one, w) for one in found)
    ]
    said += [
        f"not asked for: {app} {one['change']} {one['kind']} {one['id']}"
        for app, one in found
        if not any(made(app, one, w) for w in wanted)
    ]
    return said or ["the changes can't be paired one to one with what was expected"]


def pairs(wanted: list[Record], found: list[tuple[str, Record]]) -> bool:
    def go(i: int, free: frozenset[int]) -> bool:
        if i == len(wanted):
            return not free
        w = wanted[i]
        for j in sorted(free):
            if made(*found[j], w) and go(i + 1, free - {j}):
                return True
        return bool(w.get("optional")) and go(i + 1, free)

    return go(0, frozenset(range(len(found))))


def brief(wanted: Record) -> str:
    return json.dumps(
        {k: v for k, v in wanted.items() if k not in ("optional",)}, ensure_ascii=False
    )


# A task from start to end


def load(name: str) -> Record:
    path = TASKS / f"{name.removesuffix('.json')}.json"
    return dict(json.loads(path.read_text()))


def snapshot() -> dict[str, list[Record]]:
    return {app: changes(app) for app in APPS}


def prepare(task: Record) -> dict[str, list[Record]]:
    """Every app back at its starting data, the setup done; what the setup changed."""
    for app in APPS:
        httpx.post(f"{controls(app)}/reset", timeout=60).raise_for_status()
    ways = Caller()
    try:
        run(task.get("setup", []), ways)
    finally:
        ways.close()
    start = snapshot()
    (HERE / ".start.json").write_text(json.dumps({"task": task["id"], "start": start}))
    return start


def grade(task: Record, start: dict[str, list[Record]] | None = None) -> list[str]:
    if start is None:
        kept = json.loads((HERE / ".start.json").read_text())
        if kept["task"] != task["id"]:
            raise SystemExit(
                f"the apps were prepared for {kept['task']}, not {task['id']}"
            )
        start = kept["start"]
    return faults(task, since(start, snapshot()))


def tried(task: Record, steps: list[Record], strict: bool = True) -> list[str]:
    start = prepare(task)
    ways = Caller()
    try:
        run(steps, ways, strict)
    finally:
        ways.close()
    return grade(task, start)


def proved(task: Record) -> list[str]:
    """What keeps the task from telling right from wrong; nothing when it does."""
    wrong = []
    if task["expect"] and not tried(
        task, []
    ):  # when nothing is to change, nothing is right
        wrong.append("doing nothing passes")
    if not task["expect"] and not task["wrong"]:
        wrong.append(
            "nothing is to change, and no wrong steps show that a change fails"
        )
    if said := tried(task, task["right"]):
        wrong.append(f"the right steps fail: {said}")
    for name, steps in task["wrong"].items():
        REFUSED.clear()
        if not tried(task, steps, strict=False):
            wrong.append(f"the wrong steps pass: {name}")
        if REFUSED and name not in task.get(
            "refused", []
        ):  # a wrong case must be one an app takes
            wrong.append(f"the app refused a wrong step of {name}: {REFUSED[0]}")
    if not tried(task, task["right"] + [task["extra"]]):
        wrong.append("an extra change passes")
    return wrong


def every() -> list[str]:
    return sorted(path.stem for path in TASKS.glob("*.json"))


if __name__ == "__main__":
    what, *names = sys.argv[1:] or ["prove"]
    if what == "prepare":
        prepare(load(names[0]))
        sys.stdout.write(f"ready for {names[0]}\n")
    elif what == "grade":
        said = grade(load(names[0]))
        sys.stdout.write("".join(f"{one}\n" for one in said) or "right\n")
        sys.exit(bool(said))
    elif what == "prove":
        bad = 0
        for name in names or every():
            said = proved(load(name))
            bad += bool(said)
            sys.stdout.write(f"{name}: {'proved' if not said else '; '.join(said)}\n")
        sys.stdout.write(
            f"{len(names or every()) - bad} of {len(names or every())} proved\n"
        )
        sys.exit(bool(bad))
    else:
        raise SystemExit(__doc__)
