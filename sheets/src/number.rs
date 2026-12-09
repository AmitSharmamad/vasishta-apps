//! Decimal numbers with 8 decimals, kept as whole hundred-millionths so that money adds up exactly.

use std::fmt;

const DECIMALS: usize = 8;
const ONE: i128 = 100_000_000;
const WHOLE_DIGITS: usize = 11;
/// Every number is below this on either side of zero: 11 digits before the point.
/// The product of two still fits an `i128`.
const LIMIT: i128 = 100_000_000_000 * ONE;

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, PartialOrd, Ord)]
pub struct Number(i128);

impl Number {
    pub const ZERO: Self = Self(0);

    fn fitting(units: i128) -> Option<Self> {
        (units.abs() < LIMIT).then_some(Self(units))
    }

    /// Digits with an optional point between them, and nothing else.
    pub fn unsigned(text: &str) -> Option<Self> {
        let (whole, decimals) = text.split_once('.').unwrap_or((text, "0"));
        let digits = |part: &str| !part.is_empty() && part.bytes().all(|one| one.is_ascii_digit());
        if !digits(whole) || !digits(decimals) || decimals.len() > DECIMALS {
            return None;
        }
        let whole = whole.trim_start_matches('0');
        if whole.len() > WHOLE_DIGITS {
            return None;
        }
        format!("0{whole}{decimals:0<DECIMALS$}").parse().ok().map(Self)
    }

    /// A number as a person writes it into a cell.
    pub fn written(text: &str) -> Option<Self> {
        let digits = text.strip_prefix('-').unwrap_or(text);
        if digits.len() > 1 && digits.starts_with('0') && !digits.starts_with("0.") {
            return None;
        }
        let number = Self::unsigned(digits)?;
        Some(if digits.len() < text.len() { number.negative() } else { number })
    }

    pub fn is_zero(self) -> bool {
        self.0 == 0
    }

    pub fn negative(self) -> Self {
        Self(-self.0)
    }

    pub fn plus(self, other: Self) -> Option<Self> {
        Self::fitting(self.0 + other.0)
    }

    pub fn minus(self, other: Self) -> Option<Self> {
        Self::fitting(self.0 - other.0)
    }

    pub fn times(self, other: Self) -> Option<Self> {
        Self::fitting(divided(self.0 * other.0, ONE))
    }

    /// `other` is not zero.
    pub fn over(self, other: Self) -> Option<Self> {
        Self::fitting(divided(self.0 * ONE, other.0))
    }

    pub fn sum(numbers: &[Self]) -> Option<Self> {
        Self::fitting(numbers.iter().map(|one| one.0).sum())
    }

    /// `numbers` is not empty.
    pub fn average(numbers: &[Self]) -> Option<Self> {
        let total: i128 = numbers.iter().map(|one| one.0).sum();
        Self::fitting(divided(total, numbers.len() as i128))
    }
}

impl From<u32> for Number {
    fn from(whole: u32) -> Self {
        Self(i128::from(whole) * ONE)
    }
}

/// The nearest whole result; a half goes away from zero.
fn divided(number: i128, by: i128) -> i128 {
    let whole = number / by;
    if (number % by).abs() * 2 >= by.abs() {
        whole + number.signum() * by.signum()
    } else {
        whole
    }
}

impl fmt::Display for Number {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        let units = self.0.abs();
        let sign = if self.0 < 0 { "-" } else { "" };
        let shown = format!("{sign}{}.{:0DECIMALS$}", units / ONE, units % ONE);
        to.write_str(shown.trim_end_matches('0').trim_end_matches('.'))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn number(text: &str) -> Number {
        Number::written(text).unwrap()
    }

    fn shown(result: Option<Number>) -> String {
        result.map_or("too large".into(), |one| one.to_string())
    }

    #[test]
    fn only_plain_decimals_are_numbers() {
        for (text, seen) in [
            ("12", "12"),
            ("-0.50", "-0.5"),
            ("238.40", "238.4"),
            ("0", "0"),
            ("-0", "0"),
            ("100", "100"),
            ("99999999999.99999999", "99999999999.99999999"),
        ] {
            assert_eq!(number(text).to_string(), seen);
        }
        for text in [
            "",
            "-",
            ".",
            "+5",
            ".5",
            "5.",
            "1,200",
            "5%",
            "1e3",
            " 12",
            "12 ",
            "01069",
            "00",
            "--1",
            "1.2.3",
            "-.5",
            "100000000000",
            "0.123456789",
            "٣",
            "-01",
        ] {
            assert_eq!(Number::written(text), None, "{text}");
        }
    }

    #[test]
    fn sums_are_exact_and_the_rest_is_rounded_half_away_from_zero() {
        assert_eq!(shown(number("0.1").plus(number("0.2"))), "0.3");
        assert_eq!(shown(number("2").over(number("3"))), "0.66666667");
        assert_eq!(shown(number("-2").over(number("3"))), "-0.66666667");
        assert_eq!(shown(number("0.00000001").over(number("2"))), "0.00000001");
        assert_eq!(shown(number("0.00000001").over(number("-2"))), "-0.00000001");
        assert_eq!(shown(number("0.00000001").times(number("0.4"))), "0");
        assert_eq!(shown(number("19.99").times(number("0.19"))), "3.7981");
        assert_eq!(shown(Number::average(&[number("1"), number("1"), number("0")])), "0.66666667");
    }

    #[test]
    fn a_result_past_eleven_digits_does_not_fit() {
        let most = number("99999999999.99999999");
        assert_eq!(shown(most.plus(number("0.00000001"))), "too large");
        assert_eq!(shown(most.times(most)), "too large");
        assert_eq!(shown(most.over(number("0.00000001"))), "too large");
        assert_eq!(shown(Number::sum(&[most, most, most.negative()])), most.to_string());
    }
}
