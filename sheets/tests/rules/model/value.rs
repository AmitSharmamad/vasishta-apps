//! Values, their order, and criteria: rules 5, 7 to 10, 15 and 24 to 27.

use std::cmp::Ordering;

pub const UNIT: i128 = 100_000_000;
const TOO_LARGE: i128 = 100_000_000_000 * UNIT;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Fault {
    Division,
    Kind,
    Lost,
    Name,
    Circle,
}

/// Numbers are counted in hundred-millionths.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Value {
    Empty,
    Number(i128),
    Text(String),
    Truth(bool),
    Fault(Fault),
}

/// A number, unless it is too large.
pub fn number(units: i128) -> Value {
    if units.abs() < TOO_LARGE {
        Value::Number(units)
    } else {
        Value::Fault(Fault::Kind)
    }
}

/// A division where a half goes away from zero.
pub fn rounded(top: i128, bottom: i128) -> i128 {
    let (size, by) = (top.abs(), bottom.abs());
    let up = i128::from(size % by * 2 >= by);
    (size / by + up) * top.signum() * bottom.signum()
}

pub fn digits(units: i128) -> String {
    let sign = if units < 0 { "-" } else { "" };
    let (whole, part) = (units.abs() / UNIT, units.abs() % UNIT);
    let shown = format!("{sign}{whole}.{part:08}");
    shown.trim_end_matches('0').trim_end_matches('.').into()
}

fn small(text: &str) -> Vec<char> {
    text.chars().flat_map(char::to_lowercase).collect()
}

impl Value {
    /// As `&` joins it; errors never get here.
    pub fn joined(&self) -> String {
        match self {
            Self::Empty | Self::Fault(_) => String::new(),
            Self::Number(units) => digits(*units),
            Self::Text(text) => text.clone(),
            Self::Truth(truth) => truth.to_string().to_uppercase(),
        }
    }

    /// As `calls::said` says it.
    pub fn said(&self) -> String {
        match self {
            Self::Text(text) => format!("'{text}"),
            Self::Fault(Fault::Division) => "#DIV/0!".into(),
            Self::Fault(Fault::Kind) => "#VALUE!".into(),
            Self::Fault(Fault::Lost) => "#REF!".into(),
            Self::Fault(Fault::Name) => "#NAME?".into(),
            Self::Fault(Fault::Circle) => "#CIRC!".into(),
            other => other.joined(),
        }
    }

    fn rank(&self) -> u8 {
        match self {
            Self::Number(_) => 0,
            Self::Text(_) => 1,
            Self::Truth(_) => 2,
            Self::Fault(_) => 3,
            Self::Empty => 4,
        }
    }

    /// The order of rule 15 where both are of one kind, and of kinds otherwise.
    pub fn order(&self, other: &Self) -> Ordering {
        match (self, other) {
            (Self::Number(one), Self::Number(two)) => one.cmp(two),
            (Self::Text(one), Self::Text(two)) => small(one).cmp(&small(two)),
            (Self::Truth(one), Self::Truth(two)) => one.cmp(two),
            _ => self.rank().cmp(&other.rank()),
        }
    }

    /// What empty acts as beside another value in a comparison.
    fn beside(&self, other: &Self) -> Self {
        match (self, other) {
            (Self::Empty, Self::Number(_)) => Self::Number(0),
            (Self::Empty, Self::Text(_)) => Self::Text(String::new()),
            (Self::Empty, Self::Truth(_)) => Self::Truth(false),
            _ => self.clone(),
        }
    }

    pub fn compared(&self, other: &Self) -> Ordering {
        self.beside(other).order(&other.beside(self))
    }
}

pub fn holds(sign: &str, order: Ordering) -> bool {
    match sign {
        "=" => order.is_eq(),
        "<>" => order.is_ne(),
        "<" => order.is_lt(),
        "<=" => order.is_le(),
        ">" => order.is_gt(),
        _ => order.is_ge(),
    }
}

/// A plain input that is no formula, has no `'` and is not empty, as rules 4 and 5 read it.
pub fn read(text: &str) -> Value {
    match text.to_lowercase().as_str() {
        "true" => return Value::Truth(true),
        "false" => return Value::Truth(false),
        _ => {}
    }
    let size = text.strip_prefix('-').unwrap_or(text);
    let (whole, part) = size.split_once('.').unwrap_or((size, "0"));
    let digits_only = |one: &str| !one.is_empty() && one.bytes().all(|byte| byte.is_ascii_digit());
    let zero_in_front = whole.len() > 1 && whole.starts_with('0');
    if !digits_only(whole)
        || !digits_only(part)
        || zero_in_front
        || whole.len() > 11
        || part.len() > 8
    {
        return Value::Text(text.into());
    }
    let units =
        whole.parse::<i128>().unwrap() * UNIT + format!("{part:0<8}").parse::<i128>().unwrap();
    Value::Number(if text.starts_with('-') { -units } else { units })
}

/// Whether a value fits a criterion that is no error.
pub fn fits(value: &Value, criterion: &Value) -> bool {
    let (sign, wanted) = match criterion {
        Value::Empty => ("=", Value::Text(String::new())),
        Value::Text(text) => {
            let signs = ["<>", "<=", ">=", "=", "<", ">"];
            let sign = signs.into_iter().find(|sign| text.starts_with(sign));
            let wanted =
                sign.map_or(text.as_str(), |sign| text[sign.len()..].trim_start_matches(' '));
            (sign.unwrap_or("="), read(wanted))
        }
        other => ("=", other.clone()),
    };
    let nothing = |one: &Value| *one == Value::Empty || *one == Value::Text(String::new());
    if matches!(value, Value::Fault(_)) {
        return false;
    }
    if nothing(&wanted) {
        return match sign {
            "=" => nothing(value),
            "<>" => !nothing(value),
            _ => false,
        };
    }
    if nothing(value) || value.rank() != wanted.rank() {
        return sign == "<>";
    }
    holds(sign, value.order(&wanted))
}
