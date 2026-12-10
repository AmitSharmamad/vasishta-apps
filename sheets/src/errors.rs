//! A refusal: the one way a request is turned down, with its code and what to do about it.

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Code {
    BadCell,
    BadRange,
    BadText,
    BadFormula,
    BadSort,
    BadFilter,
    BadCsv,
    BadName,
    BadRequestId,
    NotSignedIn,
    NoWorkbook,
    NoSheet,
    NameTaken,
    RequestIdUsed,
    Changed,
    LastSheet,
    TooBig,
    TooMuchWork,
    NotSaved,
    /// On the test controls only.
    Malformed,
}

impl Code {
    pub fn name(self) -> &'static str {
        match self {
            Self::BadCell => "BAD_CELL",
            Self::BadRange => "BAD_RANGE",
            Self::BadText => "BAD_TEXT",
            Self::BadFormula => "BAD_FORMULA",
            Self::BadSort => "BAD_SORT",
            Self::BadFilter => "BAD_FILTER",
            Self::BadCsv => "BAD_CSV",
            Self::BadName => "BAD_NAME",
            Self::BadRequestId => "BAD_REQUEST_ID",
            Self::NotSignedIn => "NOT_SIGNED_IN",
            Self::NoWorkbook => "NO_WORKBOOK",
            Self::NoSheet => "NO_SHEET",
            Self::NameTaken => "NAME_TAKEN",
            Self::RequestIdUsed => "REQUEST_ID_USED",
            Self::Changed => "CHANGED",
            Self::LastSheet => "LAST_SHEET",
            Self::TooBig => "TOO_BIG",
            Self::TooMuchWork => "TOO_MUCH_WORK",
            Self::NotSaved => "NOT_SAVED",
            Self::Malformed => "MALFORMED",
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Refused {
    pub code: Code,
    pub message: String,
}

pub type Outcome<T> = Result<T, Refused>;

/// A message names what was given, which can be of any length, but travels in a header that
/// callers read only up to 8192 bytes. So of a long one only this many characters at each end stay.
const MESSAGE_END: usize = 250;

pub fn refused(code: Code, message: impl Into<String>) -> Refused {
    let mut message = message.into();
    // The message as it is sent starts with its code, and the whole of it is what is cut.
    let prefix = format!("{}: ", code.name());
    let whole = format!("{prefix}{message}");
    let count = whole.chars().count();
    if count > 2 * MESSAGE_END {
        let start: String = whole.chars().take(MESSAGE_END).collect();
        let end: String = whole.chars().skip(count - MESSAGE_END).collect();
        let cut = format!("{start} ... {end}");
        message = cut.strip_prefix(&prefix).unwrap_or(&cut).to_string();
    }
    Refused { code, message }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Rule: a message over 500 characters, its code included, keeps its first and last 250.
    #[test]
    fn a_long_message_is_cut_whole() {
        let given = "x".repeat(600);
        let made = refused(Code::NoSheet, format!("there is no sheet '{given}'"));
        let sent = format!("{}: {}", made.code.name(), made.message);
        assert_eq!(sent.chars().count(), 2 * MESSAGE_END + " ... ".len());
        assert!(sent.starts_with("NO_SHEET: there is no sheet 'xxx"));
        assert!(sent.ends_with("xxx'"));
        let short = refused(Code::NoSheet, "there is no sheet 'a'");
        assert_eq!(short.message, "there is no sheet 'a'");
    }
}
