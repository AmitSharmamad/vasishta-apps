//! Works out every formula of a workbook from nothing, each after the cells it names.

use std::{cell::Cell, collections::BTreeMap};

use crate::{
    address::{Place, Range},
    formula::{Area, Formula, Function, Operator},
    number::Number,
    value::{Criterion, Fault, Value, TEXT_LIMIT},
    workbook::Sheet,
};

static EMPTY: Value = Value::Empty;

/// The most work that the formulas of a workbook may take, so that no change takes long.
pub const WORK: usize = 10_000_000;
/// Every so many characters of a text count as much as one more cell.
const CHARACTERS: usize = 20;

/// Gives every formula its value, or says no once they take too much work.
/// What the formulas showed before plays no part.
pub fn calculate(sheets: &mut [Sheet]) -> bool {
    let spent = Cell::new(named(sheets));
    if spent.get() > WORK {
        return false;
    }
    let spots: Vec<(usize, Place)> = (0..sheets.len())
        .flat_map(|at| {
            let formulas = sheets[at].cells.iter().filter(|(_, cell)| cell.formula.is_some());
            formulas.map(move |(place, _)| (at, *place)).collect::<Vec<_>>()
        })
        .collect();
    let needs = needed(sheets, &spots);
    for group in groups(&needs) {
        let circle = group.len() > 1 || needs[group[0]].contains(&group[0]);
        for one in group {
            let (at, place) = spots[one];
            let value = if circle {
                Value::Fault(Fault::Circle)
            } else {
                Scope { sheets, own: at, spent: &spent }.formula_at(place)
            };
            if spent.get() > WORK {
                return false;
            }
            if let Some(cell) = sheets[at].cells.get_mut(&place) {
                cell.value = value;
            }
        }
    }
    true
}

/// What the formula at a place gives with the values that the cells show now.
pub fn worked_out(sheets: &[Sheet], at: usize, place: Place) -> Value {
    Scope { sheets, own: at, spent: &Cell::new(0) }.formula_at(place)
}

/// How many cells all formulas name, each range counted whole and each time it is named.
fn named(sheets: &[Sheet]) -> usize {
    let cells = sheets.iter().flat_map(|sheet| sheet.cells.values());
    let areas = cells.filter_map(|cell| cell.formula.as_ref()).flat_map(Formula::areas);
    areas.map(|area| area.range().cells()).sum()
}

/// The sheet's place in the workbook, for a formula on the sheet at `own`.
fn sheet_of(sheets: &[Sheet], own: usize, area: &Area) -> usize {
    let named = |id| sheets.iter().position(|sheet| sheet.id == id);
    area.sheet.and_then(named).unwrap_or(own)
}

/// What a range holds, row by row. Each row is looked up alone, so that the time goes by the
/// range's own size and not by what stands beside it.
fn inside<T>(cells: &BTreeMap<Place, T>, range: Range) -> impl Iterator<Item = (&Place, &T)> {
    (range.first.row..=range.last.row).flat_map(move |row| {
        cells.range(
            Place { row, column: range.first.column }..=Place { row, column: range.last.column },
        )
    })
}

/// For each formula, the formulas among the cells it names.
fn needed(sheets: &[Sheet], spots: &[(usize, Place)]) -> Vec<Vec<usize>> {
    let mut numbers = vec![BTreeMap::new(); sheets.len()];
    for (number, (at, place)) in spots.iter().enumerate() {
        numbers[*at].insert(*place, number);
    }
    spots
        .iter()
        .map(|(at, place)| {
            let formula = sheets[*at].cells[place].formula.as_ref();
            let areas = formula.map(Formula::areas).unwrap_or_default();
            areas
                .iter()
                .flat_map(|area| inside(&numbers[sheet_of(sheets, *at, area)], area.range()))
                .map(|(_, number)| *number)
                .collect()
        })
        .collect()
}

