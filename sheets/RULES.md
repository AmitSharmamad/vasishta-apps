# Sheets: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's workbooks: cells, formulas, sorting, filtering and CSV import. gRPC, described by `proto/sheets.proto`.

The `date` header of every answer is the app's own time, never the real one.

A page in a browser may call from any origin, with gRPC-Web at the same address and the same sign-in: `OPTIONS` is answered with 204 and the CORS headers, which every answer carries.

## Operations

| # | Method | What it does |
|---|---|---|
| 1 | `ListWorkbooks` | The workbooks with their sheets, by name if given |
| 2 | `ReadRows` | A sheet's rows, streamed one by one, filtered if asked |
| 3 | `WriteCells` | Writes values and formulas into many cells as one change |
| 4 | `Insert` | Puts empty rows or columns into a sheet |
| 5 | `Delete` | Takes rows or columns out of a sheet |
| 6 | `SortRows` | Sorts the rows of a range |
| 7 | `ImportCsv` | Writes a CSV text into a sheet |
| 8 | `CreateWorkbook` | Makes a workbook |
| 9 | `AddSheet` | Adds an empty sheet to a workbook |
| 10 | `RenameSheet` | Renames a sheet |
| 11 | `DeleteSheet` | Deletes a sheet |

The first two read. The other nine are **changes**.

## Words

- Workbooks are `book_2`, sheets `sheet_7`. Both are counted over the whole app, and a number is never used again.
- A cell is named `B3`, a range `A2:F40`, rows `5:7` and columns `C:D`. One row `5` and one column `C` are fine too. Small letters are fine. In a request these carry no `$` and no sheet name.
- Rows and columns may be given in either order: `7:5` means `5:7` and `D:C` means `C:D`, and the reply says `5:7`. A row has no zero in front: `05` is refused.
- A range may name any two opposite corners. A single cell is a range too.
- A **value** is a number, a text, true or false, an error, or empty.
- Lengths are counted in characters, not bytes.
- "Ignoring capitals" means that each character is made small before comparing. Accents count: `é` is not `e`.

A cell in a reply has its name, its value as one of `number`, `text`, `truth` and `error`, and its `formula` if it has one. An empty value has none of the four.

## Rules

### Limits

1. A sheet has 5000 rows and 100 columns, `A` to `CV`. A workbook has 1 to 20 sheets and at most 50000 cells with something written in them. There are at most 50 workbooks.
2. A text is at most 5000 characters. A formula is at most 1000 characters when written, with its `=`. Only the text as given is measured. The app itself may make a formula longer afterwards, for any cause: the one way of writing (rule 23) puts quotes around a sheet's name, an insert turns `A9` into `A10`, a lost reference becomes `#REF!`, a sheet gets a longer name. Such a formula is kept and worked out like any other, but writing its long text again is refused with `BAD_TEXT`.
3. A change that would go past a limit of rule 1 is refused with `TOO_BIG`. A name of a cell, range, row or column that lies outside the sheet is refused with `BAD_CELL` or `BAD_RANGE`.

3a. The formulas of a workbook take at most 10000000 of **work**, so that no change takes long. Work is counted over all its formulas: 1 for each cell that a formula names, filled or not, each range counted whole and every time it is named, also in an `IF` argument that is not chosen and under an unknown function. `=SUM(A1:B9)+A1` takes 19. On top, a text counts 1 for every full 20 characters, each time a formula uses a cell that shows it as a single value (not in a range or reference that rule 19 only picks numbers from), each time an `&` gives it, and each time `SUMIF` tests it beside a filled cell of the range it adds up. What is never worked out, such as the `IF` argument not chosen or a formula that shows `#CIRC!`, has no such extra. A change that would go past 10000000 is refused with `TOO_MUCH_WORK`; exactly 10000000 is fine. Inserting rows can do that too, since ranges grow.

### What a written value means

4. The `input` of a cell is taken as given, spaces included. The first line that fits decides:

| Input | Meaning |
|---|---|
| Nothing | The cell is emptied |
| Starts with `'` | A text: everything after that one `'`. A lone `'` is a text of no characters |
| Starts with `=` | A formula |
| A number, as rule 5 says | That number |
| `true` or `false`, in any capitals | True or false |
| Anything else | A text |

