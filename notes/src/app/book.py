"""The rules of the notes: every change to the pages, whoever makes it.

The store hands each change a copy of the book and throws the copy away when it is refused, so a
change may stop at any point. The numbers in the comments are the rules in RULES.md.
"""

from collections.abc import Callable, Iterator
from dataclasses import dataclass, field, replace
from datetime import datetime

from app.errors import Refused
from app.pages import Page, Record, Sent, Version, version_id
from app.texts import appended, links, replaced

LONGEST_TITLE = 200
LONGEST_TEXT = 20_000
DEEPEST = 6
MOST = 100


@dataclass(frozen=True)
class Edit:
    """The parts of a page to change; `replace` is the old piece and the new one."""

    title: str | None = None
    text: str | None = None
    append: str | None = None
    replace: tuple[str, str] | None = None


@dataclass
class Book:
    now: datetime
    pages: dict[str, Page] = field(default_factory=dict)
    versions: dict[str, Version] = field(default_factory=dict)
    requests: dict[str, Sent] = field(default_factory=dict)

    def copy(self) -> "Book":
        return Book(self.now, dict(self.pages), dict(self.versions), dict(self.requests))

    # Finding

    def get(self, page_id: str) -> Page:
        """The page in the address of a call, living or deleted."""
        if page_id not in self.pages:
            raise Refused("not_found", f"there is no page '{page_id}'; find its id with a search")
        return self.pages[page_id]

    def living(self, page_id: str) -> Page:
        page = self.get(page_id)
        if page.deleted_at is not None:
            raise Refused(
                "page_deleted", f"{page.id} is deleted; restore it first", {"id": page.id}
            )
        return page

    def named(self, page_id: str) -> Page:
        """A living page named in a body or a query, not in the address."""
        if page_id not in self.pages:
            raise Refused("unknown_page", f"there is no page '{page_id}'", {"id": page_id})
        return self.living(page_id)

    def version(self, page_id: str, count: int | str) -> Version:
        """A version by its number; as text, only plain digits name one."""
        page = self.get(page_id)
        found = self.versions.get(version_id(page_id, count))
        if found is None:
            message = f"{page_id} has no version {count}; it has 1 to {page.version}"
            raise Refused("not_found", message)
        return found

    def children(self, parent_id: str | None, deleted_with: str | None = None) -> list[Page]:
        """The pages right under one, in order: the living ones, or those of one deletion."""
        found = [
            one
            for one in self.pages.values()
            if one.parent_id == parent_id and one.deleted_with == deleted_with
        ]
        return sorted(found, key=lambda one: one.position)

    def below(self, page: Page) -> Iterator[Page]:
        """All that is under a page, down the tree; under a deleted one, what went with it."""
        for child in self.children(page.id, page.deleted_with):
            yield child
            yield from self.below(child)

    def above(self, page: Page) -> list[Page]:
        """The pages above one, deleted or not, from the top down."""
        found: list[Page] = []
        while page.parent_id is not None:
            page = self.pages[page.parent_id]
            found.insert(0, page)
        return found

    def height(self, page: Page) -> int:
        """How many levels a page takes up, with all that is under it."""
        below = (self.height(one) for one in self.children(page.id, page.deleted_with))
        return 1 + max(below, default=0)

    # Changing

    def once(
        self, request_id: str | None, call: str, body: Record, act: Callable[[], Page]
    ) -> Page:
        """The change made, or the page it was made to when the same request came before (42)."""
        if request_id is None:
            return act()
        sent = self.requests.get(request_id)
        if sent is None:
            page = act()
            self.requests[request_id] = Sent(request_id, call, body, page.id)
            return page
        if (sent.call, sent.body) != (call, body):
            message = f"request_id '{request_id}' was used for another request; give a new one"
            raise Refused("request_id_used", message)
        return self.pages[sent.page_id]

    def create(self, title: str, text: str, parent_id: str | None, position: int | None) -> Page:
        page = Page(
            id=f"pg_{len(self.pages) + 1}",
            title=titled(title),
            text=text,
            links=self.linked(text),
            parent_id=parent_id,
            position=0,
            version=1,
            created_at=self.now,
            edited_at=self.now,
        )
        if parent_id is not None:
            self.named(parent_id)
        self.place(page, parent_id, position)
        self.keep(page, None)
        return self.pages[page.id]

    def change(self, page_id: str, edit: Edit, version: int | None = None) -> Page:
        """The page edited; with no version given, whatever its newest one is."""
        page = self.living(page_id)
        newest(page, version)
        title = page.title if edit.title is None else titled(edit.title)
        text = page.text if edit.text is None else edit.text
        if edit.append is not None:
            text = appended(text, edit.append)
        if edit.replace is not None:
            text = replaced(text, *edit.replace)
        return self.save(page, title, text, None)

    def restore_version(self, page_id: str, count: str, version: int) -> Page:
        old = self.version(page_id, count)
        page = self.living(page_id)
        newest(page, version)
        return self.save(page, old.title, old.text, old.number)

    def move(self, page_id: str, parent_id: str | None, position: int | None) -> Page:
        page = self.living(page_id)
        if parent_id is not None:
            parent = self.named(parent_id)
            if page in (parent, *self.above(parent)):
                message = f"{page.id} can't go under itself or a page below it; pick another parent"
                raise Refused("bad_parent", message, {"id": parent_id})
        self.place(page, parent_id, position)
        self.count(self.children(page.parent_id))
        return self.pages[page.id]

    def delete(self, page_id: str) -> list[Page]:
        page = self.living(page_id)
        for one in (page, *self.below(page)):
            self.pages[one.id] = replace(one, deleted_at=self.now, deleted_with=page.id)
        self.count(self.children(page.parent_id))
        page = self.pages[page.id]
        return [page, *self.below(page)]

    def restore(self, page_id: str) -> Page:
        page = self.get(page_id)
        if page.deleted_at is None:
            raise Refused(
                "not_deleted", f"{page.id} is not deleted, so there is nothing to restore"
            )
        parent_id, position = self.way_back(page)
        back = [page, *self.below(page)]
        for one in back:
            self.pages[one.id] = replace(one, deleted_at=None, deleted_with=None)
        for one in back:
            self.count(self.children(one.id))
        self.place(self.pages[page.id], parent_id, position)
        return self.pages[page.id]

    def way_back(self, page: Page) -> tuple[str | None, int | None]:
        """The parent and position a deleted page goes back to (31, 32)."""
        if page.parent_id is not None and self.pages[page.parent_id].deleted_at is not None:
            return None, None
        return page.parent_id, min(page.position, len(self.children(page.parent_id)) + 1)

    # What every change goes through

    def linked(self, text: str) -> tuple[str, ...]:
        """The links of a text that may be kept (3, 5)."""
        if len(text) > LONGEST_TEXT:
            message = f"the text would have {len(text)} characters; {LONGEST_TEXT} is the most"
            raise Refused("too_long", message, {"characters": len(text), "most": LONGEST_TEXT})
        found = links(text)
        for one in found:
            if one not in self.pages:
                message = f"[[{one}]] links to no page; write a link as [[pg_12]], with a page's id"
                raise Refused("unknown_page", message, {"id": one})
        return found

    def save(self, page: Page, title: str, text: str, restored_from: int | None) -> Page:
        """The next version, or nothing at all when title and text stay the same (15, 16)."""
        found = self.linked(text)
        if (title, text) != (page.title, page.text):
            page = replace(
                page,
                title=title,
                text=text,
                links=found,
                version=page.version + 1,
                edited_at=self.now,
            )
            self.pages[page.id] = page
            self.keep(page, restored_from)
        return page

    def keep(self, page: Page, restored_from: int | None) -> None:
        name = version_id(page.id, page.version)
        self.versions[name] = Version(
            id=name,
            page_id=page.id,
            number=page.version,
            title=page.title,
            text=page.text,
            saved_at=page.edited_at,
            restored_from=restored_from,
        )

    def place(self, page: Page, parent_id: str | None, position: int | None) -> None:
        """Puts a living page under a parent, if it may go there (20 to 24)."""
        others = [one for one in self.children(parent_id) if one.id != page.id]
        where = "at the top" if parent_id is None else f"under {parent_id}"
        if len(others) >= MOST:
            raise Refused("too_many", f"there are {MOST} pages {where}, the most there can be")
        level = 0 if parent_id is None else len(self.above(self.pages[parent_id])) + 1
        deepest = level + self.height(page)
        if deepest > DEEPEST:
            message = f"this would reach level {deepest} {where}; {DEEPEST} is the deepest"
            raise Refused("too_deep", message, {"level": deepest, "deepest": DEEPEST})
        last = len(others) + 1
        if position is None:
            position = last
        if not 1 <= position <= last:
            message = f"give a position from 1 to {last} {where}, or none to put the page last"
            raise Refused("bad_position", message, {"last": last})
        others.insert(position - 1, replace(page, parent_id=parent_id))
        self.count(others)

    def count(self, pages: list[Page]) -> None:
        """Gives pages with one parent the positions 1, 2, 3 and so on."""
        for position, page in enumerate(pages, 1):
            self.pages[page.id] = replace(page, position=position)


def newest(page: Page, version: int | None) -> None:
    """Refuses an edit that is not based on the newest version (9)."""
    if version not in (None, page.version):
        message = (
            f"{page.id} is at version {page.version}, not {version}; "
            "read it again and base the edit on what it says now"
        )
        raise Refused("old_version", message, {"given": version, "newest": page.version})


def titled(title: str) -> str:
    """The title as it is kept (1)."""
    title = title.strip()
    if not 1 <= len(title) <= LONGEST_TITLE or "\n" in title or "\r" in title:
        message = f"a title is one line of 1 to {LONGEST_TITLE} characters"
        raise Refused("bad_title", message, {"most": LONGEST_TITLE})
    return title
