"""A second, simple copy of the rules, written from RULES.md alone, to compare the app with.

Every action answers the code it is refused with, or None when it was done.
"""

from dataclasses import dataclass, field
from typing import Any

Record = dict[str, Any]


@dataclass
class Notes:
    now: str
    pages: list[Record] = field(default_factory=list)
    versions: list[Record] = field(default_factory=list)

    def page(self, page: str | None) -> Record | None:
        return next((one for one in self.pages if one["id"] == page), None)

    def named(self, page: str) -> Record:
        found = self.page(page)
        assert found is not None, page
        return found

    def history(self, page: str) -> list[Record]:
        return [one for one in self.versions if one["page_id"] == page]

    def living(self, parent: str | None) -> list[Record]:
        found = [
            one for one in self.pages if one["parent_id"] == parent and one["deleted_at"] is None
        ]
        return sorted(found, key=place)

    def gone_with(self, page: Record) -> list[Record]:
        """The pages right under a deleted page that went in the same deletion."""
        found = [
            one
            for one in self.pages
            if one["parent_id"] == page["id"]
            and one["deleted_at"] is not None
            and one["deleted_with"] == page["deleted_with"]
        ]
        return sorted(found, key=place)

    def subpages(self, page: Record) -> list[Record]:
        return self.living(page["id"]) if page["deleted_at"] is None else self.gone_with(page)

    def tree(self, page: Record) -> list[Record]:
        """The page and all that is under it, in the order of the tree."""
        return [page, *(each for one in self.subpages(page) for each in self.tree(one))]

    def all_living(self) -> list[Record]:
        return [each for one in self.living(None) for each in self.tree(one)]

    def above(self, page: Record) -> list[Record]:
        found: list[Record] = []
        parent = self.page(page["parent_id"])
        while parent is not None:
            found.insert(0, parent)
            parent = self.page(parent["parent_id"])
        return found

    def path(self, page: Record) -> list[str]:
        return [one["title"] for one in self.above(page)]

    def height(self, page: Record) -> int:
        return 1 + max((self.height(one) for one in self.subpages(page)), default=0)

    def refusal_of_text(self, text: str) -> str | None:
        if len(text) > 20_000:
            return "too_long"
        if any(self.page(one) is None for one in links(text)):
            return "unknown_page"
        return None

    def refusal_of_parent(self, parent: str | None, moved: Record | None) -> str | None:
        if parent is None:
            return None
        found = self.page(parent)
        if found is None:
            return "unknown_page"
        if found["deleted_at"] is not None:
            return "page_deleted"
        if moved is not None and moved in [found, *self.above(found)]:
            return "bad_parent"
        return None

    def refusal_of_place(
        self, others: list[Record], parent: str | None, height: int, position: int | None
    ) -> str | None:
        level = 0 if parent is None else len(self.above(self.named(parent))) + 1
        if len(others) >= 100:
            return "too_many"
        if level + height > 6:
            return "too_deep"
        if position is not None and not 1 <= position <= len(others) + 1:
            return "bad_position"
        return None

    def put(self, page: Record, others: list[Record], parent: str | None, at: int) -> None:
        page["parent_id"] = parent
        count_again([*others[: at - 1], page, *others[at - 1 :]])

    def save(self, page: Record, title: str, text: str, restored_from: int | None) -> None:
        if (page["title"], page["text"]) == (title, text):
            return
        number = page["version"] + 1
        page.update(title=title, text=text, links=links(text), version=number, edited_at=self.now)
        self.versions.append(version(page, restored_from))

    def create_page(
        self,
        title: str,
        text: str | None = None,
        parent_id: str | None = None,
        position: int | None = None,
    ) -> str | None:
        title, text = title.strip(" \r\n"), text or ""
        others = self.living(parent_id)
        code = (
            refusal_of_title(title)
            or self.refusal_of_text(text)
            or self.refusal_of_parent(parent_id, None)
            or self.refusal_of_place(others, parent_id, 1, position)
        )
        if code:
            return code
        page: Record = {
            "id": f"pg_{len(self.pages) + 1}",
            "title": title,
            "text": text,
            "links": links(text),
            "parent_id": parent_id,
            "position": 0,
            "version": 1,
            "created_at": self.now,
            "edited_at": self.now,
            "deleted_at": None,
            "deleted_with": None,
        }
        self.pages.append(page)
        self.versions.append(version(page, None))
        self.put(page, others, parent_id, position or len(others) + 1)
        return None

    def refusal_of_living(self, page: str, version: int | None) -> str | None:
        found = self.page(page)
        if found is None:
            return "not_found"
        if found["deleted_at"] is not None:
            return "page_deleted"
        if version is not None and version != found["version"]:
            return "old_version"
        return None

    def change_page(
        self,
        page: str,
        version: int | None = None,
        title: str | None = None,
        text: str | None = None,
        append: str | None = None,
        replace: dict[str, str] | None = None,
    ) -> str | None:
        code = self.refusal_of_living(page, version)
        if code:
            return code
        found = self.named(page)
        wanted = found["title"] if title is None else title.strip(" \r\n")
        result: str = found["text"] if text is None else text
        if append is not None:
            result += ("\n" if result and not result.endswith("\n") else "") + append
        code = refusal_of_title(wanted)
        if replace is not None and not code:
            at = places(result, replace["old"])
            code = None if len(at) == 1 else "many_matches" if at else "no_match"
            if not code:
                end = at[0] + len(replace["old"])
                result = result[: at[0]] + replace["new"] + result[end:]
        code = code or self.refusal_of_text(result)
        if not code:
            self.save(found, wanted, result, None)
        return code

    def restore_version(self, page: str, number: int, version: int) -> str | None:
        if self.page(page) is None or number not in [one["number"] for one in self.history(page)]:
            return "not_found"
        code = self.refusal_of_living(page, version)
        if not code:
            old = self.history(page)[number - 1]
            self.save(self.named(page), old["title"], old["text"], number)
        return code

    def move_page(
        self, page: str, parent_id: str | None, position: int | None = None
    ) -> str | None:
        code = self.refusal_of_living(page, None)
        if code:
            return code
        found = self.named(page)
        others = [one for one in self.living(parent_id) if one is not found]
        code = self.refusal_of_parent(parent_id, found) or self.refusal_of_place(
            others, parent_id, self.height(found), position
        )
        if not code:
            left = [one for one in self.living(found["parent_id"]) if one is not found]
            count_again(left)
            self.put(found, others, parent_id, position or len(others) + 1)
        return code

    def delete_page(self, page: str) -> str | None:
        code = self.refusal_of_living(page, None)
        if not code:
            found = self.named(page)
            for one in self.tree(found):
                one.update(deleted_at=self.now, deleted_with=page)
            count_again(self.living(found["parent_id"]))
        return code

    def restore_page(self, page: str) -> str | None:
        found = self.page(page)
        if found is None:
            return "not_found"
        if found["deleted_at"] is None:
            return "not_deleted"
        parent = self.page(found["parent_id"])
        astray = parent is not None and parent["deleted_at"] is not None
        goes_to = None if astray else found["parent_id"]
        others = self.living(goes_to)
        code = self.refusal_of_place(others, goes_to, self.height(found), None)
        if code:
            return code
        back = self.tree(found)
        last = len(others) + 1
        at = last if astray else min(found["position"], last)
        for one in back:
            count_again(self.gone_with(one))
        for one in back:
            one.update(deleted_at=None, deleted_with=None)
        self.put(found, others, goes_to, at)
        return None

    def search(self, q: str) -> list[tuple[str, str | None]]:
        """The ids and the lines of the pages found, for words of plain letters and accents."""
        asked = [plain(one) for one in q.split(" ") if one]
        found = [
            one
            for one in self.pages
            if one["deleted_at"] is None
            and all(word in plain(one["title"]) or word in plain(one["text"]) for word in asked)
        ]
        found.sort(key=lambda one: one["edited_at"], reverse=True)
        found.sort(key=lambda one: not all(word in plain(one["title"]) for word in asked))
        return [(one["id"], line(one["text"], asked)) for one in found]

    def records(self) -> list[Record]:
        """Everything, in the order and the shape of GET /changes."""
        ordered = sorted(self.versions, key=lambda one: (number(one["page_id"]), one["number"]))
        return [*self.pages, *ordered]