/// The formulas in groups, each after the groups it needs. Formulas that reach each other are one
/// group (Tarjan's method, with a list in place of recursion, since a chain can be long).
fn groups(needs: &[Vec<usize>]) -> Vec<Vec<usize>> {
    const DONE: usize = usize::MAX;
    let mut found = Vec::new();
    // For each formula, the order it was met in, and the earliest open one it reaches; 0 is unmet.
    let mut met = vec![0; needs.len()];
    let mut reaches = vec![0; needs.len()];
    let mut count = 0;
    let mut open = Vec::new();
    for start in 0..needs.len() {
        if met[start] != 0 {
            continue;
        }
        let mut path = vec![(start, 0)];
        while let Some((one, next)) = path.pop() {
            if next == 0 {
                count += 1;
                met[one] = count;
                reaches[one] = count;
                open.push(one);
            }
            if let Some(&need) = needs[one].get(next) {
                path.push((one, next + 1));
                if met[need] == 0 {
                    path.push((need, 0));
                } else if met[need] != DONE {
                    reaches[one] = reaches[one].min(met[need]);
                }
                continue;
            }
            if let Some((before, _)) = path.last() {
                reaches[*before] = reaches[*before].min(reaches[one]);
            }
            if reaches[one] == met[one] {
                let from = open.iter().rposition(|other| *other == one).unwrap_or(0);
                let group = open.split_off(from);
                for member in &group {
                    met[*member] = DONE;
                }
                found.push(group);
            }
        }
    }
    found
}

/// Where a formula is worked out: the workbook's sheets, and which one the formula is on.
#[derive(Clone, Copy)]
struct Scope<'a> {
    sheets: &'a [Sheet],
    own: usize,
    /// The work so far.
    spent: &'a Cell<usize>,
}

impl<'a> Scope<'a> {
    fn sheet(self, area: &Area) -> usize {
        sheet_of(self.sheets, self.own, area)
    }

    fn formula_at(self, place: Place) -> Value {
        let cell = self.sheets[self.own].cells.get(&place);
        let formula = cell.and_then(|cell| cell.formula.as_ref());
        formula.map_or(Value::Empty, |one| self.value(one).unwrap_or_else(Value::Fault))
    }

    /// Counts the work of handling a value: nothing but for a long text.
    fn handle(self, value: &Value) {
        if let Value::Text(text) = value {
            self.spent.set(self.spent.get() + text.chars().count() / CHARACTERS);
        }
    }

