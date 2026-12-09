//! Short ways to make each change, and to say what a cell shows together with its kind.

use std::collections::BTreeMap;

use serde_json::{json, Value as Json};
use sheets::api::proto::{
    cell::Value, AddSheetRequest, Cell, Changed, CreateWorkbookRequest, DeleteRequest,
    DeleteSheetRequest, ImportCsvRequest, InsertRequest, ListWorkbooksRequest, RenameSheetRequest,
    SortColumn, SortRowsRequest, Workbook,
};
use tonic::{Response, Status};

use crate::app::{App, ONE};

pub const BOOK: &str = "book_1";

/// A number as it is, a text after a `'`, `TRUE`, `FALSE`, an error as it is, "" for empty.
pub fn said(cell: &Cell) -> String {
    match &cell.value {
        None => String::new(),
        Some(Value::Number(one) | Value::Error(one)) => one.clone(),
        Some(Value::Text(one)) => format!("'{one}"),
        Some(Value::Truth(one)) => one.to_string().to_uppercase(),
    }
}

/// What a cell shows and its formula, as one text.
pub fn whole(cell: &Cell) -> String {
    format!("{} {}", said(cell), cell.formula)
}

/// The same for a record of `GET /changes`.
pub fn whole_record(record: &Json) -> String {
    let text = |name: &str| record[name].as_str().map(String::from);
    let truth = record["truth"].as_bool().map(|one| one.to_string().to_uppercase());
    let shown = text("number").or(text("error")).or(truth);
    let shown = shown.or(text("text").map(|one| format!("'{one}"))).unwrap_or_default();
    let input = record["input"].as_str().unwrap();
    format!("{shown} {}", if input.starts_with('=') { input } else { "" })
}

/// The status and the code of a refusal.
pub fn refusal<T>(answer: Result<T, Status>) -> (tonic::Code, String) {
    let status = answer.err().expect("a refusal");
    (status.code(), status.message().split(": ").next().unwrap().into())
}

/// Data with one workbook, Small, of the sheets One and Two with these rows.
pub fn data(one: &Json, two: &Json) -> Json {
    let sheets = json!([{"name": "One", "rows": one}, {"name": "Two", "rows": two}]);
    json!({"now": "2027-03-22T08:00:00Z", "workbooks": [{"name": "Small", "sheets": sheets}]})
}

impl App {
    pub async fn load(&self, data: Json) {
        let (status, body) = self.control("POST", "/reset", Some(data)).await;
        assert_eq!(status, 200, "{body}");
    }

    pub async fn insert(&mut self, sheet: &str, lines: &str) -> Result<Changed, Status> {
        let (sheet_id, lines) = (sheet.into(), lines.into());
        let request = InsertRequest { sheet_id, lines, ..Default::default() };
        self.api.insert(request).await.map(Response::into_inner)
    }

    pub async fn delete(&mut self, sheet: &str, lines: &str) -> Result<Changed, Status> {
        let (sheet_id, lines) = (sheet.into(), lines.into());
        let request = DeleteRequest { sheet_id, lines, ..Default::default() };
        self.api.delete(request).await.map(Response::into_inner)
    }

    /// Sorts by columns such as `A`, or `-A` for the largest first.
    pub async fn sort(&mut self, sheet: &str, range: &str, by: &[&str]) -> Result<Changed, Status> {
        let by = by.iter().map(|one| SortColumn {
            column: one.trim_start_matches('-').into(),
            descending: one.starts_with('-'),
        });
        let (sheet_id, range, by) = (sheet.into(), range.into(), by.collect());
        let request = SortRowsRequest { sheet_id, range, by, ..Default::default() };
        self.api.sort_rows(request).await.map(Response::into_inner)
    }

    pub async fn import(&mut self, request: ImportCsvRequest) -> Result<Changed, Status> {
        self.api.import_csv(request).await.map(Response::into_inner)
    }

