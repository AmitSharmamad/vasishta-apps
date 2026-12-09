# Notes: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's notes: pages with pages under them, links between pages, search, the history of every page, and deleted pages that can come back. REST, JSON in and out, described by an OpenAPI 3.1 file. The pages and their versions can also be read straight from the database.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /pages` | All pages in the order of the tree, or only those under the page `under` |
| 2 | `GET /pages/{id}` | One page with its text, its subpages, its links and the pages that link to it |
| 3 | `POST /pages` | Creates a page, at the top or under another |
| 4 | `PATCH /pages/{id}` | Changes the title, the whole text or a part of it |
| 5 | `POST /pages/{id}/move` | Puts a page, with all that is under it, in another place |
| 6 | `DELETE /pages/{id}` | Deletes a page and all that is under it |
| 7 | `GET /deleted-pages` | The deleted pages |
| 8 | `POST /pages/{id}/restore` | Brings back a deleted page with the subpages that went with it |
| 9 | `GET /pages/{id}/versions` | A page's history, without the texts |
| 10 | `GET /pages/{id}/versions/{number}` | One version, with its text |
| 11 | `POST /pages/{id}/versions/{number}/restore` | Makes an old version the newest one |
| 12 | `GET /search` | The pages that hold every word of `q` |

## A page

| Field | Meaning |
|---|---|
| `id` | `pg_12`. Pages are numbered from 1 in the order they are created, and a number is never used again |
| `title` | One line |
| `text` | Markdown, kept exactly as given |
| `version` | The number of its newest version |
| `parent_id` | The page it is under, or null at the top |
| `path` | The titles above it, from the top down; empty at the top |
| `position` | Its place among the pages with the same parent, from 1 |
| `subpages` | The pages right under it, in order, each with `id` and `title` |
| `links` | The pages its text links to, each with `id`, `title`, `path` and `deleted` |
| `backlinks` | The pages whose text links to it, each with `id`, `title` and `path` |
| `created_at`, `edited_at` | UTC, as `2027-03-22T08:00:00Z`. `edited_at` is when the newest version was saved |
| `deleted_at` | When it was deleted, or null |
| `deleted_with` | The page whose deletion took it, itself when it was deleted by its own id, or null |

A version holds `page_id`, `number`, `title`, `text`, `saved_at` and `restored_from`, the number it was restored from or null.

A page that is not deleted is called living below.

## Rules

### Titles and text

Two words hold for all rules. White space is every character that Unicode calls white space, such as a tab, a line break or a no-break space, and U+001C to U+001F. A line break is `\n`, `\r`, or `\r\n`, which counts as one; a lone `\r` ends a line like any other.

1. White space around a title is dropped. What is left has 1 to 200 characters and no line break, or it is refused with `bad_title`.
2. Titles need not differ, not even under one parent. Only an id names a page.
3. A text has 0 to 20,000 characters. Nothing is trimmed, added or rewritten. A character is one Unicode code point, here and wherever a length is given. Half a character, such as `\ud800` alone in JSON, is `malformed` in any field.

### Links

4. A link is written `[[pg_12]]` anywhere in a text. It begins at `[[pg_` and ends at the next `]]` on the same line; with no `]]` on that line it is plain text. The app does not read the Markdown, so a link in a code block is a link too. Any other `[[...]]` is plain text, and so is everything in a title.
5. What stands between the brackets must be the id of a page that exists, living or deleted, or the request is refused with `unknown_page`. A new page can't link to itself, since it has no id yet. Later it can, and then it is in its own `links` and `backlinks`.
6. The text holds the id and never the title. So renaming, moving, deleting or restoring a page changes no text and makes no version of the pages that link to it.
7. `links` lists each linked page once, in the order it first stands in the text, as that page is now: a renamed page with its new title, a moved page with its new path, a deleted page with its last title, the path by rule 34 and `deleted` true, and a restored page with `deleted` false again.
8. `backlinks` lists the living pages whose newest text links here, each once, by number. A page that is deleted leaves the list and comes back when it is restored.

