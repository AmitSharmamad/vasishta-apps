//! The sheets of one workbook and what each change does to them: rules 36 to 42 and 53 to 57.

use std::collections::BTreeMap;

use super::{
    expression::{column, sheet_name, Area, Expression, Kept, LAST, ROW},
    sums::{values, Spot},
    value::Value,
};

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Content {
    Value(Value),
    Formula(Expression),
}

/// Cells by row and column.
pub type Cells = BTreeMap<(u32, u32), Content>;

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Sheet {
    pub id: u32,
    pub name: String,
    pub cells: Cells,
}

#[derive(Clone, Debug)]
pub enum Act {
    /// Each cell's row, column and new content, `Empty` to empty it.
    Write(Vec<((u32, u32), Content)>),
    Insert {
        axis: usize,
        first: u32,
        last: u32,
    },
    Delete {
        axis: usize,
        first: u32,
        last: u32,
    },
    /// The first and last row and column, and the sort columns, true for descending.
    Sort {
        rows: (u32, u32),
        columns: (u32, u32),
        by: Vec<(u32, bool)>,
    },
    Rename(String),
    Drop,
    Add(String),
}

#[derive(Clone, Debug)]
pub struct Book {
    pub sheets: Vec<Sheet>,
    pub next: u32,
    pub version: i32,
}

type Outcome = Result<(), &'static str>;

impl Book {
    pub fn new(names: &[&str]) -> Self {
        let sheets = (1..).zip(names).map(|(id, name)| Sheet {
            id,
            name: (*name).into(),
            cells: BTreeMap::new(),
        });
        let sheets: Vec<Sheet> = sheets.collect();
        Self { next: u32::try_from(names.len()).unwrap() + 1, sheets, version: 1 }
    }

    pub fn name(&self, id: u32) -> String {
        self.sheets.iter().find(|one| one.id == id).expect("a sheet that is there").name.clone()
    }

    /// Every written cell by its id, as `App::all` gives them.
    pub fn all(&self) -> BTreeMap<String, String> {
        let values = values(&self.sheets);
        let mut all = BTreeMap::new();
        for sheet in &self.sheets {
            for ((row, side), content) in &sheet.cells {
                let formula = match content {
                    Content::Value(_) => String::new(),
                    Content::Formula(one) => format!("={}", self.kept(one)),
                };
                let value = &values[&(sheet.id, *row, *side)];
                let id = format!("sheet_{}!{}{row}", sheet.id, column(*side));
                all.insert(id, format!("{} {formula}", value.said()));
            }
        }
        all
    }

    pub fn kept(&self, formula: &Expression) -> String {
        formula.written(&|id| sheet_name(&self.name(id)), &mut Kept)
    }

    /// Makes the change, or says with which code it is refused and leaves all as it was.
    pub fn act(&mut self, sheet: u32, act: &Act) -> Outcome {
        let taken = |book: &Self, name: &str, but: u32| {
            let same = |one: &Sheet| one.name.to_lowercase() == name.to_lowercase();
            book.sheets.iter().any(|one| one.id != but && same(one))
        };
        let Some(at) = self.sheets.iter().position(|one| one.id == sheet) else {
            return Err("NO_SHEET");
        };
        match act {
            Act::Write(cells) => {
                for (place, content) in cells {
                    if *content == Content::Value(Value::Empty) {
                        self.sheets[at].cells.remove(place);
                    } else {
                        self.sheets[at].cells.insert(*place, content.clone());
                    }
                }
            }
            Act::Insert { axis, first, last } => {
                self.insert(at, *axis, *first, last - first + 1)?;
            }
            Act::Delete { axis, first, last } => self.delete(at, *axis, *first, *last),
            Act::Sort { rows, columns, by } => self.sort(at, *rows, *columns, by),
            Act::Rename(name) if taken(self, name, sheet) => return Err("NAME_TAKEN"),
            Act::Rename(name) => self.sheets[at].name.clone_from(name),
            Act::Drop if self.sheets.len() == 1 => return Err("LAST_SHEET"),
            Act::Drop => {
                self.sheets.remove(at);
                self.follow(sheet, &|_| None);
            }
            Act::Add(name) if taken(self, name, 0) => return Err("NAME_TAKEN"),
            Act::Add(_) if self.sheets.len() == 20 => return Err("TOO_BIG"),
            Act::Add(name) => {
                self.sheets.push(Sheet {
                    id: self.next,
                    name: name.clone(),
                    cells: BTreeMap::new(),
                });
                self.next += 1;
            }
        }
        self.version += 1;
        Ok(())
    }