5. A number is digits, with a `-` before them if it is below zero, and a `.` with more digits after them if it has decimals. It has at most 11 digits before the point and 8 after it, and no zero in front except a single one, as in `0.5`. So `12`, `-0.50` and `238.40` are numbers. `+5`, `.5`, `5.`, `1,200`, `€5`, `5%`, `1e3`, ` 12`, `01069` and a number with too many digits are texts and stay as written. `-0` and `-0.00` are the number 0. `-01` is a text.
6. There is no separate kind for days. A day is the text `2027-04-07`, and in that form days sort, compare and filter in the right order. There are no sums with days.

### Numbers

7. Numbers are decimal, never binary: 0.1 + 0.2 is exactly 0.3. Each number has at most 8 decimals and is below 100000000000 (11 digits) on either side of zero.
8. `+`, `-` and `SUM` are exact. The result of each `*`, each `/` and each `AVERAGE` is rounded to 8 decimals, and a half goes away from zero. So `=2/3` is 0.66666667 and `=1/3*3` is 0.99999999. `SUM` and `AVERAGE` round only their end result.
9. A result that is too large for rule 7 is `#VALUE!`. In `SUM` and `AVERAGE` only the end result is checked.
10. A number is shown with no zeros at the end and no exponent: `238.40` is shown as `238.4`, and zero is never `-0`.

### Formulas

11. A formula holds numbers, texts in `"`, `TRUE` and `FALSE`, references, brackets, operators and functions. `""` inside a text stands for one `"`. Numbers have digits on both sides of the point, and here zeros in front are allowed: they do not count as digits and are dropped, so `=007.50` is kept as `=7.5`. An address is different: `A01` is an unknown word (rule 32). Between arguments stands a `,`. Spaces, tabs and line ends between the parts mean nothing; inside a number, a word, a reference or a range there are none.
12. Operators, the strongest first. Those on one line are worked out from left to right.

| Operators | Takes |
|---|---|
| `-` before a value | A number |
| `*` `/` | Numbers |
| `+` `-` | Numbers |
| `&` | Anything, joined as text |
| `=` `<>` `<` `<=` `>` `>=` | Anything, gives true or false |

13. In arithmetic (`-` before a value, `*`, `/`, `+`, `-`) empty counts as 0. A text, also one that looks like a number, and true or false give `#VALUE!`. Dividing by zero gives `#DIV/0!`.
14. `&` joins a number as rule 10 shows it, true or false as `TRUE` or `FALSE`, and empty as nothing. A result longer than 5000 characters is `#VALUE!`.
15. In a comparison, numbers compare by size. Texts compare ignoring capitals, character by character, by their Unicode number; a text that begins another comes first. False is less than true. Of two different kinds, a number is less than a text, and a text is less than true or false. Empty acts as 0 beside a number, as a text of no characters beside a text, as false beside true or false, and equals empty.
16. A reference is `A1`, a range `A1:B9`, or either on another sheet of the same workbook: `Rates!B2`, `'Other sheet'!A1:B9`. Quotes are needed unless the sheet's name is only the letters a to z and A to Z, or such a letter followed by letters, digits and `_`. Capitals in the name do not matter. `$` may stand before the column, the row or both. It matters only when sorting (rule 41).
17. A range can stand only as a whole argument of `SUM`, `AVERAGE`, `COUNT`, `MIN`, `MAX` or an unknown function, and as the first and third argument of `SUMIF`. The criterion of `SUMIF` is one value: a range there is refused, also one of a single cell such as `A1:A1`, while the reference `A1` is fine.
18. The functions, with small or capital letters:

| Function | Arguments | Result |
|---|---|---|
| `SUM` | 1 to 30 | The sum; 0 with no number |
| `AVERAGE` | 1 to 30 | The sum divided by how many; `#DIV/0!` with no number |
| `COUNT` | 1 to 30 | How many numbers |
| `MIN`, `MAX` | 1 to 30 | The smallest, the largest; 0 with no number |
| `IF` | condition, then, and otherwise if wanted | One of the two; `FALSE` if the condition is false and there is no third argument |
| `SUMIF` | range, criterion, and the range to add up if it is another one | The sum of the numbers whose cell in the first range fits |

