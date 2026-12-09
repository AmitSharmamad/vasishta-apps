//! A formula as a tree: read from its text, and shown again in the one way it is kept.

use crate::{
    address::{column, letters, looks_like_cell, row, Place, Range},
    number::Number,
    value::{Comparison, COMPARISONS},
};

/// How deep brackets, functions and minus signs may stand in each other.
const DEPTH: u32 = 50;
const MOST_ARGUMENTS: usize = 30;
const LOST: &str = "#REF!";
const NEEDS_QUOTES: &str =
    "a sheet's name with a space or a sign in it needs quotes: 'Other sheet'!A1";
const SPACES: [char; 4] = [' ', '\t', '\n', '\r'];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Function {
    Sum,
    Average,
    Count,
    Min,
    Max,
    If,
    SumIf,
}

const FUNCTIONS: [(&str, Function); 7] = [
    ("SUM", Function::Sum),
    ("AVERAGE", Function::Average),
    ("COUNT", Function::Count),
    ("MIN", Function::Min),
    ("MAX", Function::Max),
    ("IF", Function::If),
    ("SUMIF", Function::SumIf),
];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Operator {
    Times,
    Over,
    Plus,
    Minus,
    Join,
    Compare(Comparison),
}

/// One row or column in a reference; `fixed` is its `$`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Line {
    pub at: u32,
    pub fixed: bool,
}

/// The cells a reference names. `sheet` is none for the formula's own sheet.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Area {
    pub sheet: Option<u32>,
    pub rows: [Line; 2],
    pub columns: [Line; 2],
    /// Written with a `:`; both ends are the same otherwise.
    pub is_range: bool,
}