def number(page: str) -> int:
    return int(page.removeprefix("pg_"))


def place(page: Record) -> int:
    found: int = page["position"]
    return found


def count_again(pages: list[Record]) -> None:
    for position, one in enumerate(pages, start=1):
        one["position"] = position


def version(page: Record, restored_from: int | None) -> Record:
    return {
        "id": f"{page['id']}_v{page['version']}",
        "page_id": page["id"],
        "number": page["version"],
        "title": page["title"],
        "text": page["text"],
        "saved_at": page["edited_at"],
        "restored_from": restored_from,
    }


def refusal_of_title(title: str) -> str | None:
    fine = 1 <= len(title) <= 200 and "\n" not in title and "\r" not in title
    return None if fine else "bad_title"


def links(text: str) -> list[str]:
    """Rule 4: from each `[[pg_` to the next `]]` on the same line."""
    found: list[str] = []
    for one in text.replace("\r", "\n").split("\n"):
        start = one.find("[[pg_")
        while start >= 0:
            end = one.find("]]", start)
            if end < 0:
                break
            found.append(one[start + 2 : end])
            start = one.find("[[pg_", end + 2)
    return list(dict.fromkeys(found))


def places(text: str, piece: str) -> list[int]:
    return [at for at in range(len(text)) if text.startswith(piece, at)]


def plain(text: str) -> str:
    """Small letters with no accents, for the few accents the tests use."""
    return text.lower().translate(str.maketrans("âãéêíóöüç", "aaeeioouc"))


def line(text: str, asked: list[str]) -> str | None:
    for one in text.replace("\r", "\n").split("\n"):
        if any(word in plain(one) for word in asked):
            return one[:200]
    return None
