//! The user's workbooks together: every operation, with its checks in the order the rules give.

use std::collections::BTreeSet;

use chrono::{DateTime, Utc};

use crate::{
    address::{column, letters, Lines, Place, Range, COLUMNS, ROWS},
    calculate::{calculate, WORK},
    changes::{
        CellInput, CellSeen, Change, Changed, Reply, RowSeen, SheetSeen, Shown, SortColumn,
        WorkbookSeen,
    },
    csv,
    errors::{refused, Code, Outcome, Refused},
    value::{small, Criterion, Value, TEXT_LIMIT},
    workbook::{Cell, Sheet, Shift, Workbook},
};

const WORKBOOKS: usize = 50;
const SHEETS: usize = 20;
const CELLS: usize = 50_000;
const CELLS_AT_ONCE: usize = 1000;
const FORMULA_LIMIT: usize = 1000;
const CSV_LIMIT: usize = 1_000_000;
const SORT_COLUMNS: usize = 5;
const FILTERS: usize = 10;
const WORKBOOK_NAME: usize = 100;
const SHEET_NAME: usize = 50;
/// What a formula needs for itself around a sheet's name, and a few more that files can't have.
const NOT_IN_SHEET_NAMES: [char; 9] = ['\'', '!', ':', '[', ']', '/', '\\', '?', '*'];

#[derive(Clone, Debug, PartialEq)]
pub struct Desk {
    pub now: DateTime<Utc>,
    pub workbooks: Vec<Workbook>,
    /// How many workbooks and sheets there ever were, so that no id is used twice.
    pub workbooks_made: u32,
    pub sheets_made: u32,
}

/// A row must fit the criterion in this column.
pub struct Filter {
    pub column: String,
    pub criterion: String,
}

impl Desk {
    pub fn new(now: DateTime<Utc>) -> Self {
        Self { now, workbooks: Vec::new(), workbooks_made: 0, sheets_made: 0 }
    }

    pub fn list(&self, contains: &str) -> Vec<WorkbookSeen> {
        let wanted: String = small(contains).collect();
        let named = |book: &&Workbook| small(&book.name).collect::<String>().contains(&wanted);
        self.workbooks.iter().filter(named).map(seen).collect()
    }

    pub fn rows(&self, sheet_id: &str, range: &str, filters: &[Filter]) -> Outcome<Vec<RowSeen>> {
        let (book, at) = self.find(sheet_id)?;
        let book = &self.workbooks[book];
        let sheet = &book.sheets[at];
        let range = if range.is_empty() { Range::WHOLE } else { read_range(range)? };
        if filters.len() > FILTERS {
            return Err(refused(Code::BadFilter, format!("give at most {FILTERS} filters")));
        }
        let mut wanted = Vec::new();
        for one in filters {
            let column = column(&one.column).ok_or_else(|| {
                refused(Code::BadFilter, format!("'{}' is not a column such as C", one.column))
            })?;
            wanted.push((column, Criterion::read(&one.criterion)));
        }
        let mut rows: Vec<RowSeen> = Vec::new();
        for (place, cell) in sheet.cells.range(range.first..=range.last) {
            if !range.has_column(place.column) {
                continue;
            }
            if rows.last().map_or(true, |last| last.row != place.row) {
                rows.push(RowSeen { row: place.row, cells: Vec::new(), version: book.version });
            }
            if let Some(last) = rows.last_mut() {
                last.cells.push(cell_seen(book, *place, cell));
            }
        }
        rows.retain(|one| {
            wanted.iter().all(|(column, criterion)| {
                criterion.fits(&sheet.value(Place { row: one.row, column: *column }))
            })
        });
        Ok(rows)
    }

