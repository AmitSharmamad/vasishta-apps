//! What a cell can show, how plain inputs are understood, and how values compare.

use std::{cmp::Ordering, fmt};

use crate::number::Number;

pub const TEXT_LIMIT: usize = 5000;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Fault {
    DividedByZero,
    Value,
    Reference,
    Name,
    Circle,
}

impl fmt::Display for Fault {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        to.write_str(match self {
            Self::DividedByZero => "#DIV/0!",
            Self::Value => "#VALUE!",
            Self::Reference => "#REF!",
            Self::Name => "#NAME?",
            Self::Circle => "#CIRC!",
        })
    }
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub enum Value {
    #[default]
    Empty,
    Number(Number),
    Text(String),
    Truth(bool),
    Fault(Fault),
}

impl Value {
    /// A plain input with nothing special about its first character.
    pub fn plain(text: &str) -> Self {
        if text.is_empty() {
            Self::Empty
        } else if let Some(number) = Number::written(text) {
            Self::Number(number)
        } else {
            Self::truth_or_text(text)
        }
    }

    pub fn truth_or_text(text: &str) -> Self {
        if text.eq_ignore_ascii_case("true") {
            Self::Truth(true)
        } else if text.eq_ignore_ascii_case("false") {
            Self::Truth(false)
        } else {
            Self::Text(text.to_string())
        }
    }

    /// The input that would write this value; only a text can need its apostrophe.
    pub fn input(&self) -> String {
        match self {
            Self::Text(text) if text.starts_with(['=', '\'']) || Self::plain(text) != *self => {
                format!("'{text}")
            }
            _ => self.to_string(),
        }
    }

    /// Empty, or a text of no characters: the two are the same to a criterion.
    fn is_blank(&self) -> bool {
        match self {
            Self::Empty => true,
            Self::Text(text) => text.is_empty(),
            _ => false,
        }
    }

    fn kind(&self) -> u8 {
        match self {
            Self::Number(_) => 0,
            Self::Text(_) => 1,
            Self::Truth(_) => 2,
            Self::Fault(_) => 3,
            Self::Empty => 4,
        }
    }

    /// The order of sorting upwards: by kind, then within the kind. All errors tie.
    pub fn order(&self, other: &Self) -> Ordering {
        match (self, other) {
            (Self::Number(one), Self::Number(two)) => one.cmp(two),
            (Self::Text(one), Self::Text(two)) if one == two => Ordering::Equal,
            (Self::Text(one), Self::Text(two)) => small(one).cmp(small(two)),
            (Self::Truth(one), Self::Truth(two)) => one.cmp(two),
            _ => self.kind().cmp(&other.kind()),
        }
    }

    /// The order in a formula, where empty acts as the other side's own nothing.
    pub fn compared(&self, other: &Self) -> Ordering {
        match (self, other) {
            (Self::Empty, other) => other.nothing().order(other),
            (one, Self::Empty) => one.order(&one.nothing()),
            (one, other) => one.order(other),
        }
    }

    fn nothing(&self) -> Self {
        match self {
            Self::Number(_) => Self::Number(Number::ZERO),
            Self::Text(_) => Self::Text(String::new()),
            Self::Truth(_) => Self::Truth(false),
            Self::Fault(_) | Self::Empty => self.clone(),
        }
    }
}

/// As `&` joins it.
impl fmt::Display for Value {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        match self {
            Self::Empty => Ok(()),
            Self::Number(number) => number.fmt(to),
            Self::Text(text) => to.write_str(text),
            Self::Truth(true) => to.write_str("TRUE"),
            Self::Truth(false) => to.write_str("FALSE"),
            Self::Fault(fault) => fault.fmt(to),
        }
    }
}

/// Each character made small, for comparing without regard to capitals.
pub fn small(text: &str) -> impl Iterator<Item = char> + '_ {
    text.chars().flat_map(char::to_lowercase)
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Comparison {
    Equal,
    Different,
    Less,
    AtMost,
    More,
    AtLeast,
}

