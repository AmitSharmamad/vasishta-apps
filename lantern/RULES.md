# Lantern: rules

**Status: written on 9 December 2026, from PLAN.md.**

One user's library of films and talks: what there is, what is said in it and when, where the user stopped, and links that play. REST, JSON in and out, described by an OpenAPI 3.1 file. The app serves no pages: a link opens the film's own file, and the browser or any other player plays it.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /titles` | The titles, newest first; by `channel`, `series`, `kind`, `min_seconds`, `max_seconds`, `state` |
| 2 | `GET /titles/{id}` | One title with its chapters |
| 3 | `GET /titles/{id}/captions` | What is said between `from` and `to` |
| 4 | `GET /titles/{id}/link` | A link that plays the title, from the moment `at` when given |
| 5 | `GET /search` | Titles that hold all the words of `q`, with the moments they are said |
| 6 | `GET /series` | Every series with its parts in order |
| 7 | `GET /continue` | What the user can go on with |

All are read-only. The link opens `GET /media/{file}`, which is not in the API file, and a player says with `POST` to the same address how far the user watched (rule 31).

## A title

| Field | Meaning |
|---|---|
| `id` | `ti_12` |
| `title`, `description`, `channel` | Text |
| `series` | None, or the series' `id` and `name`, this title's `part` and the number of `parts` |
| `kind` | `film`, or `sound` for sound only |
| `language` | Two letters, such as `en`; the captions are in it too |
| `seconds` | The length |
| `made_on` | The day it was made, such as 2026-10-05 |
| `out_at` | From when it plays |
| `leaves_at` | None, or from when it no longer plays |
| `state` | `coming`, `out` or `left` |
| `place` | None, or where the user stopped: `at`, `on` (when that was) and `watched` |

One title read alone also has `chapters`, each with `start` and `name`. A caption has `start`, `end` and `text`.

## Rules

### Times

1. Every place in a title is a whole number of seconds from its start. So are lengths.
2. `out_at`, `leaves_at` and `on` are given in the user's time zone with the offset of that day, such as `2027-04-02T18:00:00+02:00`. Every time given has whole seconds and lies in the years 1971 to 2998 in UTC, whatever its offset; any other is `malformed`.

### What plays

3. A title is `left` from `leaves_at` on, that moment included. Otherwise it is `out` from `out_at` on, that moment included. Otherwise it is `coming`. Only the app's own time decides.
4. Only a title that is `out` gets a link, shows its captions and plays. Otherwise the answer is `not_out_yet` for a coming title and `has_left` for one that left; `details` holds `out_at` or `leaves_at`.
5. Lists, search, series and the title itself show titles of every state.

### Links

6. A link has `media_url`, the address of the MP4 (film) or M4A (sound), and `captions_url`, the address of its captions as WebVTT. With `at`, `media_url` ends in `#t=<at>`; without it, it has no `#`. `at` is 0 or more and less than the title's `seconds`, otherwise `bad_range`.
7. Each address is `/media/<id>.<ending>?until=<second>&signature=<signature>`. The ending is `mp4`, `m4a` or `vtt`. `until` is 24 hours after the link was made, by the real clock, in seconds since 1970. The signature is HMAC-SHA256 over `<id>.<ending>`, a line feed and `until`, with the app's link key, in lower-case hex.
8. An address opens with no other sign-in. Its signature fits that one file and end time only. The same address works as often as wanted.
9. Making a link saves nothing and is no change. Links outlive a reset, a restart and the sign-in they were made with.
10. An address is refused for the first of these that is true: the address is not in UTF-8, such as `/media/%FF`, the query has an unknown or double field, or there is a body (`malformed`); the signature is missing or does not fit (`bad_link`); `until` is reached (`link_expired`); the title is not there any more (`not_found`); the title is not out (rule 4).
11. Each request is checked anew. A film already open is cut off at its next request once the title has left.

### The file

12. `GET` without `Range` gives the whole file with 200, `Content-Length`, `Accept-Ranges: bytes`, `ETag` and `Cache-Control: no-store`. The type is `video/mp4` or `audio/mp4`. The `ETag` is strong and follows the file's content.
13. `Range: bytes=<first>-<last>` gives those bytes, both included, with 206 and `Content-Range: bytes <first>-<last>/<size>`. A `last` past the end means the end. `<first>-` goes to the end. `-<n>` is the last n bytes, or the whole file when n is larger; it is a 206 too.
14. A `first` at or past the end, and `-0`, give 416 with `Content-Range: bytes */<size>` and the error `bad_range`.
15. `Range` is ignored, and the whole file comes with 200, when it is not in that form, has another unit, has its `last` before its `first`, or asks for several ranges. This comes before rule 14: in a file of 10 bytes, `bytes=20-15` gives the whole file, not 416. `bytes` may be in capitals, and spaces may stand around the range.
16. With `If-Range`, the range counts only when the value is exactly the file's `ETag`. Anything else, a date included, gives the whole file with 200.
17. `HEAD` gives the headers of the whole file with 200 and no body, whatever `Range` says.
18. Captions come whole, as `text/vtt` in UTF-8, with `Cache-Control: no-store`. There is one cue for each caption, in order. `&`, `<` and `>` are written as WebVTT needs them.