19. In the first four lines of that table, an argument that is a reference or a range gives only its numbers: texts, true, false and empty cells are passed over. Any other argument is worked out first: a number counts, empty is passed over, and a text, true or false gives `#VALUE!`, except in `COUNT`, which passes over it. A reference in brackets, `(A1)`, is such an other argument.
20. `IF`'s condition is true, false, a number (0 is false, any other is true) or empty (false). A text gives `#VALUE!`. Only the argument that is chosen is worked out, so an error in the other one does not show.
21. A formula whose result is empty, such as `=A1` with `A1` empty, shows nothing and counts as empty everywhere.
22. These are refused with `BAD_FORMULA`, and nothing is written: a formula that can't be read, a wrong number of arguments, a range where none can stand (rule 17), such as in `IF` or as the criterion of `SUMIF`, an argument 1 or 3 of `SUMIF` that is not a reference or a range, a whole row or column such as `B:B`, a reference outside the sheet's limits, a sheet that the workbook does not have, a number with too many digits, and brackets, functions and `-` signs more than 50 deep.
23. A formula is kept in one way of writing: functions, columns, `TRUE` and `FALSE` in capitals, no spaces between the parts, numbers as in rule 10, ranges from their top left to their bottom right corner (a `$` stays with its row or column), and sheets by their name as it is now, in quotes unless the name is only letters a to z and A to Z. Brackets stay. `= sum( b9:b2 ) * 0.190` is kept as `=SUM(B2:B9)*0.19`.

### Criteria

24. `SUMIF` and the filters of `ReadRows` share one kind of criterion. A text criterion may start with `=`, `<>`, `<`, `<=`, `>` or `>=`; without one it means `=`. Spaces right after the sign are passed over, so `>= 100` is `>=100`. What follows is read as a number (rule 5), true or false, or a text, with nothing special about `'`. A criterion that is a number, true or false means "equal to this". An empty one means the same as a text of no characters.
25. A value fits only when it is of the same kind as what it is compared with, by the order of rule 15. The text `5` does not fit `5` or `>=1`. `<>` is the opposite of `=`: it fits every value that `=` does not fit, of any kind, empty ones too, except errors.
26. With nothing after the operator, `=` fits empty cells and texts of no characters, `<>` fits all others, and the other four fit nothing. With something after it, an empty cell or a text of no characters fits only `<>`.
27. An error never fits. There are no wildcards: `*` and `?` are plain characters.
28. Days are texts, so `>=2027-04-01` also fits a word such as `open`, since letters come after digits.
29. In `SUMIF` the two ranges must have the same number of rows and of columns, or it gives `#VALUE!`. The cell at the same place in the second range is added when it is a number, and passed over when it is a text, true, false or empty.

### Errors in cells

| Error | When |
|---|---|
| `#DIV/0!` | Division by zero, `AVERAGE` of no numbers |
| `#VALUE!` | A value of the wrong kind, a result too large or too long, `SUMIF` ranges of two sizes |
| `#REF!` | The formula names a cell, range or sheet that was deleted |
| `#NAME?` | The formula uses a word that is no function, reference, `TRUE` or `FALSE` |
| `#CIRC!` | The formula refers to itself |

30. An error spreads: a formula that uses a value that is an error gives that error. An error is not used in four places: the `IF` argument that is not chosen, a range or reference in `COUNT`, a cell that `SUMIF` tests, and a cell that `SUMIF` would add but whose test did not fit. An argument of `COUNT` that is worked out (rule 19) and gives an error is passed over too. But `#REF!` standing alone as an argument of `COUNT` gives `#REF!`, so that a lost range shows.
31. When several could win: in an operator, the left side's error, then the right side's, then a wrong kind, then division by zero. In a function, the first one met, argument by argument from the left, and within a range row by row, each from the left. `SUMIF` looks first at its arguments in order, then at the sizes, then at the cells it adds.
32. A word is letters, digits and `_`, and does not start with a digit. A word before a `(` is a function. An unknown function gives `#NAME?` whatever its arguments are. An unknown word is a value that is `#NAME?` and spreads like any other. A word with no `(` is an address when it is one to three letters a to z and then a number with no zero in front; any other one that is not `TRUE` or `FALSE` is unknown. Unknown words and functions stay as written.
33. A formula refers to every cell that it names, alone or in a range, also in an `IF` argument that is not chosen and in the arguments of an unknown function. A formula that reaches itself this way, directly or through others, also across sheets, shows `#CIRC!`, whatever else it holds. A formula that only uses such a cell is not in the circle and follows rule 30.
34. `#REF!` can be written in a formula, as the app itself writes it. As a plain input, `#REF!` and the others are texts.

