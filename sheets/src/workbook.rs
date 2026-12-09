//! One workbook: its sheets and cells, and what writing, inserting, deleting and sorting do to them.

use std::{cmp::Ordering, collections::BTreeMap};

use crate::{
    address::{Axis, Lines, Place, Range, ROWS},
    formula::{in_order, Area, Formula, Line},
    value::{small, Value},
};

/// For a formula, `value` is what it was last worked out to; for anything else, what was written.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Cell {
    pub formula: Option<Formula>,
    pub value: Value,
}

#[derive(Clone, Debug, PartialEq)]
pub struct Sheet {
    pub id: u32,
    pub name: String,
    pub cells: BTreeMap<Place, Cell>,
}

#[derive(Clone, Debug, PartialEq)]
pub struct Workbook {
    pub id: u32,
    pub name: String,
    pub version: i32,
    pub sheets: Vec<Sheet>,
}

/// Rows or columns put in or taken out.
#[derive(Clone, Copy)]
pub enum Shift {
    In(Lines),
    Out(Lines),
}

impl Shift {
    fn axis(self) -> Axis {
        match self {
            Self::In(lines) | Self::Out(lines) => lines.axis,
        }
    }

    /// Where a stretch from `first` to `last` lies afterwards; none if nothing is left of it.
    fn moved(self, first: u32, last: u32) -> Option<(u32, u32)> {
        let (first, last) = match self {
            Self::In(lines) => {
                let after = |at| if at >= lines.first { at + lines.count() } else { at };
                (after(first), after(last).min(lines.axis.limit()))
            }
            Self::Out(lines) => {
                let start =
                    if first > lines.last { first - lines.count() } else { first.min(lines.first) };
                let end = if last > lines.last {
                    last - lines.count()
                } else {
                    last.min(lines.first - 1)
                };
                (start, end)
            }
        };
        (first <= last).then_some((first, last))
    }

    fn area(self, mut area: Area) -> Option<Area> {
        let ends = match self.axis() {
            Axis::Rows => &mut area.rows,
            Axis::Columns => &mut area.columns,
        };
        (ends[0].at, ends[1].at) = self.moved(ends[0].at, ends[1].at)?;
        Some(area)
    }
}

impl Sheet {
    pub fn value(&self, place: Place) -> Value {
        self.cells.get(&place).map(|cell| cell.value.clone()).unwrap_or_default()
    }

    /// From A1 to the last row and the last column with something written in them.
    pub fn used(&self) -> Option<Range> {
        let row = self.cells.keys().map(|place| place.row).max()?;
        let column = self.cells.keys().map(|place| place.column).max()?;
        Some(Range { first: Range::WHOLE.first, last: Place { row, column } })
    }

    /// An empty cell is not kept.
    pub fn put(&mut self, place: Place, cell: Cell) {
        if cell == Cell::default() {
            self.cells.remove(&place);
        } else {
            self.cells.insert(place, cell);
        }
    }

    /// Sorts whole rows of the range by the columns given, each with whether it goes downwards.
    pub fn sort(&mut self, range: Range, by: &[(u32, bool)]) {
        let mut rows: Vec<(u32, Vec<Value>)> = (range.first.row..=range.last.row)
            .map(|row| {
                (row, by.iter().map(|one| self.value(Place { row, column: one.0 })).collect())
            })
            .collect();
        rows.sort_by(|(_, one), (_, two)| {
            let pairs = one.iter().zip(two).zip(by);
            pairs
                .map(|((one, two), (_, down))| sorted(one, two, *down))
                .fold(Ordering::Equal, Ordering::then)
        });
        let targets: BTreeMap<u32, u32> =
            rows.iter().map(|(row, _)| *row).zip(range.first.row..).collect();
        let cells = std::mem::take(&mut self.cells);
        for (mut place, mut cell) in cells {
            if range.holds(place) {
                let (from, to) = (place.row, targets[&place.row]);
                place.row = to;
                if let Some(formula) = &mut cell.formula {
                    formula.refer(&|area| copied(area, from, to));
                }
            }
            self.cells.insert(place, cell);
        }
    }
}

/// Empty stays last whichever way the sort goes.
fn sorted(one: &Value, two: &Value, down: bool) -> Ordering {
    let order = one.order(two);
    if down && *one != Value::Empty && *two != Value::Empty {
        order.reverse()
    } else {
        order
    }
}

/// The reference after its formula moved from one row to another: rows without `$` move with it.
fn copied(mut area: Area, from: u32, to: u32) -> Option<Area> {
    let follow = |line: Line| {
        let at = if line.fixed { line.at } else { (line.at + to).checked_sub(from)? };
        (1..=ROWS).contains(&at).then_some(Line { at, ..line })
    };
    let [first, last] = &mut area.rows;
    (*first, *last) = (follow(*first)?, follow(*last)?);
    in_order(first, last);
    Some(area)
}

impl Workbook {
    pub fn sheet_named(&self, name: &str) -> Option<&Sheet> {
        self.sheets.iter().find(|sheet| small(&sheet.name).eq(small(name)))
    }

    pub fn formula(&self, text: &str) -> Result<Formula, String> {
        Formula::read(text, &|name| self.sheet_named(name).map(|sheet| sheet.id))
    }

    pub fn shown(&self, formula: &Formula) -> String {
        formula.shown(&|id| {
            self.sheets
                .iter()
                .find(|sheet| sheet.id == id)
                .map(|sheet| sheet.name.clone())
                .unwrap_or_default()
        })
    }

    /// The input that would write the cell again.
    pub fn input(&self, cell: &Cell) -> String {
        cell.formula.as_ref().map_or_else(|| cell.value.input(), |formula| self.shown(formula))
    }

    /// Whether the rows or columns can go in without pushing a written cell off the sheet.
    pub fn has_room(&self, at: usize, lines: Lines) -> bool {
        self.sheets[at].cells.keys().all(|place| {
            let mut place = *place;
            let line = *lines.axis.of(&mut place);
            line < lines.first || line + lines.count() <= lines.axis.limit()
        })
    }

    /// Moves the sheet's cells, and every reference to them on all sheets.
    pub fn shift(&mut self, at: usize, shift: Shift) {
        let cells = std::mem::take(&mut self.sheets[at].cells);
        self.sheets[at].cells = cells
            .into_iter()
            .filter_map(|(mut place, cell)| {
                let line = shift.axis().of(&mut place);
                *line = shift.moved(*line, *line)?.0;
                Some((place, cell))
            })
            .collect();
        let id = self.sheets[at].id;
        self.refer(&|own, area| {
            if area.sheet.unwrap_or(own) == id {
                shift.area(area)
            } else {
                Some(area)
            }
        });
    }

    /// Takes the sheet out; references to it are lost.
    pub fn remove(&mut self, at: usize) {
        let id = self.sheets.remove(at).id;
        self.refer(&|_, area| (area.sheet != Some(id)).then_some(area));
    }

    /// Changes every reference of every formula, given the id of the formula's own sheet.
    fn refer(&mut self, change: &dyn Fn(u32, Area) -> Option<Area>) {
        for sheet in &mut self.sheets {
            for formula in sheet.cells.values_mut().filter_map(|cell| cell.formula.as_mut()) {
                formula.refer(&|area| change(sheet.id, area));
            }
        }
    }
}