/// Each sign and its meaning; a sign that begins another comes after it.
pub const COMPARISONS: [(&str, Comparison); 6] = [
    ("<>", Comparison::Different),
    ("<=", Comparison::AtMost),
    (">=", Comparison::AtLeast),
    ("=", Comparison::Equal),
    ("<", Comparison::Less),
    (">", Comparison::More),
];

impl Comparison {
    pub fn holds(self, order: Ordering) -> bool {
        match self {
            Self::Equal => order.is_eq(),
            Self::Different => order.is_ne(),
            Self::Less => order.is_lt(),
            Self::AtMost => order.is_le(),
            Self::More => order.is_gt(),
            Self::AtLeast => order.is_ge(),
        }
    }
}

/// What `SUMIF` and the filters test a cell against.
#[derive(Clone, Debug)]
pub struct Criterion {
    comparison: Comparison,
    wanted: Value,
}

impl Criterion {
    pub fn read(text: &str) -> Self {
        let (comparison, wanted) = COMPARISONS
            .iter()
            .find_map(|(sign, meaning)| {
                Some((*meaning, text.strip_prefix(sign)?.trim_start_matches(' ')))
            })
            .unwrap_or((Comparison::Equal, text));
        Self { comparison, wanted: Value::plain(wanted) }
    }

    pub fn of(value: Value) -> Self {
        match value {
            Value::Text(text) => Self::read(&text),
            wanted => Self { comparison: Comparison::Equal, wanted },
        }
    }

    pub fn fits(&self, value: &Value) -> bool {
        if matches!(value, Value::Fault(_)) {
            return false;
        }
        let comparable =
            !value.is_blank() && !self.wanted.is_blank() && value.kind() == self.wanted.kind();
        match self.comparison {
            _ if comparable => self.comparison.holds(value.order(&self.wanted)),
            Comparison::Equal => value.is_blank() && self.wanted.is_blank(),
            Comparison::Different => !(value.is_blank() && self.wanted.is_blank()),
            _ => false,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn text(text: &str) -> Value {
        Value::Text(text.into())
    }

    #[test]
    fn an_input_written_again_gives_the_same_value() {
        for one in ["12", "true", "=A1", "'x", "", "2027-04-07", "01069", "'"] {
            let input = text(one).input();
            let again = input.strip_prefix('\'').map_or_else(|| Value::plain(&input), text);
            assert_eq!(again, text(one), "{input}");
        }
        assert_eq!(text("2027-04-07").input(), "2027-04-07");
        assert_eq!(text("12").input(), "'12");
    }

    #[test]
    fn criteria_compare_only_values_of_one_kind() {
        let fits = |criterion: &str, value: &Value| Criterion::read(criterion).fits(value);
        assert!(fits(">=2027-04-01", &text("2027-04-07")));
        assert!(!fits(">=2027-04-08", &text("2027-04-07")));
        assert!(fits("travel", &text("Travel")));
        assert!(fits("5", &Value::plain("5.0")));
        assert!(!fits("5", &text("5")));
        assert!(fits("<>5", &text("5")));
        assert!(!fits(">=1", &text("5")));
        assert!(!fits("<1", &Value::Empty));
        assert!(fits("<>1", &Value::Empty));
        assert!(!fits("<>1", &Value::Fault(Fault::Value)));
        for blank in [Value::Empty, text("")] {
            assert!(fits("", &blank) && fits("=", &blank));
            assert!(!fits("<>", &blank) && !fits("<=", &blank) && !fits("<=a", &blank));
        }
        assert!(fits("<>", &Value::plain("0")) && !fits("=", &Value::plain("0")));
    }

    #[test]
    fn empty_acts_as_the_other_sides_nothing() {
        for (value, order) in [
            (Value::plain("0"), Ordering::Equal),
            (Value::plain("-1"), Ordering::Greater),
            (text(""), Ordering::Equal),
            (text("a"), Ordering::Less),
            (Value::Truth(false), Ordering::Equal),
            (Value::Empty, Ordering::Equal),
        ] {
            assert_eq!(Value::Empty.compared(&value), order);
            assert_eq!(value.compared(&Value::Empty), order.reverse());
        }
    }
}
