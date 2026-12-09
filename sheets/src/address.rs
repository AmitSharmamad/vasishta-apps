//! How cells, ranges, rows and columns are named, and where a sheet ends.

use std::fmt;

pub const ROWS: u32 = 5000;
pub const COLUMNS: u32 = 100;

/// A cell's place, counted from 1. The order is row by row, each from the left.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub struct Place {
    pub row: u32,
    pub column: u32,
}

impl Place {
    pub fn read(text: &str) -> Option<Self> {
        let digits = text.find(|one: char| one.is_ascii_digit())?;
        let (letters, number) = text.split_at(digits);
        Some(Self { row: row(number)?, column: column(letters)? })
    }

    /// The place this many rows down and columns to the right, which may lie outside the sheet.
    pub fn after(self, rows: u32, columns: u32) -> Self {
        Self { row: self.row + rows, column: self.column + columns }
    }
}

impl fmt::Display for Place {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        write!(to, "{}{}", letters(self.column), self.row)
    }
}

/// A rectangle of cells, both corners included.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Range {
    pub first: Place,
    pub last: Place,
}

impl Range {
    pub const WHOLE: Self =
        Self { first: Place { row: 1, column: 1 }, last: Place { row: ROWS, column: COLUMNS } };

    pub fn read(text: &str) -> Option<Self> {
        let (one, other) = text.split_once(':').unwrap_or((text, text));
        let (one, other) = (Place::read(one)?, Place::read(other)?);
        Some(Self {
            first: Place { row: one.row.min(other.row), column: one.column.min(other.column) },
            last: Place { row: one.row.max(other.row), column: one.column.max(other.column) },
        })
    }

    pub fn holds(self, place: Place) -> bool {
        (self.first.row..=self.last.row).contains(&place.row) && self.has_column(place.column)
    }

    pub fn cells(self) -> usize {
        let (rows, columns) = self.size();
        (rows as usize + 1) * (columns as usize + 1)
    }

    /// How many rows and columns lie between the corners.
    pub fn size(self) -> (u32, u32) {
        (self.last.row - self.first.row, self.last.column - self.first.column)
    }

    pub fn has_column(self, column: u32) -> bool {
        (self.first.column..=self.last.column).contains(&column)
    }
}

impl fmt::Display for Range {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        write!(to, "{}:{}", self.first, self.last)
    }
}

/// The two ways a sheet can be cut.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Axis {
    Rows,
    Columns,
}

impl Axis {
    pub fn limit(self) -> u32 {
        match self {
            Self::Rows => ROWS,
            Self::Columns => COLUMNS,
        }
    }

    pub fn of(self, place: &mut Place) -> &mut u32 {
        match self {
            Self::Rows => &mut place.row,
            Self::Columns => &mut place.column,
        }
    }
}

/// Whole rows `5:7` or whole columns `C:D`, both ends included.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Lines {
    pub axis: Axis,
    pub first: u32,
    pub last: u32,
}

impl Lines {
    pub fn read(text: &str) -> Option<Self> {
        let (one, other) = text.split_once(':').unwrap_or((text, text));
        let (axis, one, other) = match (row(one), row(other)) {
            (Some(one), Some(other)) => (Axis::Rows, one, other),
            _ => (Axis::Columns, column(one)?, column(other)?),
        };
        Some(Self { axis, first: one.min(other), last: one.max(other) })
    }

    pub fn count(self) -> u32 {
        self.last - self.first + 1
    }
}

impl fmt::Display for Lines {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        match self.axis {
            Axis::Rows => write!(to, "{}:{}", self.first, self.last),
            Axis::Columns => write!(to, "{}:{}", letters(self.first), letters(self.last)),
        }
    }
}

/// Whether a word has the shape of a cell's name, inside the sheet or not.
pub fn looks_like_cell(word: &str) -> bool {
    let number = word.trim_start_matches(|one: char| one.is_ascii_alphabetic());
    (1..=3).contains(&(word.len() - number.len()))
        && !number.is_empty()
        && !number.starts_with('0')
        && number.bytes().all(|one| one.is_ascii_digit())
}

pub fn row(text: &str) -> Option<u32> {
    let plain = !text.starts_with('0') && text.bytes().all(|one| one.is_ascii_digit());
    text.parse().ok().filter(|one| plain && (1..=ROWS).contains(one))
}

pub fn column(text: &str) -> Option<u32> {
    if !(1..=3).contains(&text.len()) || !text.bytes().all(|one| one.is_ascii_alphabetic()) {
        return None;
    }
    let number =
        text.bytes().fold(0, |sum, one| sum * 26 + u32::from(one.to_ascii_uppercase() - b'A') + 1);
    (number <= COLUMNS).then_some(number)
}

pub fn letters(column: u32) -> String {
    let mut left = column;
    let mut found = Vec::new();
    while left > 0 {
        left -= 1;
        found.extend(char::from_digit(left % 26 + 10, 36));
        left /= 26;
    }
    found.iter().rev().map(char::to_ascii_uppercase).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn columns_have_letters_up_to_cv() {
        for (number, name) in [(1, "A"), (26, "Z"), (27, "AA"), (52, "AZ"), (53, "BA"), (100, "CV")]
        {
            assert_eq!(letters(number), name);
            assert_eq!(column(&name.to_lowercase()), Some(number));
        }
        for name in ["", "CW", "AAAA", "1", "Ä", "$A"] {
            assert_eq!(column(name), None, "{name}");
        }
    }

    #[test]
    fn names_are_read_and_shown_the_same_way() {
        assert_eq!(Place::read("cv5000").unwrap().to_string(), "CV5000");
        assert_eq!(Range::read("F2:A40").unwrap().to_string(), "A2:F40");
        assert_eq!(Range::read("B3").unwrap().to_string(), "B3:B3");
        assert_eq!(Lines::read("7:5").unwrap().to_string(), "5:7");
        assert_eq!(Lines::read("c").unwrap().to_string(), "C:C");
        for name in
            ["", "A", "1", "A0", "A01", "A5001", "CW1", "$A$1", "A 1", "A+1", "A1:", "Ä1", "A1ä"]
        {
            assert_eq!(Place::read(name), None, "{name}");
        }
        for name in ["", ":", "5:C", "0", "+5", "5001", "5:", "A1", "A:CW"] {
            assert_eq!(Lines::read(name), None, "{name}");
        }
    }
}
