//! What can be asked of the workbooks and what is answered, apart from any protocol.

use serde::{Deserialize, Serialize};

use crate::value::Value;

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct CellInput {
    pub cell: String,
    pub input: String,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct SortColumn {
    pub column: String,
    #[serde(default)]
    pub descending: bool,
}

/// Each method that changes something, with its fields as they were given.
/// An `if_version` of 0 stands for none.
#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(rename_all = "snake_case", deny_unknown_fields)]
pub enum Change {
    WriteCells {
        sheet_id: String,
        cells: Vec<CellInput>,
        #[serde(default)]
        if_version: i32,
    },
    Insert {
        sheet_id: String,
        lines: String,
        #[serde(default)]
        if_version: i32,
    },
    Delete {
        sheet_id: String,
        lines: String,
        #[serde(default)]
        if_version: i32,
    },
    SortRows {
        sheet_id: String,
        range: String,
        by: Vec<SortColumn>,
        #[serde(default)]
        if_version: i32,
    },
    ImportCsv {
        sheet_id: String,
        #[serde(default)]
        at: String,
        #[serde(default)]
        separator: String,
        #[serde(default)]
        decimal_comma: bool,
        text: String,
        #[serde(default)]
        if_version: i32,
    },
    CreateWorkbook {
        name: String,
        #[serde(default)]
        sheets: Vec<String>,
    },
    AddSheet {
        workbook_id: String,
        name: String,
        #[serde(default)]
        if_version: i32,
    },
    RenameSheet {
        sheet_id: String,
        name: String,
        #[serde(default)]
        if_version: i32,
    },
    DeleteSheet {
        sheet_id: String,
        #[serde(default)]
        if_version: i32,
    },
}

/// A value as a reply names it; an empty one has no name.
#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Shown {
    Number(String),
    Text(String),
    Truth(bool),
    Error(String),
}

impl Shown {
    pub fn of(value: &Value) -> Option<Self> {
        match value {
            Value::Empty => None,
            Value::Number(number) => Some(Self::Number(number.to_string())),
            Value::Text(text) => Some(Self::Text(text.clone())),
            Value::Truth(truth) => Some(Self::Truth(*truth)),
            Value::Fault(fault) => Some(Self::Error(fault.to_string())),
        }
    }
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
pub struct CellSeen {
    pub cell: String,
    #[serde(flatten)]
    pub value: Option<Shown>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub formula: Option<String>,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
pub struct SheetSeen {
    pub id: String,
    pub name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub used: Option<String>,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
pub struct WorkbookSeen {
    pub id: String,
    pub name: String,
    pub version: i32,
    pub sheets: Vec<SheetSeen>,
}

#[derive(Clone, Debug, PartialEq)]
pub struct RowSeen {
    pub row: u32,
    pub cells: Vec<CellSeen>,
    pub version: i32,
}

/// `range` is what was inserted, deleted, sorted or imported; `cells` are those written one by one.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Serialize)]
pub struct Changed {
    pub version: i32,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub range: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub cells: Vec<CellSeen>,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(untagged)]
pub enum Reply {
    Workbook(WorkbookSeen),
    Changed(Changed),
}