### Recalculation

35. Every change works out every formula of the workbook anew, on all its sheets, before the reply. What a cell shows depends only on what is written in the workbook now, never on the order of the changes.

### Inserting and deleting rows and columns

36. `Insert` with `5:7` puts in three empty rows that become rows 5 to 7; what was in row 5 moves to row 8. `Insert` with `C` puts in one empty column that becomes `C`. If something is written in a cell that would be pushed past the last row or column, it is refused with `TOO_BIG`.
37. Formulas on every sheet of the workbook follow, with or without `$`. A reference at or after the first new row moves with its cell. A range grows when rows go in after its first row and up to its last row. Rows put in at its first row move the whole range, and rows put in right after its last row leave it as it was.
38. `Delete` with `5:7` takes out those rows, and what was below moves up. A reference to a deleted cell becomes `#REF!`. A range loses the deleted part and keeps the rest; a range deleted whole becomes `#REF!`. The sheet's name before it goes too: `=SUM(Rates!B2:B4)` becomes `=SUM(#REF!)`. Putting rows in again does not bring the reference back.
39. An insert that would push a reference to an empty cell past the last row or column makes it `#REF!`, and a range is cut at the last row or column. Columns follow rules 36 to 39 in the same way.

### Sorting

40. `SortRows` takes a range and 1 to 5 sort columns, each inside the range and named once. Only the cells inside the range move, each row as a whole. The first sort column decides; ties go to the next; rows that tie on all of them keep their order, also when descending. Headings are sorted too if the range includes them.
41. Upwards the order is: numbers, texts, false, true, errors, empty. Numbers and texts go by rule 15, and all errors tie. Downwards it is the reverse, except that empty stays last. The values are those shown before the sort.
42. A formula that moves is changed as if copied: in each reference, on any sheet, a row without `$` moves by as many rows as the formula did, and a row with `$` stays. One that would leave the sheet becomes `#REF!`. Formulas that do not move, inside or outside the range, stay as they are and see whatever now stands in the cells they name.

### Reading and filtering

43. `ReadRows` gives the rows of `range`, or of the whole sheet with none, from the top. A row has the cells that have something written in them, from the left, only those inside the range. A row with none is left out. Each row carries the workbook's version, and all rows are from one moment.
44. There may be up to 10 filters, each a column and a criterion, and a row must fit all of them. A filter's column may lie outside the range. Filtering changes nothing and hides nothing.
45. `ListWorkbooks` gives the workbooks by number, each with its sheets in their order. `contains` keeps the workbooks whose name holds that text, ignoring capitals. `used` is the range from `A1` to the last row and the last column with something written in them, and is left out for an empty sheet.

### Writing

46. `WriteCells` takes 1 to 1000 cells, each named once. All are written as one change, or none. The order of the list does not matter. The reply gives the cells in the order of the list, with their values after recalculation.

### CSV

