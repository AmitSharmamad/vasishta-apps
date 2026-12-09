"""Set-ups shared by the rule tests: data with other covers, claims already decided, checks."""

import copy
import json
from collections.abc import Iterator, Sequence
from contextlib import contextmanager
from pathlib import Path
from typing import Any

from calls import file, good, read, receipt
from conftest import SMALL, App, Clock, cover, started
from model import Claim, Model

STARTING = Path(__file__).parent.parent / "data" / "insurance.json"
#: Filed on Monday 22 March 2027: checked on Thursday 25 March, decided after Easter on Thursday
#: 1 April, paid on Friday 2 April. Summer time starts on 28 March.
CHECKED = "2027-03-25T07:00:00Z"
DECIDED = "2027-04-01T06:00:00Z"
PAID = "2027-04-02T06:00:00Z"


def starting() -> dict[str, Any]:
    found: dict[str, Any] = json.loads(STARTING.read_text())
    return found


def at(local: str) -> dict[str, str]:
    """The `now` of reset data, in Berlin."""
    return {"local": local, "time_zone": "Europe/Berlin"}


def with_cover(**changes: object) -> list[dict[str, Any]]:
    """The small policies, with the cover `plain` of POL-1 changed."""
    policies: list[dict[str, Any]] = copy.deepcopy(SMALL["policies"])
    policies[0]["covers"][0] = cover("plain", **changes)
    return policies


def filed(local: str, claim: str, event_date: str, *receipts: int) -> list[dict[str, Any]]:
    """History: a claim under `plain` filed at this time in Berlin, with these receipts."""
    given = {
        "policy": "POL-1",
        "cover": "plain",
        "event_date": event_date,
        "amount_cents": max([1, sum(receipts)]),
        "description": "From before",
    }
    papers = [
        {
            "at": local,
            "do": "add_document",
            "claim": claim,
            "given": receipt(cents, f"Receipt {number}"),
        }
        for number, cents in enumerate(receipts)
    ]
    return [{"at": local, "do": "file", "claim": claim, "given": given}, *papers]


def decided(app: App, *receipts: int, **changes: object) -> dict[str, Any]:
    """A claim filed now with these receipts, on the morning of its decision."""
    papers = [receipt(cents, f"Receipt {number}") for number, cents in enumerate(receipts)]
    claim = file(app, *papers, **changes)
    app.to(DECIDED)
    return read(app, claim)


def left(app: App, year: int, policy: str = "POL-1", name: str = "plain") -> int:
    """What is left of a cover's insurance year, the first one being 0."""
    covers = good(app.api.get(f"/policies/{policy}"))["covers"]
    found: int = next(one for one in covers if one["id"] == name)["years"][year]["left_cents"]
    return found


def statuses(claim: dict[str, Any]) -> list[str]:
    return [one["status"] for one in claim["steps"]]


@contextmanager
def another(path: Path) -> Iterator[App]:
    """One more app, on a file of its own, or on a file that is there already."""
    store, running = started(path, Clock())
    yield running
    store.sender.line.shutdown()
    store.file.close()


def same(seen: dict[str, Any], claim: Claim, model: Model) -> None:
    """One claim of the app, read or from /changes, against the same one of the model."""
    expected = model.seen(claim)
    assert {name: seen[name] for name in expected} == expected
    assert [(one["at"], one["status"]) for one in seen["steps"]] == claim.steps
    same_papers(seen["documents"], claim)
    if claim.counted:
        figures = ("year_left_cents", "counted_cents", "payout_cents")
        worked = [seen["sum"][name] for name in figures]
        assert worked == [claim.year_left, claim.counted, claim.payout]
    if claim.appealed_from:
        ended = claim.appeal_decided_on
        assert seen["appeal"]["result"] == claim.appeal_result
        assert seen["appeal"]["decided_on"] == (str(ended) if ended else None)


def same_papers(seen: Sequence[dict[str, Any]], claim: Claim) -> None:
    found = [
        (
            one["id"],
            one["kind"],
            one["amount_cents"],
            one["size_bytes"],
            one["sent_by"],
            one["with_appeal"],
            one["status"] == "rejected",
        )
        for one in seen
    ]
    assert found == [
        (
            one.id,
            one.kind,
            one.cents,
            len(one.content),
            one.sender,
            one.with_appeal,
            one.rejected,
        )
        for one in claim.papers
    ]
