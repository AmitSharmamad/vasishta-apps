//! Rule 1's limit of 50000 cells, and how long one change takes beside it.

use std::time::Instant;

use serde_json::{json, Value as Json};
use sheets::api::proto::ImportCsvRequest;

use crate::{
    app::{code, App, ONE, TWO},
    calls::data,
};

/// Rows 1 to 5000 of a sheet, each cell given by its row and column number from 1.
fn filled(columns: u32, cell: impl Fn(u32, u32) -> String) -> Json {
    (1..=5000)
        .map(|row| (1..=columns).map(|side| Json::from(cell(row, side))).collect::<Json>())
        .collect()
}

#[tokio::test]
async fn rule_1_a_workbook_has_at_most_50000_written_cells() {
    let mut app = App::new().await;
    app.load(data(&filled(5, |row, _| row.to_string()), &filled(5, |_, _| "x".into()))).await;
    assert_eq!(code(app.write(ONE, &[("Z1", "1")]).await), "TOO_BIG");
    assert_eq!(code(app.write(TWO, &[("Z1", "=A1")]).await), "TOO_BIG");
    app.write(ONE, &[("A1", "changed"), ("Z1", "")]).await.unwrap();
    app.write(ONE, &[("Z1", "moved"), ("A1", "")]).await.unwrap();
    let import = |at: &str, text: &str| ImportCsvRequest {
        sheet_id: TWO.into(),
        at: at.into(),
        text: text.into(),
        ..Default::default()
    };
    assert_eq!(code(app.import(import("F1", "1")).await), "TOO_BIG");
    assert_eq!(code(app.import(import("E1", "1,2")).await), "TOO_BIG");
    app.import(import("E1", ",2")).await.unwrap();
    app.delete(TWO, "5000").await.unwrap();
    app.write(ONE, &[("Z2", "1"), ("Z3", "1"), ("Z4", "1"), ("Z5", "1"), ("Z6", "'")])
        .await
        .unwrap();
    assert_eq!(code(app.write(ONE, &[("Z7", "1")]).await), "TOO_BIG");
    app.create("Another", &[]).await.unwrap();
    app.write("sheet_3", &[("A1", "1")]).await.unwrap();
}

/// Writes A1 five times and says how long one took; run with `--nocapture` to see it.
async fn timed(app: &mut App, what: &str) {
    let from = Instant::now();
    for number in 1..=5 {
        app.write(ONE, &[("A1", &number.to_string())]).await.unwrap();
    }
    println!("{what}: {:?} for one change", from.elapsed() / 5);
}

#[tokio::test]
async fn one_change_beside_the_limit_is_right_whatever_the_formulas() {
    let mut app = App::new().await;
    let named = |side: u32| char::from(b'A' + u8::try_from(side - 1).unwrap());

    app.load(data(&filled(9, |row, side| (row * side).to_string()), &json!([]))).await;
    timed(&mut app, "45000 numbers").await;

    let product = |row: u32, side: u32| match side {
        10 => format!("=A{row}*B{row}"),
        _ => row.to_string(),
    };
    app.load(data(&filled(10, product), &json!([]))).await;
    app.write(ONE, &[("B2", "")]).await.unwrap();
    timed(&mut app, "45000 numbers and 5000 products").await;
    assert_eq!(app.says(ONE, "J1").await, "5");

    let chain = |row: u32, side: u32| match (row, side) {
        (1, 1) => "1".into(),
        (1, _) => format!("={}5000+1", named(side - 1)),
        _ => format!("={}{}+1", named(side), row - 1),
    };
    app.load(data(&filled(10, chain), &json!([]))).await;
    timed(&mut app, "a chain of 49999 formulas").await;
    assert_eq!(app.says(ONE, "J5000").await, "50004");

    let running = |row: u32, side: u32| match side {
        2 if row > 4800 => format!("=SUM(A$1:A{row})"),
        _ => row.to_string(),
    };
    app.load(data(&filled(10, running), &json!([]))).await;
    timed(&mut app, "200 running totals of 5000 rows").await;
    assert_eq!(app.says(ONE, "B5000").await, "12502504");
}

/// Each name is checked against the others before the count, and nobody else is served meanwhile.
#[tokio::test]
async fn far_too_many_sheets_are_refused_soon() {
    let mut app = App::new().await;
    let names: Vec<String> = (0..20_000).map(|number| format!("Sheet {number}")).collect();
    let names: Vec<&str> = names.iter().map(String::as_str).collect();
    let from = Instant::now();
    assert_eq!(code(app.create("Too many", &names).await), "TOO_BIG");
    assert!(from.elapsed().as_secs() < 30, "{:?}", from.elapsed());
}