    /// Makes the change, or refuses it; after a refusal the desk may be half changed, so the
    /// caller keeps the one from before.
    pub fn apply(&mut self, change: &Change) -> Outcome<Reply> {
        match change {
            Change::WriteCells { sheet_id, cells, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                write(book, at, cells).map(Reply::Changed)
            }
            Change::Insert { sheet_id, lines, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                let lines = read_lines(lines)?;
                if !book.has_room(at, lines) {
                    let message = format!(
                        "this would push written cells off the sheet, which has {ROWS} rows and \
                         {COLUMNS} columns"
                    );
                    return Err(refused(Code::TooBig, message));
                }
                book.shift(at, Shift::In(lines));
                done(book, lines.to_string())
            }
            Change::Delete { sheet_id, lines, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                let lines = read_lines(lines)?;
                book.shift(at, Shift::Out(lines));
                done(book, lines.to_string())
            }
            Change::SortRows { sheet_id, range, by, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                let range = read_range(range)?;
                let by = sort_columns(range, by)?;
                book.sheets[at].sort(range, &by);
                done(book, range.to_string())
            }
            Change::ImportCsv { sheet_id, at, separator, decimal_comma, text, if_version } => {
                let (book, sheet) = self.at_version(sheet_id, *if_version)?;
                let first = if at.is_empty() { Range::WHOLE.first } else { read_cell(at)? };
                let fields = fields(separator, text)?;
                import(book, sheet, first, &fields, *decimal_comma)
            }
            Change::CreateWorkbook { name, sheets } => self.create(name, sheets),
            Change::AddSheet { workbook_id, name, if_version } => {
                self.add(workbook_id, name, *if_version)
            }
            Change::RenameSheet { sheet_id, name, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                check_sheet_name(name)?;
                let id = book.sheets[at].id;
                if book.sheet_named(name).is_some_and(|other| other.id != id) {
                    return Err(sheet_name_taken(name));
                }
                book.sheets[at].name.clone_from(name);
                book.version += 1;
                Ok(Reply::Workbook(seen(book)))
            }
            Change::DeleteSheet { sheet_id, if_version } => {
                let (book, at) = self.at_version(sheet_id, *if_version)?;
                if book.sheets.len() == 1 {
                    let message = "a workbook keeps at least one sheet; add another one first";
                    return Err(refused(Code::LastSheet, message));
                }
                book.remove(at);
                changed(book)?;
                Ok(Reply::Workbook(seen(book)))
            }
        }
    }

    fn create(&mut self, name: &str, sheets: &[String]) -> Outcome<Reply> {
        check_name(name, WORKBOOK_NAME)?;
        for one in sheets {
            check_sheet_name(one)?;
        }
        if self.workbooks.iter().any(|book| small(&book.name).eq(small(name))) {
            let message = format!("there is already a workbook '{name}'; give another name");
            return Err(refused(Code::NameTaken, message));
        }
        let mut book = Workbook {
            id: self.workbooks_made + 1,
            name: name.into(),
            version: 1,
            sheets: Vec::new(),
        };
        let only = ["Sheet1".to_string()];
        let mut names = BTreeSet::new();
        for one in if sheets.is_empty() { &only } else { sheets } {
            if !names.insert(small(one).collect::<String>()) {
                return Err(sheet_name_taken(one));
            }
            self.sheets_made += 1;
            book.sheets.push(Sheet { id: self.sheets_made, name: one.clone(), cells: [].into() });
        }
        if self.workbooks.len() == WORKBOOKS {
            return Err(refused(Code::TooBig, format!("there are at most {WORKBOOKS} workbooks")));
        }
        check_sheet_count(&book)?;
        let reply = seen(&book);
        self.workbooks_made += 1;
        self.workbooks.push(book);
        Ok(Reply::Workbook(reply))
    }

    fn add(&mut self, workbook_id: &str, name: &str, if_version: i32) -> Outcome<Reply> {
        let found = self.workbooks.iter().position(|book| workbook_name(book.id) == workbook_id);
        let book = &mut self.workbooks[found.ok_or_else(|| {
            let message =
                format!("there is no workbook '{workbook_id}'; ListWorkbooks gives the ids");
            refused(Code::NoWorkbook, message)
        })?];
        check_version(book, if_version)?;
        check_sheet_name(name)?;
        if book.sheet_named(name).is_some() {
            return Err(sheet_name_taken(name));
        }
        self.sheets_made += 1;
        book.sheets.push(Sheet { id: self.sheets_made, name: name.into(), cells: [].into() });
        check_sheet_count(book)?;
        book.version += 1;
        Ok(Reply::Workbook(seen(book)))
    }

    /// The place of the sheet's workbook, and the sheet's place in it.
    fn find(&self, sheet_id: &str) -> Outcome<(usize, usize)> {
        let named = |sheet: &Sheet| sheet_name(sheet.id) == sheet_id;
        self.workbooks
            .iter()
            .enumerate()
            .find_map(|(at, book)| Some((at, book.sheets.iter().position(named)?)))
            .ok_or_else(|| {
                let message =
                    format!("there is no sheet '{sheet_id}'; ListWorkbooks gives the ids");
                refused(Code::NoSheet, message)
            })
    }

    fn at_version(&mut self, sheet_id: &str, if_version: i32) -> Outcome<(&mut Workbook, usize)> {
        let (book, at) = self.find(sheet_id)?;
        let book = &mut self.workbooks[book];
        check_version(book, if_version)?;
        Ok((book, at))
    }
}

pub fn workbook_name(id: u32) -> String {
    format!("book_{id}")
}

