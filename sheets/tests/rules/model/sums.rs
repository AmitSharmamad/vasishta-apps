//! What each formula gives: rules 12 to 21 and 29 to 33.

use std::{
    cell::RefCell,
    collections::{BTreeMap, BTreeSet},
};

use super::{
    expression::{Area, Expression, COLUMN, ROW},
    sheet::{Content, Sheet},
    value::{fits, holds, number, rounded, Fault, Value, UNIT},
};

/// The id of a sheet, a row and a column.
pub type Spot = (u32, u32, u32);

type Outcome = Result<Value, Fault>;

struct Sums<'a> {
    sheets: &'a [Sheet],
    circles: BTreeSet<Spot>,
    done: RefCell<BTreeMap<Spot, Value>>,
}

/// The value of every written cell.
pub fn values(sheets: &[Sheet]) -> BTreeMap<Spot, Value> {
    let sums = Sums { sheets, circles: circles(sheets), done: RefCell::default() };
    let spots = sheets
        .iter()
        .flat_map(|sheet| sheet.cells.keys().map(|(row, column)| (sheet.id, *row, *column)));
    spots.map(|spot| (spot, sums.value(spot))).collect()
}

/// Every formula from which a walk along the references comes back to it.
fn circles(sheets: &[Sheet]) -> BTreeSet<Spot> {
    let mut named: BTreeMap<Spot, Vec<Spot>> = BTreeMap::new();
    let mut formulas = Vec::new();
    for sheet in sheets {
        for ((row, column), content) in &sheet.cells {
            if let Content::Formula(formula) = content {
                formulas.push(((sheet.id, *row, *column), formula));
            }
        }
    }
    for (spot, formula) in &formulas {
        let mut areas = Vec::new();
        formula.areas(&mut areas);
        let hit = |(id, row, column): Spot| {
            areas.iter().any(|area| area.sheet.unwrap_or(spot.0) == id && area.holds(row, column))
        };
        let found = formulas.iter().map(|one| one.0).filter(|one| hit(*one)).collect();
        named.insert(*spot, found);
    }
    let back = |start: &Spot| {
        let (mut seen, mut open) = (BTreeSet::new(), named[start].clone());
        while let Some(next) = open.pop() {
            if next == *start {
                return true;
            }
            if seen.insert(next) {
                open.extend(&named[&next]);
            }
        }
        false
    };
    named.keys().filter(|spot| back(spot)).copied().collect()
}

fn plain(value: Value) -> Outcome {
    match value {
        Value::Fault(fault) => Err(fault),
        other => Ok(other),
    }
}

/// What arithmetic takes a value as.
fn units(value: &Value) -> Result<i128, Fault> {
    match value {
        Value::Empty => Ok(0),
        Value::Number(units) => Ok(*units),
        _ => Err(Fault::Kind),
    }
}