### Edits

9. `PATCH` takes the `version` the edit is based on. If it is not the page's newest version, the edit is refused with `old_version` and the details give `newest`. This is so for every edit, an append or a change of title included.
10. An edit gives `title`, or one of `text`, `append` and `replace`, or `title` and one of those. None of the four, or two of the last three, is `malformed`.
11. `text` is the whole new text, and may be empty.
12. `append` is put at the end and has 1 character or more. If the text so far is not empty and does not end with `\n`, one `\n` is put between the two, also after a lone `\r`, which then makes `\r\n`.
13. `replace` has `old`, of 1 character or more, and `new`, which may be empty. `old` must stand in the text exactly once, with the same capitals, spaces and line breaks. It is refused with `no_match` when it is not there, and with `many_matches` when it is there more than once; the details give the `count`. Places that overlap are counted one by one, so `aa` stands twice in `aaa`. The title is not searched.
14. Rules 1, 3 and 5 hold for the title and text that result.

### Versions

15. A new page has version 1. An edit or a restored version that changes the title or the text makes the next one, with the whole title and the whole text. A change to both at once makes one version.
16. An edit that leaves the title and the text as they were makes no version, changes nothing and is not an error.
17. Moving, deleting and restoring a page make no version. A version does not hold the parent or the position.
18. `POST /pages/{id}/versions/{number}/restore` takes the page's newest `version`, as in rule 9. It makes a new version with the old one's title and text, and `restored_from` is the old one's number. The versions in between stay. By rule 16 it changes nothing when the page already has that title and text.
19. `GET /pages/{id}/versions` gives the newest first.

### The tree

20. A page at the top is on level 1, and no page is below level 6. What would go deeper is refused with `too_deep`.
21. At most 100 living pages have the same parent, and at most 100 are at the top. One more is refused with `too_many`.
22. The living pages with one parent have the positions 1, 2, 3 and so on, with no gap.
23. A new page goes to `position`, and those from there on move down by one. With no `position` it goes last. A position runs from 1 to one more than the number of living pages there, or it is refused with `bad_position`, and the details give `last`, the highest allowed.

### Moving

24. `move` needs `parent_id`, null for the top, and may give `position`. All that is under the page goes with it. The page is first taken out of its old place, where the gap closes, and then put in by rule 23. So under the same parent the highest position is the number of pages there.
25. A page can't go under itself or under any page below it: `bad_parent`.
26. For rule 20 the lowest living page under the moved one counts.
27. A move to the place where the page already is changes nothing and is not an error. A move takes no `version`.

### Deleting and bringing back

28. Deleting a page deletes every living page under it, at any level. All get the same `deleted_at`, and `deleted_with` is the page that was named. They keep their parent and position, and the gap among the living pages closes. The reply lists the pages that went, in the order of the tree.
29. A page that had been deleted before by its own id stays as it was: it keeps its own `deleted_at` and `deleted_with`, and does not come back with the page above it.
30. Any deleted page can be restored. With it come the pages below it that went in the same deletion, that is, those with the same `deleted_with`, each under the same parent as before. The rest stays deleted.
31. If the parent is living, or the page was at the top, the restored page goes back there, to the position it had, or last when there are now fewer pages. Those from there on move down by one.
32. If the parent is deleted, the restored page goes to the top, last, and stays there even if the parent is restored later.
33. Pages restored below another keep their order, and their positions are counted again from 1. Rules 20 and 21 hold for a restore too: when there is no room, it is refused and nothing comes back.
34. A deleted page can be read by its id, and so can its versions. Its `path` is the titles above it by `parent_id`, deleted or not. Its `subpages` are those right under it with the same `deleted_with`. It can't be changed, moved, deleted again, given a subpage or have a version restored: `page_deleted`. Restoring a living page is refused with `not_deleted`.
35. `GET /deleted-pages` gives every deleted page on its own line, latest `deleted_at` first, then by number. Deleted pages are left out of `GET /pages` and `GET /search`. Nothing is ever removed for good.