pub fn sheet_name(id: u32) -> String {
    format!("sheet_{id}")
}

fn check_version(book: &Workbook, if_version: i32) -> Outcome<()> {
    if if_version == 0 || if_version == book.version {
        return Ok(());
    }
    let message = format!(
        "the workbook is at version {} and not {if_version}; read it again before changing it",
        book.version
    );
    Err(refused(Code::Changed, message))
}

fn check_name(name: &str, most: usize) -> Outcome<()> {
    if name.is_empty() || name.chars().count() > most {
        return Err(refused(Code::BadName, format!("a name is 1 to {most} characters")));
    }
    if name.trim() != name || name.contains(char::is_control) {
        let message = "a name has no space at either end, no line end and no tab";
        return Err(refused(Code::BadName, message));
    }
    Ok(())
}

fn check_sheet_name(name: &str) -> Outcome<()> {
    check_name(name, SHEET_NAME)?;
    if name.contains(NOT_IN_SHEET_NAMES) {
        let signs = NOT_IN_SHEET_NAMES.map(String::from).join(" ");
        return Err(refused(Code::BadName, format!("a sheet's name has none of {signs}")));
    }
    Ok(())
}

fn sheet_name_taken(name: &str) -> Refused {
    let message = format!("the workbook already has a sheet '{name}'; give another name");
    refused(Code::NameTaken, message)
}

fn check_sheet_count(book: &Workbook) -> Outcome<()> {
    if book.sheets.len() > SHEETS {
        return Err(refused(Code::TooBig, format!("a workbook has at most {SHEETS} sheets")));
    }
    Ok(())
}

/// Refuses a place outside the sheet.
fn check_inside(place: Place) -> Outcome<()> {
    if Range::WHOLE.holds(place) {
        return Ok(());
    }
    let end = Range::WHOLE.last;
    Err(refused(Code::TooBig, format!("it does not fit on the sheet, which ends at {end}")))
}

/// Refuses a workbook with a cell outside its sheet, or with too many cells.
pub fn check_size(book: &Workbook) -> Outcome<()> {
    for used in book.sheets.iter().filter_map(Sheet::used) {
        check_inside(used.last)?;
    }
    if book.sheets.iter().map(|sheet| sheet.cells.len()).sum::<usize>() > CELLS {
        let message = format!("a workbook has at most {CELLS} written cells");
        return Err(refused(Code::TooBig, message));
    }
    Ok(())
}

fn check_text(text: &str, place: Place) -> Outcome<()> {
    if text.chars().count() > TEXT_LIMIT {
        let message = format!("the text for {place} is longer than {TEXT_LIMIT} characters");
        return Err(refused(Code::BadText, message));
    }
    Ok(())
}

fn read_cell(text: &str) -> Outcome<Place> {
    Place::read(text).ok_or_else(|| {
        let message = format!("'{text}' is not a cell from A1 to {}", Range::WHOLE.last);
        refused(Code::BadCell, message)
    })
}

fn read_range(text: &str) -> Outcome<Range> {
    Range::read(text).ok_or_else(|| {
        let message = format!("'{text}' is not a range such as A2:F40, inside {}", Range::WHOLE);
        refused(Code::BadRange, message)
    })
}

fn read_lines(text: &str) -> Outcome<Lines> {
    Lines::read(text).ok_or_else(|| {
        let message = format!(
            "'{text}' is neither rows such as 5:7, up to {ROWS}, nor columns such as C:D, up to {}",
            letters(COLUMNS)
        );
        refused(Code::BadRange, message)
    })
}

fn sort_columns(range: Range, by: &[SortColumn]) -> Outcome<Vec<(u32, bool)>> {
    if by.is_empty() || by.len() > SORT_COLUMNS {
        let message = format!("give 1 to {SORT_COLUMNS} columns in 'by'");
        return Err(refused(Code::BadSort, message));
    }
    let mut found: Vec<(u32, bool)> = Vec::new();
    for one in by {
        let name = &one.column;
        let column = column(name).filter(|at| range.has_column(*at)).ok_or_else(|| {
            refused(Code::BadSort, format!("'{name}' is not a column of {range}"))
        })?;
        if found.iter().any(|other| other.0 == column) {
            return Err(refused(Code::BadSort, format!("column {name} is named twice")));
        }
        found.push((column, one.descending));
    }
    Ok(found)
}

/// What an input means, for a cell of this workbook.
pub fn understood(book: &Workbook, place: Place, input: &str) -> Outcome<Cell> {
    if input.starts_with('=') && input.chars().count() > FORMULA_LIMIT {
        let message = format!("the formula for {place} is longer than {FORMULA_LIMIT} characters");
        return Err(refused(Code::BadText, message));
    }
    kept(book, place, input)
}

