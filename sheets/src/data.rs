//! The workbooks as JSON: the starting data, the state as it is kept, and what has changed.

use std::collections::{BTreeMap, BTreeSet};

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value as Json};

use crate::{
    address::Place,
    changes::{Change, Shown},
    desk::{check_size, kept, recalculate, sheet_name, understood, workbook_name, Desk},
    errors::{refused, Code, Outcome},
    workbook::{Cell, Sheet, Workbook},
};

/// The starting data: each sheet row by row, as a person would type it.
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Data {
    now: String,
    workbooks: Vec<WorkbookData>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct WorkbookData {
    name: String,
    sheets: Vec<SheetData>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct SheetData {
    name: String,
    rows: Vec<Vec<Option<Input>>>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(untagged)]
enum Input {
    Whole(i64),
    Text(String),
}

impl Data {
    /// A desk filled through the rules, so data that breaks one is refused.
    pub fn desk(&self) -> Outcome<Desk> {
        let mut desk = Desk::new(moment(&self.now)?);
        for (given, at) in self.workbooks.iter().zip(0..) {
            let sheets = given.sheets.iter().map(|sheet| sheet.name.clone()).collect();
            desk.apply(&Change::CreateWorkbook { name: given.name.clone(), sheets })?;
            let book = &mut desk.workbooks[at];
            for (sheet, at) in given.sheets.iter().zip(0..) {
                for (place, input) in sheet.inputs() {
                    let cell = understood(book, place, &input)?;
                    book.sheets[at].put(place, cell);
                }
            }
            check_size(book)?;
            recalculate(book)?;
        }
        Ok(desk)
    }
}

impl SheetData {
    fn inputs(&self) -> impl Iterator<Item = (Place, String)> + '_ {
        (1..).zip(&self.rows).flat_map(|(row, cells)| {
            (1..).zip(cells).filter_map(move |(column, input)| {
                let input = match input.as_ref()? {
                    Input::Whole(number) => number.to_string(),
                    Input::Text(text) => text.clone(),
                };
                Some((Place { row, column }, input))
            })
        })
    }
}

/// The state as it is kept: only what is written, since the rest can be worked out.
#[derive(Deserialize, Serialize)]
pub struct Kept {
    now: String,
    workbooks_made: u32,
    sheets_made: u32,
    workbooks: Vec<KeptWorkbook>,
}

#[derive(Deserialize, Serialize)]
struct KeptWorkbook {
    id: u32,
    name: String,
    version: i32,
    sheets: Vec<KeptSheet>,
}

#[derive(Deserialize, Serialize)]
struct KeptSheet {
    id: u32,
    name: String,
    inputs: BTreeMap<String, String>,
}

impl Kept {
    pub fn of(desk: &Desk) -> Self {
        let sheet = |book: &Workbook, sheet: &Sheet| KeptSheet {
            id: sheet.id,
            name: sheet.name.clone(),
            inputs: sheet
                .cells
                .iter()
                .map(|(at, cell)| (at.to_string(), book.input(cell)))
                .collect(),
        };
        let workbooks = desk.workbooks.iter().map(|book| KeptWorkbook {
            id: book.id,
            name: book.name.clone(),
            version: book.version,
            sheets: book.sheets.iter().map(|one| sheet(book, one)).collect(),
        });
        Self {
            now: shown(desk.now),
            workbooks_made: desk.workbooks_made,
            sheets_made: desk.sheets_made,
            workbooks: workbooks.collect(),
        }
    }

    pub fn desk(self) -> Outcome<Desk> {
        let mut desk = Desk {
            now: moment(&self.now)?,
            workbooks: Vec::new(),
            workbooks_made: self.workbooks_made,
            sheets_made: self.sheets_made,
        };
        for given in self.workbooks {
            let empty = |sheet: &KeptSheet| Sheet {
                id: sheet.id,
                name: sheet.name.clone(),
                cells: BTreeMap::new(),
            };
            let mut book = Workbook {
                id: given.id,
                name: given.name,
                version: given.version,
                sheets: given.sheets.iter().map(empty).collect(),
            };
            for (sheet, at) in given.sheets.iter().zip(0..) {
                for (name, input) in &sheet.inputs {
                    let place = Place::read(name)
                        .ok_or_else(|| refused(Code::Malformed, format!("no cell {name}")))?;
                    let cell = kept(&book, place, input)?;
                    book.sheets[at].put(place, cell);
                }
            }
            recalculate(&mut book)?;
            desk.workbooks.push(book);
        }
        Ok(desk)
    }
}

pub fn moment(text: &str) -> Outcome<DateTime<Utc>> {
    text.parse().ok().filter(|time| shown(*time) == text).ok_or_else(|| {
        refused(Code::Malformed, format!("'{text}' is not a UTC time such as 2027-03-22T08:00:00Z"))
    })
}

pub fn shown(time: DateTime<Utc>) -> String {
    time.format("%Y-%m-%dT%H:%M:%SZ").to_string()
}

#[derive(Serialize)]
struct CellRecord {
    input: String,
    #[serde(flatten)]
    value: Option<Shown>,
}

/// What a record is, in the order the records are listed.
#[derive(Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Key {
    Workbook(u32),
    Sheet(u32),
    Cell(u32, Place),
}

impl Key {
    fn kind_and_id(self) -> (&'static str, String) {
        match self {
            Self::Workbook(id) => ("workbook", workbook_name(id)),
            Self::Sheet(id) => ("sheet", sheet_name(id)),
            Self::Cell(id, place) => ("cell", format!("{}!{place}", sheet_name(id))),
        }
    }
}

fn records(desk: &Desk) -> BTreeMap<Key, Json> {
    let mut found = BTreeMap::new();
    for book in &desk.workbooks {
        let id = workbook_name(book.id);
        for sheet in &book.sheets {
            let record = json!({"id": sheet_name(sheet.id), "workbook_id": id, "name": sheet.name});
            found.insert(Key::Sheet(sheet.id), record);
            found.extend(
                sheet
                    .cells
                    .iter()
                    .map(|(place, cell)| (Key::Cell(sheet.id, *place), cell_record(book, cell))),
            );
        }
        found.insert(Key::Workbook(book.id), json!({"id": id, "name": book.name}));
    }
    found
}

fn cell_record(book: &Workbook, cell: &Cell) -> Json {
    json!(CellRecord { input: book.input(cell), value: Shown::of(&cell.value) })
}

/// Every workbook, sheet and cell that differs, as it was and as it is.
pub fn differences(before: &Desk, after: &Desk) -> Vec<Json> {
    let (before, after) = (records(before), records(after));
    let keys: BTreeSet<&Key> = before.keys().chain(after.keys()).collect();
    keys.into_iter()
        .filter_map(|key| {
            let (was, is) = (before.get(key), after.get(key));
            let change = match (was, is) {
                _ if was == is => return None,
                (None, _) => "added",
                (_, None) => "deleted",
                _ => "changed",
            };
            let (kind, id) = key.kind_and_id();
            Some(json!({"kind": kind, "id": id, "change": change, "before": was, "after": is}))
        })
        .collect()
}