47. The `text` is 1 to 1000000 characters. The `separator` is `COMMA`, `SEMICOLON` or `TAB`, and with none given it is a comma. `at` is the cell for the first field, `A1` with none given. The reply gives the `range` that was written.
48. Lines end with a line feed, or a carriage return and a line feed. A line with nothing on it is skipped. A byte order mark at the start is dropped. A text with no field at all is refused with `BAD_CSV`.
49. A field that starts with `"` ends at the next single `"`. Inside it `""` stands for one `"`, and separators and line ends are kept. After its end only a separator or the line's end may come. A `"` inside a field that does not start with one is a plain character. An open quote, or anything else after a closing one, is refused with `BAD_CSV` and the line.
50. Every line has as many fields as the first, or the import is refused with `BAD_CSV` and the line.
51. A field is a number, true or false, or a text. A quoted field is read the same way as a plain one. An empty field empties its cell. A field that starts with `=` or `'` is a text as it stands, never a formula.
52. Numbers follow rule 5, with two differences. With `decimal_comma` the decimal mark is `,`. And the other mark may part the digits before it in threes: `1,234.50`, or `1.234,50` with `decimal_comma`. If it is used, it stands at every third digit: `1234,567.5` is a text. A `-` in front is fine.
53. The import writes over what is in the range and touches nothing outside it. It is one change.

### Workbooks and sheets

54. A name is 1 to 100 characters for a workbook and 1 to 50 for a sheet, with no space at either end and no control character. A sheet's name has none of `'` `!` `:` `[` `]` `/` `\` `?` `*`. No two workbooks, and no two sheets in a workbook, have the same name, ignoring capitals.
55. `CreateWorkbook` takes the names of its sheets in order; with none it gets one sheet, `Sheet1`. `AddSheet` puts the new sheet last.
56. `RenameSheet` changes the name in every formula that names the sheet. A sheet may be given its own name again, also with other capitals.
57. `DeleteSheet` turns every reference to the sheet into `#REF!`. A new sheet with the same name does not bring them back. The last sheet of a workbook can't be deleted.

### Changes made in between

58. A workbook has a `version`. It is 1 at first, and each change that is accepted adds 1, whoever made it and even if it wrote what was already there.
59. Every change to an existing workbook may carry `if_version`. If the workbook is at another version, the change is refused with `CHANGED`, and the message gives the version now. With none, or 0, the change is made whatever happened in between.

### Requests

60. Every change may carry a `request_id` of at most 64 characters. The same id with the same message gives back the first reply, word for word, and changes nothing. The same id with another message or another method is refused with `REQUEST_ID_USED`. The messages are the same when every field has the same value, as given. An id whose request was refused can be used again.
61. A refused request changes nothing.
62. When several things are wrong, the first in this order is named: the key, the `request_id`, the workbook or sheet that is not there, `if_version`, the other fields in the order of the message (a list from its start), a name that is taken or `LAST_SHEET`, `TOO_BIG`, `TOO_MUCH_WORK`.

## Errors

The gRPC status says the kind. The message starts with a code, then says what is wrong and what to give, as `NO_SHEET: there is no sheet 'sheet_99'; ListWorkbooks gives the ids`. If what was given makes it longer than 500 characters, only the first and the last 250 stay, with ` ... ` between them.

| Status | Codes |
|---|---|
| `INVALID_ARGUMENT` | `BAD_CELL`, `BAD_RANGE`, `BAD_TEXT`, `BAD_FORMULA`, `BAD_SORT`, `BAD_FILTER`, `BAD_CSV`, `BAD_NAME`, `BAD_REQUEST_ID` |
| `UNAUTHENTICATED` | `NOT_SIGNED_IN` |
| `NOT_FOUND` | `NO_WORKBOOK`, `NO_SHEET` |
| `ALREADY_EXISTS` | `NAME_TAKEN`, `REQUEST_ID_USED` |
| `ABORTED` | `CHANGED` |
| `FAILED_PRECONDITION` | `LAST_SHEET` |
| `RESOURCE_EXHAUSTED` | `TOO_BIG`, `TOO_MUCH_WORK` |
| `INTERNAL` | `NOT_SAVED`: the app's own file can't be written; nothing was changed |

| Code | When |
|---|---|
| `BAD_CELL` | A cell's name in `WriteCells` or `at`; no cell or too many cells; a cell named twice |
| `BAD_RANGE` | `range` of `ReadRows` and `SortRows`, `lines` of `Insert` and `Delete` |
| `BAD_TEXT` | A text or a formula longer than rule 2 allows, in `WriteCells` or a CSV field |
| `BAD_SORT`, `BAD_FILTER` | The number of sort columns or filters, or a column in one |
| `BAD_CSV` | The length of `text`, an unknown `separator`, or rules 48 to 50 |