impl Sums<'_> {
    fn sheet(&self, id: u32) -> &Sheet {
        self.sheets.iter().find(|one| one.id == id).expect("a sheet that is there")
    }

    fn value(&self, spot: Spot) -> Value {
        let formula = match self.sheet(spot.0).cells.get(&(spot.1, spot.2)) {
            None => return Value::Empty,
            Some(Content::Value(value)) => return value.clone(),
            Some(Content::Formula(formula)) => formula,
        };
        if self.circles.contains(&spot) {
            return Value::Fault(Fault::Circle);
        }
        if let Some(value) = self.done.borrow().get(&spot) {
            return value.clone();
        }
        let value = self.work(spot.0, formula).unwrap_or_else(Value::Fault);
        self.done.borrow_mut().insert(spot, value.clone());
        value
    }

    fn work(&self, home: u32, one: &Expression) -> Outcome {
        match one {
            Expression::Number(units) => Ok(Value::Number(*units)),
            Expression::Text(text) => Ok(Value::Text(text.clone())),
            Expression::Truth(truth) => Ok(Value::Truth(*truth)),
            Expression::Word(_) => Err(Fault::Name),
            Expression::Lost => Err(Fault::Lost),
            Expression::Area(area) => {
                let id = area.sheet.unwrap_or(home);
                plain(self.value((id, area.from[ROW].at, area.from[COLUMN].at)))
            }
            Expression::Group(one) => self.work(home, one),
            Expression::Minus(one) => Ok(Value::Number(-units(&self.work(home, one)?)?)),
            Expression::Pair(one, sign, two) => {
                let (one, two) = (self.work(home, one)?, self.work(home, two)?);
                pair(&one, sign, &two)
            }
            Expression::Call(name, given) => match name.as_str() {
                "IF" => self.choice(home, given),
                "SUMIF" => self.sum_if(home, given),
                "SUM" | "AVERAGE" | "COUNT" | "MIN" | "MAX" => self.gather(home, name, given),
                _ => Err(Fault::Name),
            },
        }
    }

    fn choice(&self, home: u32, given: &[Expression]) -> Outcome {
        let truth = match self.work(home, &given[0])? {
            Value::Truth(truth) => truth,
            other => units(&other)? != 0,
        };
        match given.get(if truth { 1 } else { 2 }) {
            Some(chosen) => self.work(home, chosen),
            None => Ok(Value::Truth(false)),
        }
    }

    /// The written cells of an area, row by row, with their places counted from its corner.
    fn cells(&self, home: u32, area: &Area) -> Vec<((u32, u32), Value)> {
        let sheet = self.sheet(area.sheet.unwrap_or(home));
        let rows = (area.from[ROW].at, 0)..=(area.to[ROW].at, u32::MAX);
        let inside = sheet.cells.range(rows).filter(|((row, column), _)| area.holds(*row, *column));
        inside
            .map(|((row, column), _)| {
                let place = (row - area.from[ROW].at, column - area.from[COLUMN].at);
                (place, self.value((sheet.id, *row, *column)))
            })
            .collect()
    }

    fn gather(&self, home: u32, name: &str, given: &[Expression]) -> Outcome {
        let mut found = Vec::new();
        for one in given {
            if let Expression::Area(area) = one {
                for (_, value) in self.cells(home, area) {
                    match value {
                        Value::Number(units) => found.push(units),
                        Value::Fault(fault) if name != "COUNT" => return Err(fault),
                        _ => {}
                    }
                }
                continue;
            }
            match self.work(home, one) {
                Ok(Value::Number(units)) => found.push(units),
                Ok(Value::Empty) => {}
                Err(fault) if name != "COUNT" || *one == Expression::Lost => return Err(fault),
                Ok(_) if name != "COUNT" => return Err(Fault::Kind),
                _ => {}
            }
        }
        let count = i128::try_from(found.len()).unwrap();
        let sum: i128 = found.iter().sum();
        plain(match name {
            "SUM" => number(sum),
            "AVERAGE" if count == 0 => Value::Fault(Fault::Division),
            "AVERAGE" => number(rounded(sum, count)),
            "COUNT" => number(count * UNIT),
            "MIN" => number(found.into_iter().min().unwrap_or(0)),
            _ => number(found.into_iter().max().unwrap_or(0)),
        })
    }

    fn sum_if(&self, home: u32, given: &[Expression]) -> Outcome {
        let area = |one: &Expression| match one {
            Expression::Area(area) => Ok(area.clone()),
            _ => Err(Fault::Lost),
        };
        let tested = area(&given[0])?;
        let criterion = self.work(home, &given[1])?;
        let added = given.get(2).map_or(Ok(tested.clone()), area)?;
        let size = |one: &Area, axis: usize| one.to[axis].at - one.from[axis].at;
        if size(&tested, ROW) != size(&added, ROW) || size(&tested, COLUMN) != size(&added, COLUMN)
        {
            return Err(Fault::Kind);
        }
        let tested: BTreeMap<(u32, u32), Value> = self.cells(home, &tested).into_iter().collect();
        let mut sum = 0;
        for (place, value) in self.cells(home, &added) {
            if fits(tested.get(&place).unwrap_or(&Value::Empty), &criterion) {
                match value {
                    Value::Number(units) => sum += units,
                    Value::Fault(fault) => return Err(fault),
                    _ => {}
                }
            }
        }
        plain(number(sum))
    }
}

/// An operator between two values that are no errors.
fn pair(one: &Value, sign: &str, two: &Value) -> Outcome {
    match sign {
        "&" => {
            let text = one.joined() + &two.joined();
            if text.chars().count() > 5000 {
                return Err(Fault::Kind);
            }
            Ok(Value::Text(text))
        }
        "+" | "-" | "*" | "/" => {
            let (one, two) = (units(one)?, units(two)?);
            plain(match sign {
                "+" => number(one + two),
                "-" => number(one - two),
                "*" => number(rounded(one * two, UNIT)),
                _ if two == 0 => Value::Fault(Fault::Division),
                _ => number(rounded(one * UNIT, two)),
            })
        }
        _ => Ok(Value::Truth(holds(sign, one.compared(two)))),
    }
}