    pub async fn create(&mut self, name: &str, sheets: &[&str]) -> Result<Workbook, Status> {
        let sheets = sheets.iter().map(|one| (*one).into()).collect();
        let request = CreateWorkbookRequest { name: name.into(), sheets, ..Default::default() };
        self.api.create_workbook(request).await.map(Response::into_inner)
    }

    pub async fn add(&mut self, book: &str, name: &str) -> Result<Workbook, Status> {
        let (workbook_id, name) = (book.into(), name.into());
        let request = AddSheetRequest { workbook_id, name, ..Default::default() };
        self.api.add_sheet(request).await.map(Response::into_inner)
    }

    pub async fn rename(&mut self, sheet: &str, name: &str) -> Result<Workbook, Status> {
        let (sheet_id, name) = (sheet.into(), name.into());
        let request = RenameSheetRequest { sheet_id, name, ..Default::default() };
        self.api.rename_sheet(request).await.map(Response::into_inner)
    }

    pub async fn drop_sheet(&mut self, sheet: &str) -> Result<Workbook, Status> {
        let request = DeleteSheetRequest { sheet_id: sheet.into(), ..Default::default() };
        self.api.delete_sheet(request).await.map(Response::into_inner)
    }

    pub async fn books(&mut self, contains: &str) -> Vec<Workbook> {
        let request = ListWorkbooksRequest { contains: contains.into() };
        self.api.list_workbooks(request).await.unwrap().into_inner().workbooks
    }

    pub async fn version(&mut self) -> i32 {
        self.books("").await[0].version
    }

    /// What one cell shows, with its kind.
    pub async fn says(&mut self, sheet: &str, cell: &str) -> String {
        let rows = self.rows(sheet, cell, &[]).await.unwrap();
        rows.first().map(|row| said(&row.cells[0])).unwrap_or_default()
    }

    /// The formulas of some cells, "" for one without.
    pub async fn kept(&mut self, sheet: &str, cells: &[&str]) -> Vec<String> {
        let mut kept = Vec::new();
        for cell in cells {
            kept.push(self.formula(sheet, cell).await);
        }
        kept
    }

    /// Every written cell of the app, as its id and what it shows with its formula.
    pub async fn all(&mut self) -> BTreeMap<String, String> {
        let mut all = BTreeMap::new();
        for sheet in self.books("").await.into_iter().flat_map(|book| book.sheets) {
            for cell in self.rows(&sheet.id, "", &[]).await.unwrap().iter().flat_map(|r| &r.cells) {
                all.insert(format!("{}!{}", sheet.id, cell.cell), whole(cell));
            }
        }
        all
    }

    /// Writes each input into column Z of sheet One and checks what it shows.
    pub async fn check(&mut self, table: &[(&str, &str)]) {
        let names: Vec<String> = (1..=table.len()).map(|row| format!("Z{row}")).collect();
        let mut wrong = Vec::new();
        for (name, (input, wanted)) in names.iter().zip(table) {
            let shown = match self.write(ONE, &[(name, input)]).await {
                Ok(reply) => said(&reply.cells[0]),
                Err(status) => status.message().into(),
            };
            if shown != *wanted {
                wrong.push(format!("{input:?}: wanted {wanted:?}, got {shown:?}"));
            }
        }
        assert!(wrong.is_empty(), "{}", wrong.join("\n"));
    }

    /// Writes each input into Z1 of sheet One, which must be refused with this code.
    pub async fn check_refused(&mut self, wanted: &str, inputs: &[&str]) {
        let mut wrong = Vec::new();
        for input in inputs {
            match self.write(ONE, &[("Z1", input)]).await {
                Ok(reply) => wrong.push(format!("{input:?} gave {:?}", whole(&reply.cells[0]))),
                Err(status) if status.message().starts_with(&format!("{wanted}: ")) => {}
                Err(status) => wrong.push(format!("{input:?} gave {}", status.message())),
            }
        }
        assert!(wrong.is_empty(), "not {wanted}:\n{}", wrong.join("\n"));
    }
}