In an import, the whole text is first read as CSV, then each field's length is checked. A CSV that does not fit below and right of `at` gives `TOO_BIG`, also when only empty fields lie outside.

## Sign-in

- Each call carries the key in the header `x-api-key`. There is one key, and it does not run out.
- A missing, wrong or revoked key gets `UNAUTHENTICATED`, whatever else is wrong with the call.
- `GET /spec.json` on the same port gives the file that installs the app. It needs no key.

## What can happen from outside

`POST /happen` on the test controls takes a `name` and its fields:

| Name | Fields | What it does |
|---|---|---|
| `edit` | `change`: an object with one method and its fields | Another person makes that change |
| `revoke_key` | | The key stops working |
| `restore_key` | | The key works again |

The method is one of `write_cells`, `insert`, `delete`, `sort_rows`, `import_csv`, `create_workbook`, `add_sheet`, `rename_sheet` and `delete_sheet`. The fields have the names of `proto/sheets.proto`, and `separator` is `COMMA`, `SEMICOLON` or `TAB`. There is no `request_id`. It obeys every rule above and gives the method's reply as JSON. For example:

```json
{"name": "edit", "change": {"write_cells": {"sheet_id": "sheet_1", "cells": [{"cell": "B3", "input": "12"}]}}}
{"name": "edit", "change": {"rename_sheet": {"sheet_id": "sheet_1", "name": "Costs"}}}
```

The six methods without a `name` field may also be written flat: `{"name": "edit", "change": "insert", "sheet_id": "sheet_1", "lines": "5"}`.

A refusal on the test controls is status 400 with `{"error": {"code": "...", "message": "..."}}`. One that is not from the table above has the code `MALFORMED`, such as a time that goes back.

## The test controls

- Nothing in this app falls due, so `PUT /time` only moves `now`. The same time again is fine.
- `GET /changes` has three kinds, in this order: `workbook` (`id`, `name`), `sheet` (`id`, `workbook_id`, `name`) and `cell`. They are ordered by number, and cells by sheet, row and column. A cell's id is `sheet_3!B7`; its record has `input`, which would write it again, and its value as `number`, `text`, `truth` or `error`. A cell whose value changed only through recalculation is listed too, with the same `input`. Versions are left out.
- `POST /reset` with no body always gives back the app's own starting data, also after other data was loaded. It forgets the request ids. It leaves the key as it is, revoked or not.

The data for `POST /reset` is `{"now", "workbooks": [{"name", "sheets": [{"name", "rows"}]}]}`. `now` is a UTC time such as `2027-03-22T08:00:00Z`. `rows` is a list of rows from row 1, each a list of inputs from column `A`: a text, a whole number, or null for an empty cell. Numbers are given in order: the first workbook is `book_1`, and the sheets are counted through all workbooks. Each workbook starts at version 1.

## What must always hold

The random tests check these after every action:

1. What every cell shows is the same as when everything in the workbook is written into a new one and worked out from nothing.
2. Every formula that reaches itself shows `#CIRC!`. Every other formula shows what it gives with the values that its cells show now.
3. Writing a cell's `input` into the same cell changes nothing but the version. The one exception is a formula that the app itself made longer than 1000 characters, for any of the causes in rule 2: that input is refused with `BAD_TEXT`.
4. Inserting rows or columns and deleting the same ones gives back the same data, unless rule 39 applied.
5. No sheet has a cell outside its limits, and no formula names a sheet or a cell that is not there.
6. A refused request left the data as it was.
7. `GET /changes` applied to the starting data gives the current data.
8. The same actions from the same start give the same data, and a restart changes nothing.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin.
- Six workbooks: expenses of 2027 and of 2026, the Team offsite budget, the launch of Compass 2.0, sales by customer and month with about 400 rows, and a household budget.
- Each has several sheets with formulas across them.
- Two mistakes of a kind that people make: in Expenses 2027 a `SUM` that misses the last row, and in Compass 2.0 launch a number kept as text, `1,200`.

## Left out

Charts, pivots, formatting, other functions, names for ranges, whole rows or columns in formulas, sums with days, undo, moving sheets, deleting workbooks, CSV export and references between workbooks.