/// The same for an input that was kept, whose formula a sheet's new name may have made longer.
pub fn kept(book: &Workbook, place: Place, input: &str) -> Outcome<Cell> {
    if input.starts_with('=') {
        return match book.formula(input) {
            Ok(formula) => Ok(Cell { formula: Some(formula), value: Value::Empty }),
            Err(fault) => {
                let message = format!(
                    "the formula for {place} can't be read: {fault}. Put a ' in front to write a \
                     text that starts with ="
                );
                Err(refused(Code::BadFormula, message))
            }
        };
    }
    let value = match input.strip_prefix('\'') {
        Some(text) => Value::Text(text.into()),
        None => Value::plain(input),
    };
    if let Value::Text(text) = &value {
        check_text(text, place)?;
    }
    Ok(Cell { formula: None, value })
}

fn write(book: &mut Workbook, at: usize, cells: &[CellInput]) -> Outcome<Changed> {
    if cells.is_empty() || cells.len() > CELLS_AT_ONCE {
        return Err(refused(Code::BadCell, format!("give 1 to {CELLS_AT_ONCE} cells")));
    }
    let mut places = BTreeSet::new();
    for one in cells {
        let place = read_cell(&one.cell)?;
        if !places.insert(place) {
            return Err(refused(Code::BadCell, format!("{place} is named twice")));
        }
        let cell = understood(book, place, &one.input)?;
        book.sheets[at].put(place, cell);
    }
    check_size(book)?;
    changed(book)?;
    let written = cells.iter().filter_map(|one| Place::read(&one.cell));
    let shown = |place| {
        let cell = book.sheets[at].cells.get(&place).cloned().unwrap_or_default();
        cell_seen(book, place, &cell)
    };
    Ok(Changed { version: book.version, range: None, cells: written.map(shown).collect() })
}

fn fields(separator: &str, text: &str) -> Outcome<Vec<Vec<String>>> {
    let separator = match separator {
        "" | "COMMA" => ',',
        "SEMICOLON" => ';',
        "TAB" => '\t',
        _ => return Err(refused(Code::BadCsv, "'separator' is COMMA, SEMICOLON or TAB")),
    };
    if text.is_empty() || text.chars().count() > CSV_LIMIT {
        return Err(refused(Code::BadCsv, format!("'text' is 1 to {CSV_LIMIT} characters")));
    }
    csv::lines(text, separator).map_err(|fault| refused(Code::BadCsv, fault))
}

fn import(
    book: &mut Workbook,
    at: usize,
    first: Place,
    fields: &[Vec<String>],
    decimal_comma: bool,
) -> Outcome<Reply> {
    let mut last = first;
    for (row, line) in (first.row..).zip(fields) {
        for (column, field) in (first.column..).zip(line) {
            last = Place { row, column };
            check_text(field, last)?;
            let value = csv::meaning(field, decimal_comma);
            book.sheets[at].put(last, Cell { formula: None, value });
        }
    }
    check_inside(last)?;
    check_size(book)?;
    done(book, Range { first, last }.to_string())
}

/// Works out all formulas anew, unless that is too much work.
pub fn recalculate(book: &mut Workbook) -> Outcome<()> {
    if calculate(&mut book.sheets) {
        return Ok(());
    }
    let message = format!(
        "the formulas of the workbook would use more than {WORK} cells in all, each range counted \
         every time, and long texts more than once; use fewer or smaller ranges"
    );
    Err(refused(Code::TooMuchWork, message))
}

/// Every change to what is written ends here: all is worked out anew and the version goes up.
fn changed(book: &mut Workbook) -> Outcome<()> {
    recalculate(book)?;
    book.version += 1;
    Ok(())
}

fn done(book: &mut Workbook, range: String) -> Outcome<Reply> {
    changed(book)?;
    Ok(Reply::Changed(Changed { version: book.version, range: Some(range), cells: Vec::new() }))
}

fn cell_seen(book: &Workbook, place: Place, cell: &Cell) -> CellSeen {
    CellSeen {
        cell: place.to_string(),
        value: Shown::of(&cell.value),
        formula: cell.formula.as_ref().map(|formula| book.shown(formula)),
    }
}

fn seen(book: &Workbook) -> WorkbookSeen {
    let sheets = book.sheets.iter().map(|sheet| SheetSeen {
        id: sheet_name(sheet.id),
        name: sheet.name.clone(),
        used: sheet.used().map(|range| range.to_string()),
    });
    WorkbookSeen {
        id: workbook_name(book.id),
        name: book.name.clone(),
        version: book.version,
        sheets: sheets.collect(),
    }
}
