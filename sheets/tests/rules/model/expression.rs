//! Formulas as trees, how they are kept, and how references move: rules 23 and 37 to 42.

use super::value::digits;

pub const LAST: [u32; 2] = [5000, 100];
pub const ROW: usize = 0;
pub const COLUMN: usize = 1;

/// A row or a column of a reference, and whether a `$` stands before it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct End {
    pub at: u32,
    pub fixed: bool,
}

/// The ends on the axes `ROW` and `COLUMN`; a single reference has `to` the same as `from`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Area {
    pub sheet: Option<u32>,
    pub range: bool,
    pub from: [End; 2],
    pub to: [End; 2],
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Expression {
    Number(i128),
    Text(String),
    Truth(bool),
    Word(String),
    Lost,
    Area(Area),
    Group(Box<Expression>),
    Minus(Box<Expression>),
    Pair(Box<Expression>, &'static str, Box<Expression>),
    Call(String, Vec<Expression>),
}

/// How the parts are written: the kept way, or a careless one that means the same.
pub trait Hand {
    fn gap(&mut self) -> String {
        String::new()
    }
    fn word(&mut self, word: &str) -> String {
        word.into()
    }
    fn number(&mut self, units: i128) -> String {
        digits(units)
    }
    /// Whether to turn the ends of a range round on one axis.
    fn turned(&mut self) -> bool {
        false
    }
}

pub struct Kept;

impl Hand for Kept {}

pub fn column(at: u32) -> String {
    let letter = |at: u32| char::from(b'A' + u8::try_from(at).unwrap());
    if at > 26 {
        format!("{}{}", letter((at - 1) / 26 - 1), letter((at - 1) % 26))
    } else {
        letter(at - 1).into()
    }
}

pub fn sheet_name(name: &str) -> String {
    if name.chars().all(|one| one.is_ascii_alphabetic()) {
        name.into()
    } else {
        format!("'{name}'")
    }
}

impl Area {
    pub fn holds(&self, row: u32, column: u32) -> bool {
        (self.from[ROW].at..=self.to[ROW].at).contains(&row)
            && (self.from[COLUMN].at..=self.to[COLUMN].at).contains(&column)
    }

    /// With the smaller end first; a `$` stays with its row or column.
    pub fn ordered(mut self) -> Self {
        for axis in [ROW, COLUMN] {
            if self.from[axis].at > self.to[axis].at {
                std::mem::swap(&mut self.from[axis], &mut self.to[axis]);
            }
        }
        self
    }

    pub fn inserted(mut self, axis: usize, first: u32, count: u32) -> Option<Self> {
        if self.from[axis].at >= first {
            self.from[axis].at += count;
        }
        if self.to[axis].at >= first {
            self.to[axis].at += count;
        }
        if self.range {
            self.to[axis].at = self.to[axis].at.min(LAST[axis]);
        }
        (self.from[axis].at <= LAST[axis]).then_some(self)
    }

    pub fn deleted(mut self, axis: usize, first: u32, last: u32) -> Option<Self> {
        let gone = first..=last;
        if gone.contains(&self.from[axis].at) && gone.contains(&self.to[axis].at) {
            return None;
        }
        let count = last - first + 1;
        self.from[axis].at = match self.from[axis].at {
            at if at > last => at - count,
            at => at.min(first),
        };
        self.to[axis].at = match self.to[axis].at {
            at if at > last => at - count,
            at => at.min(first - 1),
        };
        Some(self)
    }

    pub fn copied(mut self, from: u32, to: u32) -> Option<Self> {
        for end in [&mut self.from[ROW], &mut self.to[ROW]] {
            if !end.fixed {
                end.at = (end.at + to).checked_sub(from)?;
            }
            if end.at < 1 || end.at > LAST[ROW] {
                return None;
            }
        }
        Some(self.ordered())
    }

    fn written(&self, name: &dyn Fn(u32) -> String, hand: &mut impl Hand) -> String {
        let place = |ends: [End; 2], hand: &mut dyn FnMut(&str) -> String| {
            let dollar = |end: End| if end.fixed { "$" } else { "" };
            let [row, side] = ends;
            format!("{}{}{}{}", dollar(side), hand(&column(side.at)), dollar(row), row.at)
        };
        let sheet = self.sheet.map(|id| format!("{}!", hand.word(&name(id)))).unwrap_or_default();
        let (mut from, mut to) = (self.from, self.to);
        for axis in [ROW, COLUMN] {
            if from[axis].at != to[axis].at && hand.turned() {
                std::mem::swap(&mut from[axis], &mut to[axis]);
            }
        }
        let first = place(from, &mut |word| hand.word(word));
        if self.range {
            format!("{sheet}{first}:{}", place(to, &mut |word| hand.word(word)))
        } else {
            format!("{sheet}{first}")
        }
    }
}

impl Expression {
    /// How strongly it holds together: 6 for what needs no brackets anywhere.
    pub fn strength(&self) -> u8 {
        match self {
            Self::Minus(_) => 5,
            Self::Pair(_, "*" | "/", _) => 4,
            Self::Pair(_, "+" | "-", _) => 3,
            Self::Pair(_, "&", _) => 2,
            Self::Pair(..) => 1,
            _ => 6,
        }
    }

    /// Itself, in brackets if it is too weak to stand here.
    pub fn at_least(self, strength: u8) -> Self {
        if self.strength() < strength {
            Self::Group(Box::new(self))
        } else {
            self
        }
    }

    /// The formula without its `=`, with `name` giving each sheet's name as it is written.
    pub fn written(&self, name: &dyn Fn(u32) -> String, hand: &mut impl Hand) -> String {
        let before = hand.gap();
        let body = match self {
            Self::Number(units) => hand.number(*units),
            Self::Text(text) => format!("\"{}\"", text.replace('"', "\"\"")),
            Self::Truth(truth) => hand.word(&truth.to_string().to_uppercase()),
            Self::Word(word) => word.clone(),
            Self::Lost => "#REF!".into(),
            Self::Area(area) => area.written(name, hand),
            Self::Group(one) => format!("({})", one.written(name, hand)),
            Self::Minus(one) => format!("-{}", one.written(name, hand)),
            Self::Pair(one, sign, two) => {
                format!("{}{sign}{}", one.written(name, hand), two.written(name, hand))
            }
            Self::Call(function, given) => {
                let function = match function.as_str() {
                    "OtherFn" => function.clone(),
                    known => hand.word(known),
                };
                let given: Vec<String> = given.iter().map(|one| one.written(name, hand)).collect();
                format!("{function}({})", given.join(","))
            }
        };
        format!("{before}{body}{}", hand.gap())
    }

    /// Each area changed, or lost where nothing is given back.
    pub fn changed(&self, act: &dyn Fn(Area) -> Option<Area>) -> Self {
        let inner = |one: &Self| Box::new(one.changed(act));
        match self {
            Self::Area(area) => act(area.clone()).map_or(Self::Lost, Self::Area),
            Self::Group(one) => Self::Group(inner(one)),
            Self::Minus(one) => Self::Minus(inner(one)),
            Self::Pair(one, sign, two) => Self::Pair(inner(one), sign, inner(two)),
            Self::Call(name, given) => {
                Self::Call(name.clone(), given.iter().map(|one| one.changed(act)).collect())
            }
            other => other.clone(),
        }
    }

    pub fn areas<'a>(&'a self, found: &mut Vec<&'a Area>) {
        match self {
            Self::Area(area) => found.push(area),
            Self::Group(one) | Self::Minus(one) => one.areas(found),
            Self::Pair(one, _, two) => {
                one.areas(found);
                two.areas(found);
            }
            Self::Call(_, given) => given.iter().for_each(|one| one.areas(found)),
            _ => {}
        }
    }
}