### Lists

19. `GET /titles` gives the latest `out_at` first, then the lower number in the id. All filters given must fit. `min_seconds` and `max_seconds` are included; a minimum over the maximum is `bad_range`.
20. `channel` is the whole name, without regard to capitals and accents. `series` is an id. One that no title has is `unknown_channel` or `unknown_series`; `details` lists those there are.
21. Lists and search give 10 to a page. `page` starts at 1, and `more` says whether there are others. A page past the end is empty.
22. `GET /titles/{id}/captions` gives each caption that shares any time with the range: it starts before `to` and ends after `from`. `from` is 0 and `to` the title's end when left out. `from` is less than `to` and less than the title's `seconds`, otherwise `bad_range`. `to` may be past the end.

### Search

23. A word is an unbroken run of letters and digits. Everything else separates words, so `don't` is `don` and `t`. Words are the same without regard to capitals and accents: `PASTEIS` is `pastéis`, and `ß` is `ss`. A sign that stands for letters or digits counts as those: `m²` is `m2`, `™` is `tm`, and `½` is the two words `1` and `2`.
24. Only whole words count: `radiator` does not find `radiators`. Their order and how often they are given do not matter.
25. All words of `q` must stand in one place: in the title, in the description, or in one single caption. Words from two places are never put together. Channel, series and chapter names are not searched.
26. Captions are searched only in titles that are `out`.
27. A hit has `found_in`, with those of `title`, `description` and `captions` that hold the words, in that order, and `moments`: every caption that holds them, earliest first. The moment is the caption's `start`.
28. Hits in the title come first, then those in the description, then those in captions alone. Within each, the order is that of rule 19.
29. `q` has 1 to 200 characters. One without any word is `bad_search`.

### Series

30. `GET /series` gives every series by the number in its id, with all its parts by number, whatever their state.

### Where the user stopped