    /// Changes every area that names this sheet, on all sheets.
    fn follow(&mut self, changed: u32, act: &dyn Fn(Area) -> Option<Area>) {
        for sheet in &mut self.sheets {
            let home = sheet.id;
            for content in sheet.cells.values_mut() {
                if let Content::Formula(formula) = content {
                    *formula = formula.changed(&|area| {
                        if area.sheet.unwrap_or(home) == changed {
                            act(area)
                        } else {
                            Some(area)
                        }
                    });
                }
            }
        }
    }

    fn insert(&mut self, at: usize, axis: usize, first: u32, count: u32) -> Outcome {
        let line = |place: (u32, u32)| if axis == ROW { place.0 } else { place.1 };
        let pushed =
            |place: &(u32, u32)| line(*place) >= first && line(*place) + count > LAST[axis];
        if self.sheets[at].cells.keys().any(pushed) {
            return Err("TOO_BIG");
        }
        let moved =
            std::mem::take(&mut self.sheets[at].cells).into_iter().map(|(place, content)| {
                let by = if line(place) >= first { count } else { 0 };
                (
                    if axis == ROW { (place.0 + by, place.1) } else { (place.0, place.1 + by) },
                    content,
                )
            });
        self.sheets[at].cells = moved.collect();
        self.follow(self.sheets[at].id, &|area| area.inserted(axis, first, count));
        Ok(())
    }

    fn delete(&mut self, at: usize, axis: usize, first: u32, last: u32) {
        let line = |place: (u32, u32)| if axis == ROW { place.0 } else { place.1 };
        let left = std::mem::take(&mut self.sheets[at].cells)
            .into_iter()
            .filter(|(place, _)| !(first..=last).contains(&line(*place)))
            .map(|(place, content)| {
                let by = if line(place) > last { last - first + 1 } else { 0 };
                (
                    if axis == ROW { (place.0 - by, place.1) } else { (place.0, place.1 - by) },
                    content,
                )
            });
        self.sheets[at].cells = left.collect();
        self.follow(self.sheets[at].id, &|area| area.deleted(axis, first, last));
    }

    fn sort(&mut self, at: usize, rows: (u32, u32), columns: (u32, u32), by: &[(u32, bool)]) {
        let id = self.sheets[at].id;
        let values = values(&self.sheets);
        let value = |row: u32, side: u32| -> Value {
            let spot: Spot = (id, row, side);
            values.get(&spot).cloned().unwrap_or(Value::Empty)
        };
        let mut order: Vec<u32> = (rows.0..=rows.1).collect();
        order.sort_by(|one, two| {
            let sides = by.iter().map(|(side, descending)| {
                let (one, two) = (value(*one, *side), value(*two, *side));
                let up = one.order(&two);
                let empty = one == Value::Empty || two == Value::Empty;
                if *descending && !empty {
                    up.reverse()
                } else {
                    up
                }
            });
            sides.fold(std::cmp::Ordering::Equal, std::cmp::Ordering::then)
        });
        let old = self.sheets[at].cells.clone();
        let inside = |place: (u32, u32)| {
            (rows.0..=rows.1).contains(&place.0) && (columns.0..=columns.1).contains(&place.1)
        };
        self.sheets[at].cells.retain(|place, _| !inside(*place));
        for (to, from) in (rows.0..).zip(order) {
            for (place, content) in old.range((from, columns.0)..=(from, columns.1)) {
                let content = match content {
                    Content::Formula(one) => {
                        Content::Formula(one.changed(&|area| area.copied(from, to)))
                    }
                    Content::Value(_) => content.clone(),
                };
                self.sheets[at].cells.insert((to, place.1), content);
            }
        }
    }
}