    fn at(self, sheet: usize, place: Place) -> &'a Value {
        self.sheets[sheet].cells.get(&place).map_or(&EMPTY, |cell| &cell.value)
    }

    /// The written cells of an area, row by row.
    fn written(self, area: &Area) -> impl Iterator<Item = (Place, &'a Value)> {
        let cells = &self.sheets[self.sheet(area)].cells;
        inside(cells, area.range()).map(|(place, cell)| (*place, &cell.value))
    }

    fn value(self, formula: &Formula) -> Result<Value, Fault> {
        if self.spent.get() > WORK {
            return Err(Fault::Value); // Never seen, since the change is then refused.
        }
        match formula {
            Formula::Number(number) => Ok(Value::Number(*number)),
            Formula::Text(text) => Ok(Value::Text(text.clone())),
            Formula::Truth(truth) => Ok(Value::Truth(*truth)),
            Formula::Area(area) => match self.at(self.sheet(area), area.range().first) {
                Value::Fault(fault) => Err(*fault),
                value => {
                    self.handle(value);
                    Ok(value.clone())
                }
            },
            Formula::Lost => Err(Fault::Reference),
            Formula::UnknownWord(_) | Formula::UnknownCall(..) => Err(Fault::Name),
            Formula::Bracket(inner) => self.value(inner),
            Formula::Negative(inner) => Ok(Value::Number(number(&self.value(inner)?)?.negative())),
            Formula::Pair(operator, sides) => {
                let (left, right) = (self.value(&sides[0])?, self.value(&sides[1])?);
                let result = paired(*operator, &left, &right)?;
                self.handle(&result);
                Ok(result)
            }
            Formula::Call(Function::If, parts) => self.chosen(parts),
            Formula::Call(Function::SumIf, parts) => self.sum_if(parts),
            Formula::Call(Function::Count, parts) => self.count(parts),
            Formula::Call(function, parts) => {
                let numbers = self.numbers(parts)?;
                let result = match function {
                    Function::Average if numbers.is_empty() => return Err(Fault::DividedByZero),
                    Function::Average => Number::average(&numbers),
                    Function::Min => Some(numbers.into_iter().min().unwrap_or_default()),
                    Function::Max => Some(numbers.into_iter().max().unwrap_or_default()),
                    _ => Number::sum(&numbers),
                };
                result.map(Value::Number).ok_or(Fault::Value)
            }
        }
    }

    fn numbers(self, parts: &[Formula]) -> Result<Vec<Number>, Fault> {
        let mut found = Vec::new();
        for part in parts {
            if let Formula::Area(area) = part {
                for (_, value) in self.written(area) {
                    match value {
                        Value::Number(number) => found.push(*number),
                        Value::Fault(fault) => return Err(*fault),
                        _ => {}
                    }
                }
            } else {
                match self.value(part)? {
                    Value::Number(number) => found.push(number),
                    Value::Empty => {}
                    _ => return Err(Fault::Value),
                }
            }
        }
        Ok(found)
    }

    fn count(self, parts: &[Formula]) -> Result<Value, Fault> {
        let is_number = |value: &Value| matches!(value, Value::Number(_));
        let mut count = 0;
        for part in parts {
            count += match part {
                Formula::Lost => return Err(Fault::Reference),
                Formula::Area(area) => {
                    self.written(area).map(|(_, value)| u32::from(is_number(value))).sum()
                }
                other => u32::from(self.value(other).is_ok_and(|value| is_number(&value))),
            };
        }
        Ok(Value::Number(count.into()))
    }

    fn chosen(self, parts: &[Formula]) -> Result<Value, Fault> {
        let holds = match self.value(&parts[0])? {
            Value::Truth(truth) => truth,
            Value::Number(number) => !number.is_zero(),
            Value::Empty => false,
            Value::Text(_) | Value::Fault(_) => return Err(Fault::Value),
        };
        let part = if holds { parts.get(1) } else { parts.get(2) };
        part.map_or(Ok(Value::Truth(false)), |part| self.value(part))
    }

    fn sum_if(self, parts: &[Formula]) -> Result<Value, Fault> {
        let Formula::Area(tested) = &parts[0] else { return Err(Fault::Reference) };
        let criterion = Criterion::of(self.value(&parts[1])?);
        let Formula::Area(added) = parts.get(2).unwrap_or(&parts[0]) else {
            return Err(Fault::Reference);
        };
        let (from, to) = (tested.range(), added.range());
        if from.size() != to.size() {
            return Err(Fault::Value);
        }
        let sheet = self.sheet(tested);
        let mut numbers = Vec::new();
        for (place, value) in self.written(added) {
            let beside = from.first.after(place.row - to.first.row, place.column - to.first.column);
            let test = self.at(sheet, beside);
            self.handle(test);
            if criterion.fits(test) {
                match value {
                    Value::Number(number) => numbers.push(*number),
                    Value::Fault(fault) => return Err(*fault),
                    _ => {}
                }
            }
        }
        Number::sum(&numbers).map(Value::Number).ok_or(Fault::Value)
    }
}

/// A value as arithmetic takes it.
fn number(value: &Value) -> Result<Number, Fault> {
    match value {
        Value::Number(number) => Ok(*number),
        Value::Empty => Ok(Number::ZERO),
        _ => Err(Fault::Value),
    }
}

fn paired(operator: Operator, left: &Value, right: &Value) -> Result<Value, Fault> {
    let act = match operator {
        Operator::Compare(comparison) => {
            return Ok(Value::Truth(comparison.holds(left.compared(right))));
        }
        Operator::Join => {
            let text = format!("{left}{right}");
            let fits = text.chars().count() <= TEXT_LIMIT;
            return if fits { Ok(Value::Text(text)) } else { Err(Fault::Value) };
        }
        Operator::Plus => Number::plus,
        Operator::Minus => Number::minus,
        Operator::Times => Number::times,
        Operator::Over => Number::over,
    };
    let (left, right) = (number(left)?, number(right)?);
    if operator == Operator::Over && right.is_zero() {
        return Err(Fault::DividedByZero);
    }
    act(left, right).map(Value::Number).ok_or(Fault::Value)
}