31. A place comes from the starting data, from what happens outside, and from the player: `POST` to a link's address with `&at=<second>` added and no body answers 204. It is refused as in rules 10 and 32. None of the seven operations sets a place.
32. Watching up to a moment needs a title that is `out`, and `at` from 1 to the title's `seconds`, both included, otherwise `bad_range`. The newest place replaces the one before, also when it is earlier in the title.
33. A title is `watched` while its place is in the last 5 %: `at` × 100 is at least `seconds` × 95.
34. `GET /continue` has one entry for each title without a series that has a place, is not watched and is `out`.
35. It has one entry at most for each series that has a place. It starts from the part the user watched last. If that part is not watched to the end and is `out`, it is the entry. If it is watched, the entry is the first later part that is neither watched nor `left`; a `coming` part is shown, with its day. Otherwise the series has no entry.
36. An entry has `title`, `start_at` (the title's own place, or 0 without one) and `reason`: `stopped`, or `next_part` when it comes after a watched part.
37. What was watched last comes first. A series counts from the part watched last. Titles watched at the same time of the app go by which was watched later in fact.

### Requests

38. A field the operation does not know is refused, never ignored. So is a field given twice in the address, and a body where none is taken (`{}` passes as none). Numbers in the address are plain digits, nine at most. An address or body that is not in UTF-8, or that holds half a character such as `\ud800` alone, is `malformed`.
39. Paths are matched as they are written: `//titles`, `/titles/` and `/x/../titles` are `not_found`, never a redirect. An encoded character is that character, so `/%74itles` is `/titles`, with one exception: an encoded slash, `%2F`, never counts as a slash, so `/titles%2Fti_1` is `not_found`. A path that is not in UTF-8 is `malformed`, also where there is no such path. A method that a path does not have gets status 405 with the code `malformed`.
40. The sign-in is checked first, also for a path or method that does not exist: without it, all get 401. Only `/openapi.json`, `/oauth/authorize`, `/oauth/token` and what starts with `/media/` need none. Then comes whether the path and its method exist, then rule 38, then whether the title is there, then rule 4, then the range.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`, also for a link that can't play. The message says what is wrong and what to give. Only `/oauth/token` and `/oauth/authorize` answer in OAuth's own form, `{"error": "invalid_grant"}`.

| Status | Codes |
|---|---|
| 400 | `malformed` |
| 401 | `not_signed_in` |
| 403 | `bad_link`, `link_expired` |
| 404 | `not_found` |
| 409 | `not_out_yet`, `not_coming` |
| 410 | `has_left` |
| 416 | `bad_range`, for bytes of a file |
| 422 | `bad_range`, `bad_search`, `bad_time`, `unknown_channel`, `unknown_series` |
| 500 | `failed` |

`not_coming` and `bad_time` come only from the test controls.

## Sign-in

- OAuth with a code and PKCE. `/oauth/authorize` approves the one test user at once and sends the browser back.
- A code works once, for less than 5 minutes of real time: at exactly 5 minutes it is `invalid_grant`. A token works for less than one hour of real time: at exactly one hour it gets 401. It is renewed with a refresh token.
- A missing, wrong, expired or revoked token gets 401. A revoked refresh token gets `invalid_grant`.
- Sign-ins outlive a reset, but not a restart.
- A token does not open `/media/...`, and a link opens nothing else.

## What can happen from outside

`POST /happen` on the test controls takes one of these:

| Name | Fields | What it does | Reply |
|---|---|---|---|
| `come_out` | `title` | A coming title is out from now: `out_at` becomes the app's time. Any other title is `not_coming` | The title |
| `take_away` | `title` | A title that is out leaves now: `leaves_at` becomes the app's time. Any other title gets the answer of rule 4 | The title |
| `watch` | `title`, `at` | The user watches up to a moment, by rules 32 and 33 | The title |
| `expire_tokens` | | Every access token runs out now; the refresh token still works | `{"done": "expire_tokens"}` |
| `revoke_sign_in` | | Every access and refresh token stops working | `{"done": "revoke_sign_in"}` |

`title` is an id. Links that were made go on working after the last two, until their 24 hours are over.

`PUT /time` takes `now` with an offset. An earlier time than the app's is `bad_time`; the same time is fine.

`GET /changes` lists titles and then places, each by the number in the id. A `title` record has `id`, `title`, `out_at` and `leaves_at`. A `place` record has `title`, `at`, `on` and `turn`; its `id` is the title's. `turn` counts up when the user goes to another title than the last one. Times there are in UTC. Time alone changes no record.

`POST /reset` with no body always puts back the app's own starting data, also after other data was loaded.

## What must always hold

1. Nothing plays, has a link or shows captions unless it is `out`.
2. No `leaves_at` is before its title's `out_at`.
3. Every moment found by a search is the start of a caption that holds all the words, and no such caption is left out.
4. Every place is between 1 and the title's length.
5. `GET /continue` never has a title that is watched or left, and never two parts of one series.
6. A refused request left the data as it was. None of the seven operations changes any data.
7. Any ranges that cover a file, put together, are the file.
8. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. The clocks change on 28 March.
- 26 titles of 10 channels, 23 films and 3 sound only, with their files in `media/`. Three are coming, one has left, and two leave soon.
- Three series: "From Hut to Hut", about hiking in Slovenia, in four parts; a piano course; and a year at a pond.
- Older versions that say something else than the new ones, the same subject in another language, and titles with nearly the same name.
- Places: some titles watched to the end, some not, and one series whose next part is not out yet.

The data is refused as `malformed` unless all of this holds:

- Ids are `ti_` or `se_` with a number from 1, of nine digits at most and with no 0 in front, each once. Each title has a file of its own in `media/`, which ends in `.mp4` for a film and `.m4a` for sound.
- Every text (the user, titles, channels, descriptions, captions, and the names of series and chapters) has 1 to 1000 characters, not only spaces. It is one line of visible signs and plain spaces: no line break, tab, no-break space or invisible sign, such as a zero-width space or a soft hyphen.
- `language` is two small letters from a to z. `made_on` is written like 2026-10-05. `seconds` is at least 1.
- `now` has a local time with no offset and a named time zone.
- `series` and `part` are given together. The parts of a series are 1, 2, 3 and so on with none missing, and a series has at least one.
- `made_on` is not after the day of `out_at` in the user's time zone. `leaves_at` is after `out_at`.
- There is at least one chapter. The first starts at 0, and each later one after the one before and before the title's end.
- There may be no captions. Each caption ends after it starts and not after the title's end, and starts no earlier than the one before ends.

Places are watched one after the other, oldest first, each by rule 32 at its own time `on`; none is after the app's date. A place that breaks this is refused with the code of the rule, or `bad_time`.

## Left out

Pages, posters, accounts, uploads, comments, likes, lists of one's own, several qualities, downloads for offline, and captions in a second language.