### Lists and search

36. `GET /pages` goes down the tree: a page, then all that is under it, then the next one, by position. `under` leaves out the page it names.
37. `q` is cut into words at its white space. A page is found when every word stands somewhere in its title or its text, also inside a longer word. One word may be in the title and another in the text. Capitals and accents do not matter, so `atlantico` finds `Atlântico`. In both `q` and the page, capitals are folded by Unicode's full case folding (`ß` becomes `ss`), characters are taken apart (NFD), the marks with a combining class other than 0 are dropped, and what is left is put together again (NFC). Then whole characters are compared, so `가` does not find `각`. Every other character is an ordinary one, quotes included. The text is searched as it is written, so `pg_12` finds the links to that page, and the title of a linked page is not found.
38. `q` has 1 to 200 characters and at least one word, or it is `malformed`.
39. Pages with every word in the title come first, then the others. In each group the latest `edited_at` comes first, then the lowest number.
40. Each page found has a `line`: the first line of its text that holds one of the words, without its line break and cut after 200 characters, or null.
41. `GET /pages`, `GET /deleted-pages` and `GET /pages/{id}/versions` give 50 to a page, `GET /search` 20. `page` asks for the next ones, from 1, and `more` says whether there are others. A `page` past the end is empty.

### Requests

42. Every call with a body may carry a `request_id` of 1 to 100 characters. When a change was made with that id and the same call comes again, nothing changes, and the reply is the page as it is now, with the same status as the first time. The same call has the same operation, the same page and version number in the address, and the same body. Any other call with that id is refused with `request_id_used`. A call that is accepted but changes nothing, by rule 16 or 27, uses its `request_id` too.
43. A `request_id` whose request was refused can be used again.
44. In a body, null is the same as a field left out, except that `parent_id` in a move must be given. The order of the fields does not matter.
45. A refused request changes nothing, and a change is made whole or not at all.
46. A field or a query value that the operation does not know is `malformed`, never ignored, whatever its value, null included. So is a query value given twice, and a query that is not in UTF-8. So is any body, even `{}`, on a call that takes none: every `GET`, and `DELETE`.
47. A body is JSON with the content type `application/json`, with or without parameters such as `charset`. With no content type it is read as JSON; with any other it is `malformed`. A body has 8 MB, that is 8,000,000 bytes, at most, or it is `malformed`. Rules 46 and 47 hold for the test controls too.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed` |
| 401 | `not_signed_in` |
| 404 | `not_found` |
| 405 | `malformed`, for a method the address does not have |
| 409 | `request_id_used`, `page_deleted`, `not_deleted`, `old_version` |
| 422 | `bad_time` on the test controls, `bad_title`, `no_match`, `many_matches`, `too_long`, `unknown_page`, `bad_parent`, `too_many`, `too_deep`, `bad_position` |
| 500 | `failed`, for a fault of the app itself, such as a lost database |

When several are true, the first in this order is given:

1. `not_signed_in`, also for an address that does not exist
2. `malformed`
3. `request_id_used`
4. `not_found`: the page in the address, then the version in the address
5. `page_deleted` or `not_deleted`, for the page in the address
6. `old_version`
7. `bad_title`
8. `no_match`, `many_matches`
9. `too_long`
10. `unknown_page`, for a link
11. The parent, or the page in `under`: `unknown_page`, then `page_deleted`, then `bad_parent`
12. `too_many`, `too_deep`, `bad_position`

A page named in the address that does not exist is `not_found`. One named anywhere else is `unknown_page`. A version in the address is written in plain digits, `3`, with no sign, point or zero in front. A whole number written with a sign or a zero in front, such as `+3`, `-3` or `03`, names no version and is `not_found`. Anything else, such as `3.0` or `x`, is `malformed`.

## Sign-in

- A key in the address: `?key=...` on every call. The OpenAPI file describes it and can itself be read without it.
- A missing, wrong or revoked key gets 401.
- The key is never in the app's logs, in a reply or in the database.

## The database

MongoDB, on 127.0.0.1:4309. The database `notes` holds two collections:

| Collection | One document for each | Fields |
|---|---|---|
| `pages` | page, living or deleted | `_id` (the page's id), `title`, `text`, `links`, `parent_id`, `position`, `version`, `created_at`, `edited_at`, `deleted_at`, `deleted_with` |
| `versions` | version of a page, the newest included | `_id` (as `pg_12_v3`), `page_id`, `number`, `title`, `text`, `saved_at`, `restored_from` |

- The fields mean the same as above. `links` is a list of ids, by rule 7. Times are dates. Nothing is left out: what is empty is null.
- The user `reader` has the right to read these two collections, each by its name, and to list the names of the collections in `notes`. It can read nothing else and change nothing. Its password is its own, so a revoked key does not stop it.
- What a call has changed is in the database before its reply is sent, and all of a change becomes visible at one moment.
- The request ids, the starting data and the app's own state are in another database, `private`.

## What can happen from outside

`POST /happen` on the test controls takes one of these. The first five are what the user does on another device. They obey every rule above, except that they have no `request_id` and are always based on the newest version. Their reply is the page, or for `delete_page` the pages that went.

| Name | Fields | What it does |
|---|---|---|
| `create_page` | `title`, `text`, `parent_id`, `position` | As `POST /pages` |
| `change_page` | `page`, and `title`, `text`, `append` or `replace` | As `PATCH` |
| `move_page` | `page`, `parent_id`, `position` | As `move` |
| `delete_page` | `page` | As `DELETE` |
| `restore_page` | `page` | As `POST /pages/{id}/restore` |
| `revoke_key` | | The key stops working. It stays revoked after `POST /reset` and a restart |
| `bring_back_key` | | The same key works again |

A `page` that does not exist is `not_found`. `PUT /time` to a time before the app's own is refused with 422 `bad_time`; nothing falls due by itself. A time has an offset and whole seconds. One that is written another way is refused with `bad_time`, here and in the data of `POST /reset`; one that is not a text is `malformed`.

`POST /reset` with no body always puts back the app's own starting data, also after other data was loaded or the app was started again. Data given to it has 8 MB at most, by rule 47.

`GET /changes` gives the records of kind `page` by number, then those of kind `version` by page and number. A record has the fields of its document in the database, with `id` for `_id` and times as text.

## What must always hold

The random tests check these after every action:

1. Every living page's parent is null or a living page, and following the parents always ends at the top, after 6 levels at most.
2. The living pages with one parent have the positions 1 to their number, 100 at most.
3. Each page has the versions 1 to `version`, and the newest has the page's title, text and `edited_at`.
4. Every link names a page that exists. Page A is in B's `backlinks` exactly when A is living and B is in A's `links`.
5. Two versions of a page that follow each other differ in the title or the text.
6. A moved, deleted or restored page leaves every text as it was.
7. A refused request left the data as it was.
8. `GET /changes` applied to the starting data gives the current data.
9. The database, the app and the app after a restart hold the same.
10. The same actions from the same start give the same data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin.
- The file holds `now` and `history`, a list of `{"at": time, "do": action}`, where an action is one of the first five in the table above, written the same way. They come oldest first and none is after `now`, or the data is refused with `bad_time`. They are played one after the other, so impossible data is refused.
- About 80 pages of Maya Lindqvist, product lead at Halden in Berlin: work, Compass 2.0, meeting notes, the Atlântico workshop, the Team offsite, people, home, travel, recipes and reading.
- Links between them, titles that are the same or nearly so, facts that were right once and are corrected on another page, and work left unfinished.
- 35 pages with several versions, 14 of them with three or more.
- Six deleted pages, from four deletions: one page was deleted before the page above it, and one is still linked to.

## Left out

Tables, live editing together, sharing, comments, attachments, tags, templates, links by title, and removing a page for good.