impl Area {
    pub fn range(&self) -> Range {
        Range {
            first: Place { row: self.rows[0].at, column: self.columns[0].at },
            last: Place { row: self.rows[1].at, column: self.columns[1].at },
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Formula {
    Number(Number),
    Text(String),
    Truth(bool),
    Area(Area),
    /// A reference to something that was deleted.
    Lost,
    UnknownWord(String),
    Bracket(Box<Formula>),
    Negative(Box<Formula>),
    Pair(Operator, Box<[Formula; 2]>),
    Call(Function, Vec<Formula>),
    UnknownCall(String, Vec<Formula>),
}

impl Formula {
    /// The formula in a text that starts with `=`, or what is wrong with it.
    /// `sheet` finds a sheet of the workbook by its name.
    pub fn read(text: &str, sheet: &dyn Fn(&str) -> Option<u32>) -> Result<Self, String> {
        let mut reader = Reader { rest: text.strip_prefix('=').unwrap_or(text), sheet, depth: 0 };
        let formula = reader.compared()?;
        match reader.ahead().chars().next() {
            None => Ok(formula),
            Some(';') => Err("a ',' stands between arguments, not a ';'".into()),
            Some(_) if reader.ends_a_name() => Err(NEEDS_QUOTES.into()),
            Some(one) => Err(format!("'{one}' is not expected at '{}'", reader.near())),
        }
    }

    /// The formula's text; `name` gives a sheet's name as it is now.
    pub fn shown(&self, name: &dyn Fn(u32) -> String) -> String {
        format!("={}", self.part(name))
    }

    fn part(&self, name: &dyn Fn(u32) -> String) -> String {
        let listed =
            |parts: &[Self]| parts.iter().map(|one| one.part(name)).collect::<Vec<_>>().join(",");
        match self {
            Self::Number(number) => number.to_string(),
            Self::Text(text) => format!("\"{}\"", text.replace('"', "\"\"")),
            Self::Truth(truth) => truth.to_string().to_uppercase(),
            Self::Area(area) => area_shown(area, name),
            Self::Lost => LOST.into(),
            Self::UnknownWord(word) => word.clone(),
            Self::Bracket(inner) => format!("({})", inner.part(name)),
            Self::Negative(inner) => format!("-{}", inner.part(name)),
            Self::Pair(operator, sides) => {
                format!("{}{}{}", sides[0].part(name), sign(*operator), sides[1].part(name))
            }
            Self::Call(function, parts) => {
                let name = FUNCTIONS.iter().find(|one| one.1 == *function).map_or("", |one| one.0);
                format!("{name}({})", listed(parts))
            }
            Self::UnknownCall(word, parts) => format!("{word}({})", listed(parts)),
        }
    }

    /// Every reference in the formula, in branches not taken too.
    pub fn areas(&self) -> Vec<Area> {
        let mut found = Vec::new();
        self.find_areas(&mut found);
        found
    }

    fn find_areas(&self, found: &mut Vec<Area>) {
        match self {
            Self::Area(area) => found.push(*area),
            Self::Bracket(inner) | Self::Negative(inner) => inner.find_areas(found),
            Self::Pair(_, sides) => sides.iter().for_each(|one| one.find_areas(found)),
            Self::Call(_, parts) | Self::UnknownCall(_, parts) => {
                parts.iter().for_each(|one| one.find_areas(found));
            }
            _ => {}
        }
    }

    /// Changes every reference; one that becomes none is lost for good.
    pub fn refer(&mut self, change: &dyn Fn(Area) -> Option<Area>) {
        match self {
            Self::Area(area) => *self = change(*area).map_or(Self::Lost, Self::Area),
            Self::Bracket(inner) | Self::Negative(inner) => inner.refer(change),
            Self::Pair(_, sides) => sides.iter_mut().for_each(|one| one.refer(change)),
            Self::Call(_, parts) | Self::UnknownCall(_, parts) => {
                parts.iter_mut().for_each(|one| one.refer(change));
            }
            _ => {}
        }
    }
}

fn sign(operator: Operator) -> &'static str {
    match operator {
        Operator::Times => "*",
        Operator::Over => "/",
        Operator::Plus => "+",
        Operator::Minus => "-",
        Operator::Join => "&",
        Operator::Compare(meaning) => {
            COMPARISONS.iter().find(|one| one.1 == meaning).map_or("", |one| one.0)
        }
    }
}

fn area_shown(area: &Area, name: &dyn Fn(u32) -> String) -> String {
    let dollar = |line: Line| if line.fixed { "$" } else { "" };
    let corner = |end: usize| {
        let (row, column) = (area.rows[end], area.columns[end]);
        format!("{}{}{}{}", dollar(column), letters(column.at), dollar(row), row.at)
    };
    let sheet = area.sheet.map_or(String::new(), |id| {
        let name = name(id);
        if name.bytes().all(|one| one.is_ascii_alphabetic()) {
            format!("{name}!")
        } else {
            format!("'{name}'!")
        }
    });
    if area.is_range {
        format!("{sheet}{}:{}", corner(0), corner(1))
    } else {
        format!("{sheet}{}", corner(0))
    }
}

/// Reads from the strongest operator up; each method takes its part off the front of `rest`.
struct Reader<'a> {
    rest: &'a str,
    sheet: &'a dyn Fn(&str) -> Option<u32>,
    depth: u32,
}

type Read = Result<Formula, String>;
/// The signs of one strength, and the operators they stand for.
type Signs = [(&'static str, Operator)];

impl<'a> Reader<'a> {
    fn ahead(&mut self) -> &'a str {
        self.rest = self.rest.trim_start_matches(SPACES);
        self.rest
    }

    fn near(&self) -> String {
        self.rest.chars().take(20).collect()
    }

    /// Whether `rest` starts with the end of a sheet's name that has a space or a sign in it.
    fn ends_a_name(&self) -> bool {
        self.rest
            .trim_start_matches(|one: char| one.is_alphanumeric() || one == '_' || one == ' ')
            .starts_with('!')
    }

    fn take(&mut self, sign: &str) -> bool {
        let found = self.ahead().strip_prefix(sign);
        self.rest = found.unwrap_or(self.rest);
        found.is_some()
    }

    /// The longest start of `rest` whose characters all pass.
    fn run(&mut self, pass: impl Fn(char) -> bool) -> &'a str {
        let end = self.rest.find(|one| !pass(one)).unwrap_or(self.rest.len());
        let (found, rest) = self.rest.split_at(end);
        self.rest = rest;
        found
    }

    /// Operators of one strength, from left to right, between parts that bind more strongly.
    fn pairs(&mut self, signs: &Signs, part: fn(&mut Self) -> Read) -> Read {
        let mut left = part(self)?;
        while let Some((_, operator)) = signs.iter().find(|(sign, _)| self.take(sign)) {
            let right = part(self)?;
            single(&left)?;
            single(&right)?;
            left = Formula::Pair(*operator, Box::new([left, right]));
        }
        Ok(left)
    }

    fn compared(&mut self) -> Read {
        let signs = COMPARISONS.map(|(sign, meaning)| (sign, Operator::Compare(meaning)));
        let found = self.pairs(&signs, Self::joined)?;
        if self.depth == 0 {
            single(&found)?;
        }
        Ok(found)
    }

    fn joined(&mut self) -> Read {
        self.pairs(&[("&", Operator::Join)], Self::added)
    }

    fn added(&mut self) -> Read {
        self.pairs(&[("+", Operator::Plus), ("-", Operator::Minus)], Self::multiplied)
    }

    fn multiplied(&mut self) -> Read {
        self.pairs(&[("*", Operator::Times), ("/", Operator::Over)], Self::value)
    }

    fn deeper<T>(
        &mut self,
        read: impl FnOnce(&mut Self) -> Result<T, String>,
    ) -> Result<T, String> {
        if self.depth == DEPTH {
            return Err(format!("it is more than {DEPTH} brackets, functions or '-' signs deep"));
        }
        self.depth += 1;
        let found = read(self);
        self.depth -= 1;
        found
    }

    fn value(&mut self) -> Read {
        if self.take("-") {
            let inner = self.deeper(Self::value)?;
            single(&inner)?;
            return Ok(Formula::Negative(Box::new(inner)));
        }
        if self.take("(") {
            let inner = self.deeper(Self::compared)?;
            single(&inner)?;
            self.closed()?;
            return Ok(Formula::Bracket(Box::new(inner)));
        }
        if self.take("\"") {
            return self.text();
        }
        if self.take(LOST) {
            return Ok(Formula::Lost);
        }
        if self.take("'") {
            let name = self.run(|one| one != '\'');
            return if self.rest.starts_with("'!") {
                self.rest = &self.rest[1..];
                self.elsewhere(name)
            } else {
                Err("a sheet's name in quotes is followed by '!' and a cell".into())
            };
        }
        if self.rest.starts_with(|one: char| one.is_ascii_digit()) {
            return self.number();
        }
        self.word()
    }

    fn closed(&mut self) -> Result<(), String> {
        if self.take(")") {
            Ok(())
        } else if self.rest.starts_with(';') {
            Err("a ',' stands between arguments, not a ';'".into())
        } else if self.rest.is_empty() {
            Err("a ')' is missing at the end".into())
        } else if self.ends_a_name() {
            Err(NEEDS_QUOTES.into())
        } else {
            Err(format!("a ')' is missing before '{}'", self.near()))
        }
    }

    fn text(&mut self) -> Read {
        let mut found = String::new();
        loop {
            found += self.run(|one| one != '"');
            if let Some(rest) = self.rest.strip_prefix("\"\"") {
                found.push('"');
                self.rest = rest;
            } else if let Some(rest) = self.rest.strip_prefix('"') {
                self.rest = rest;
                return Ok(Formula::Text(found));
            } else {
                return Err("a text has no closing '\"'".into());
            }
        }
    }

    fn number(&mut self) -> Read {
        let digits = self.run(|one| one.is_ascii_digit() || one == '.');
        if self.rest.starts_with('!') {
            return Err(needs_quotes(digits));
        }
        Number::unsigned(digits).map(Formula::Number).ok_or_else(|| {
            format!("'{digits}' is not a number of at most 11 digits before the point and 8 after")
        })
    }

    fn word(&mut self) -> Read {
        let word = self.run(|one| one.is_alphanumeric() || one == '_' || one == '$');
        if word.is_empty() {
            return Err(if self.rest.is_empty() {
                "a value is missing at the end".into()
            } else {
                format!("a value is missing before '{}'", self.near())
            });
        }
        let plain = |one: char| one.is_ascii_alphanumeric() || one == '_';
        if self.rest.starts_with('!') {
            return if word.starts_with(|one: char| one.is_ascii_alphabetic())
                && word.chars().all(plain)
            {
                self.elsewhere(word)
            } else {
                Err(needs_quotes(word))
            };
        }
        let dollar = word.contains('$');
        // Looked at without taking the spaces, since none may stand before a range's ':'.
        if !dollar && self.rest.trim_start_matches(SPACES).starts_with('(') {
            self.take("(");
            return self.call(word);
        }
        if dollar || looks_like_cell(word) || self.rest.starts_with(':') {
            return self.area(None, word);
        }
        Ok(match word.to_ascii_uppercase().as_str() {
            "TRUE" => Formula::Truth(true),
            "FALSE" => Formula::Truth(false),
            _ => Formula::UnknownWord(word.into()),
        })
    }

    /// A reference on the named sheet; the `!` comes next.
    fn elsewhere(&mut self, name: &str) -> Read {
        self.rest = &self.rest[1..];
        let sheet = (self.sheet)(name).ok_or(format!("the workbook has no sheet '{name}'"))?;
        let word = self.run(|one| one.is_alphanumeric() || one == '$');
        self.area(Some(sheet), word)
    }

    fn area(&mut self, sheet: Option<u32>, first: &str) -> Read {
        let (mut row, mut column) = corner(first)?;
        let (mut last_row, mut last_column) = (row, column);
        let is_range = self.rest.starts_with(':');
        if is_range {
            self.rest = &self.rest[1..];
            let last = self.run(|one| one.is_alphanumeric() || one == '$');
            (last_row, last_column) = corner(last)?;
            in_order(&mut row, &mut last_row);
            in_order(&mut column, &mut last_column);
        }
        Ok(Formula::Area(Area {
            sheet,
            rows: [row, last_row],
            columns: [column, last_column],
            is_range,
        }))
    }

    fn call(&mut self, word: &str) -> Read {
        let parts = self.deeper(Self::arguments)?;
        let name = word.to_ascii_uppercase();
        let Some((_, function)) = FUNCTIONS.iter().find(|one| one.0 == name) else {
            return Ok(Formula::UnknownCall(word.into(), parts));
        };
        let wanted = match function {
            Function::If | Function::SumIf => 2..=3,
            _ => 1..=MOST_ARGUMENTS,
        };
        if !wanted.contains(&parts.len()) {
            let (least, most) = (wanted.start(), wanted.end());
            return Err(format!("{name} takes {least} to {most} arguments, not {}", parts.len()));
        }
        match function {
            Function::If => parts.iter().try_for_each(single)?,
            Function::SumIf => {
                single(&parts[1])?;
                let cells = |part: &Formula| matches!(part, Formula::Area(_) | Formula::Lost);
                if !cells(&parts[0]) || !parts.get(2).map_or(true, cells) {
                    return Err("SUMIF takes ranges as its first and third arguments".into());
                }
            }
            _ => {}
        }
        Ok(Formula::Call(*function, parts))
    }

    /// What stands between a function's brackets, with the closing one.
    fn arguments(&mut self) -> Result<Vec<Formula>, String> {
        if self.take(")") {
            return Ok(Vec::new());
        }
        let mut parts = vec![self.compared()?];
        while self.take(",") {
            parts.push(self.compared()?);
        }
        self.closed()?;
        Ok(parts)
    }
}

fn needs_quotes(name: &str) -> String {
    format!("the sheet's name '{name}' needs quotes: '{name}'!A1")
}

/// Refuses a range where one value is needed.
fn single(part: &Formula) -> Result<(), String> {
    match part {
        Formula::Area(area) if area.is_range => Err(format!(
            "the range {} can stand only as an argument of SUM, AVERAGE, COUNT, MIN, MAX or SUMIF",
            area.range()
        )),
        _ => Ok(()),
    }
}

/// The row and the column in a word such as `B3` or `$B$3`.
fn corner(word: &str) -> Result<(Line, Line), String> {
    let whole = || format!("'{word}' is not a cell; give both ends of a range, such as B2:B40");
    let fixed_column = word.starts_with('$');
    let name = &word[usize::from(fixed_column)..];
    let end = name.find(|one: char| !one.is_ascii_alphabetic()).ok_or_else(whole)?;
    let (letters, number) = name.split_at(end);
    let fixed_row = number.starts_with('$');
    let number = &number[usize::from(fixed_row)..];
    if !looks_like_cell(&format!("{letters}{number}")) {
        return Err(whole());
    }
    let outside = || format!("'{word}' is outside the sheet, which ends at {}", Range::WHOLE.last);
    Ok((
        Line { at: row(number).ok_or_else(outside)?, fixed: fixed_row },
        Line { at: column(letters).ok_or_else(outside)?, fixed: fixed_column },
    ))
}

/// Puts the smaller line first; each keeps its own `$`.
pub fn in_order(first: &mut Line, last: &mut Line) {
    if first.at > last.at {
        std::mem::swap(first, last);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sheet(name: &str) -> Option<u32> {
        ["rates", "other sheet", "q1"]
            .iter()
            .position(|one| name.to_lowercase() == *one)?
            .try_into()
            .ok()
    }

    fn name(id: u32) -> String {
        ["Rates", "Other sheet", "Q1"][id as usize].into()
    }

    fn kept(text: &str) -> String {
        let formula = Formula::read(text, &sheet).unwrap_or_else(|fault| panic!("{text}: {fault}"));
        let shown = formula.shown(&name);
        assert_eq!(Formula::read(&shown, &sheet).unwrap(), formula, "{text}");
        shown
    }

    #[test]
    fn a_formula_is_kept_in_one_way_of_writing() {
        for (text, shown) in [
            ("= sum( b9:b2 ) * 0.190", "=SUM(B2:B9)*0.19"),
            ("=$b9:c$2", ""),
            ("=SUM($b9:a$2)", "=SUM(A$2:$B9)"),
            ("=rates!$B$2", "=Rates!$B$2"),
            ("='OTHER SHEET'!a1 & \"a\"\"b\"", "='Other sheet'!A1&\"a\"\"b\""),
            ("=q1!a1", "='Q1'!A1"),
            ("=SUM('Q1'!a1:b2,#REF!)", "=SUM('Q1'!A1:B2,#REF!)"),
            ("=--(1 +\n2)", "=--(1+2)"),
            ("=if(a1<>true,false)", "=IF(A1<>TRUE,FALSE)"),
            ("=total+foo(a1:b2)", "=total+foo(A1:B2)"),
            ("=log10(5)", "=log10(5)"),
            ("=007.50", "=7.5"),
            ("=A0", "=A0"),
            ("=ABCD1", "=ABCD1"),
            ("=2027-04-07", "=2027-4-7"),
        ] {
            if shown.is_empty() {
                assert!(Formula::read(text, &sheet).is_err());
            } else {
                assert_eq!(kept(text), shown);
            }
        }
    }

    #[test]
    fn stronger_operators_bind_first_and_equal_ones_from_the_left() {
        for (text, same) in [
            ("=1+2*3", "=1+(2*3)"),
            ("=1-2-3", "=(1-2)-3"),
            ("=-1*2", "=(-1)*2"),
            ("=1&2+3", "=1&(2+3)"),
            ("=1&2=3&4", "=(1&2)=(3&4)"),
            ("=1<2=3", "=(1<2)=3"),
            ("=8/4/2*5", "=((8/4)/2)*5"),
        ] {
            let plain = |text: &str| open(Formula::read(text, &sheet).unwrap());
            assert_eq!(plain(text), plain(same), "{text}");
        }
    }

    /// The formula without its brackets.
    fn open(formula: Formula) -> Formula {
        match formula {
            Formula::Bracket(inner) => open(*inner),
            Formula::Negative(inner) => Formula::Negative(Box::new(open(*inner))),
            Formula::Pair(sign, sides) => Formula::Pair(sign, Box::new(sides.map(open))),
            other => other,
        }
    }

    #[test]
    fn a_sheets_name_that_needs_quotes_is_told_so() {
        for (text, name) in [("=2026!B6", "2026"), ("=SUM(2026!B2:B5)", "2026"), ("=Ü!A1", "Ü")] {
            let fault = Formula::read(text, &sheet).unwrap_err();
            assert_eq!(fault, format!("the sheet's name '{name}' needs quotes: '{name}'!A1"));
        }
        for text in
            ["=Other sheet!A1", "=SUM(Other sheet!A1:A2)", "=Dates (January)!B3", "=2026 b!A1"]
        {
            assert_eq!(Formula::read(text, &sheet).unwrap_err(), NEEDS_QUOTES, "{text}");
        }
        let fault = Formula::read("=SUM(1 2)+Rates!A1", &sheet).unwrap_err();
        assert_eq!(fault, "a ')' is missing before '2)+Rates!A1'");
    }

    #[test]
    fn what_cannot_be_read_is_refused() {
        let deep = |count: usize| format!("={}1{}", "(".repeat(count), ")".repeat(count));
        assert!(Formula::read(&deep(50), &sheet).is_ok());
        assert!(Formula::read(&format!("={}1", "-".repeat(50)), &sheet).is_ok());
        for text in [
            "=",
            "= ",
            "=SUM(",
            "=SUM(A1",
            "=SUM(A1;A2)",
            "=1+",
            "=*1",
            "=A1:A3",
            "=A1:A3+1",
            "=-A1:A2",
            "=(A1:A2)",
            "=IF(A1:A2,1)",
            "=SUM(B:B)",
            "=SUM(5:7)",
            "=A5001",
            "=CW1",
            "=Missing!A1",
            "='Other sheet'A1",
            "=Other sheet!A1",
            "=SUM()",
            "=IF(1)",
            "=IF(1,2,3,4)",
            "=SUMIF(A1:A2)",
            "=SUMIF(A1+1,1)",
            "=SUMIF(A1:A2,1,5)",
            "=SUMIF(A1:A2,B1:B2)",
            "=1 2",
            "=.5",
            "=5.",
            "=1.123456789",
            "=123456789012",
            "=\"a",
            "=$A",
            "=A$",
            "=$",
            "=A1:",
            "=1%",
            "=+1",
            "=#VALUE!",
            "=SUM(A1,)",
            "=A1:B2:C3",
            "=Rates!",
            "=ABC1",
            "=$A$1(2)",
            &deep(51),
            &format!("={}1", "-".repeat(51)),
        ] {
            assert!(Formula::read(text, &sheet).is_err(), "{text}");
        }
    }
}
