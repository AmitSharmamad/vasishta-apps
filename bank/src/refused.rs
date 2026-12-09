//! A refusal: the one way a request is turned down, with its code and what to do about it.

use std::fmt;

/// What sort of refusal it is; each protocol has its own status for it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Invalid,
    SignedOut,
    Missing,
    Exists,
    Stopped,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Refused {
    pub kind: Kind,
    pub code: &'static str,
    pub message: String,
}

impl Refused {
    pub fn invalid(code: &'static str, message: impl Into<String>) -> Self {
        Self::new(Kind::Invalid, code, message)
    }

    pub fn missing(code: &'static str, message: impl Into<String>) -> Self {
        Self::new(Kind::Missing, code, message)
    }

    pub fn exists(code: &'static str, message: impl Into<String>) -> Self {
        Self::new(Kind::Exists, code, message)
    }

    pub fn stopped(code: &'static str, message: impl Into<String>) -> Self {
        Self::new(Kind::Stopped, code, message)
    }

    pub fn new(kind: Kind, code: &'static str, message: impl Into<String>) -> Self {
        Self {
            kind,
            code,
            message: message.into(),
        }
    }
}

impl fmt::Display for Refused {
    fn fmt(&self, to: &mut fmt::Formatter) -> fmt::Result {
        write!(to, "{}: {}", self.code, self.message)
    }
}

impl std::error::Error for Refused {}

/// What the caller gave, in quotes; cut short, since an error travels in a small header.
pub fn quoted(given: &str) -> String {
    let start: String = given.chars().take(64).collect();
    let cut = if start.len() < given.len() { "..." } else { "" };
    format!("'{start}{cut}'")
}
