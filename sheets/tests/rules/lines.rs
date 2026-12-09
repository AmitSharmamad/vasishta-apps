//! Rules 36 to 39: inserting and deleting rows and columns.

use crate::app::{code, App, ONE, TWO};

/// Writes formulas on sheet Two that name sheet One, acts, and compares what became of them.
async fn follow(insert: bool, lines: &str, table: &[(&str, &str)]) {
    let mut app = App::new().await;
    let names: Vec<String> = (1..=table.len()).map(|row| format!("A{row}")).collect();
    for (name, (before, _)) in names.iter().zip(table) {
        app.write(TWO, &[(name, before)]).await.unwrap();
    }
    if insert {
        app.insert(ONE, lines).await.unwrap();
    } else {
        app.delete(ONE, lines).await.unwrap();
    }
    for (name, (before, after)) in names.iter().zip(table) {
        assert_eq!(app.formula(TWO, name).await, *after, "{before} with {lines}");
    }
}

#[tokio::test]
async fn rule_36_new_rows_and_columns_move_what_was_there() {
    let mut app = App::new().await;
    app.write(ONE, &[("B4", "four"), ("B5", "five"), ("C6", "six")]).await.unwrap();
    app.write(TWO, &[("B5", "stays")]).await.unwrap();
    assert_eq!(app.insert(ONE, "5:7").await.unwrap().range, "5:7");
    app.insert(ONE, "c").await.unwrap();
    for (cell, shown) in [("B4", "four"), ("B5", ""), ("B8", "five"), ("D9", "six"), ("C9", "")] {
        assert_eq!(app.shown(ONE, cell).await, shown, "{cell}");
    }
    assert_eq!(app.shown(TWO, "B5").await, "stays");
    app.insert(ONE, "A:B").await.unwrap();
    assert_eq!(app.shown(ONE, "D8").await, "five");
}

#[tokio::test]
async fn rule_36_nothing_written_is_pushed_out_of_the_sheet() {
    let mut app = App::new().await;
    app.write(ONE, &[("A4998", "1"), ("CT1", "=A5000")]).await.unwrap();
    app.insert(ONE, "1:2").await.unwrap();
    assert_eq!(app.shown(ONE, "A5000").await, "1");
    let before = app.all().await;
    assert_eq!(code(app.insert(ONE, "1").await), "TOO_BIG");
    assert_eq!(code(app.insert(ONE, "5000").await), "TOO_BIG");
    app.insert(ONE, "A:B").await.unwrap();
    assert_eq!(code(app.insert(ONE, "A").await), "TOO_BIG");
    assert_eq!(app.all().await.len(), before.len());
    app.write(ONE, &[("C5000", ""), ("CV3", "'")]).await.unwrap();
    app.insert(ONE, "5000").await.unwrap();
    assert_eq!(code(app.insert(ONE, "CV").await), "TOO_BIG");
}

#[tokio::test]
async fn rule_37_formulas_follow_new_rows() {
    let table = [
        ("=One!B4", "=One!B4"),
        ("=One!B5", "=One!B8"),
        ("=One!$B$9", "=One!$B$12"),
        ("=SUM(One!B2:B4)", "=SUM(One!B2:B4)"),
        ("=SUM(One!B2:B5)", "=SUM(One!B2:B8)"),
        ("=SUM(One!B4:B$6)", "=SUM(One!B4:B$9)"),
        ("=SUM(One!B5:B6)", "=SUM(One!B8:B9)"),
        ("=SUM(One!B5:B5)", "=SUM(One!B8:B8)"),
        ("=SUM(One!B8:B9)", "=SUM(One!B11:B12)"),
        ("=IF(FALSE,foo(One!B5),-(One!B5))", "=IF(FALSE,foo(One!B8),-(One!B8))"),
        ("=B5", "=B5"),
        ("=Two!B5", "=Two!B5"),
    ];
    follow(true, "5:7", &table).await;
}

#[tokio::test]
async fn rule_37_and_39_formulas_follow_new_columns() {
    let table = [
        ("=One!B4", "=One!B4"),
        ("=One!C4", "=One!E4"),
        ("=One!$C4", "=One!$E4"),
        ("=SUM(One!A1:B4)", "=SUM(One!A1:B4)"),
        ("=SUM(One!B1:C4)", "=SUM(One!B1:E4)"),
        ("=SUM(One!C1:D4)", "=SUM(One!E1:F4)"),
        ("=One!CT1", "=One!CV1"),
        ("=One!CU1", "=#REF!"),
        ("=SUM(One!A1:CU1)", "=SUM(One!A1:CV1)"),
        ("=SUM(One!CT1:$CV1)", "=SUM(One!CV1:$CV1)"),
        ("=SUM(One!CU1:CV1)", "=SUM(#REF!)"),
        ("=One!Z1", "=One!AB1"),
    ];
    follow(true, "C:D", &table).await;
}

#[tokio::test]
async fn rule_37_a_formula_on_the_same_sheet_moves_and_follows() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "1"), ("A2", "2"), ("A3", "=SUM(A1:A2)"), ("B1", "=A3")])
        .await
        .unwrap();
    app.insert(ONE, "3").await.unwrap();
    assert_eq!(app.kept(ONE, &["A4", "B1"]).await, ["=SUM(A1:A2)", "=A4"]);
    app.insert(ONE, "2").await.unwrap();
    app.write(ONE, &[("A2", "10")]).await.unwrap();
    assert_eq!(app.kept(ONE, &["A5", "B1"]).await, ["=SUM(A1:A3)", "=A5"]);
    assert_eq!(app.says(ONE, "B1").await, "13");
    app.insert(ONE, "1").await.unwrap();
    assert_eq!(app.kept(ONE, &["A6", "B2"]).await, ["=SUM(A2:A4)", "=A6"]);
}

#[tokio::test]
async fn rule_38_formulas_follow_deleted_rows() {
    let table = [
        ("=One!B4", "=One!B4"),
        ("=One!B5", "=#REF!"),
        ("=One!$B$7", "=#REF!"),
        ("=One!B8", "=One!B5"),
        ("=SUM(One!B5:B7)", "=SUM(#REF!)"),
        ("=SUM(One!B6)", "=SUM(#REF!)"),
        ("=SUM(One!B4:B7)", "=SUM(One!B4:B4)"),
        ("=SUM(One!B5:B$8)", "=SUM(One!B5:B$5)"),
        ("=SUM(One!B2:B20)", "=SUM(One!B2:B17)"),
        ("=SUM(One!B6:B20)", "=SUM(One!B5:B17)"),
        ("=SUM(One!B2:B6)", "=SUM(One!B2:B4)"),
        ("=SUM(One!B8:B9)", "=SUM(One!B5:B6)"),
        ("=SUM(One!B1:B4)", "=SUM(One!B1:B4)"),
        ("=SUM(One!A1:CV5000)", "=SUM(One!A1:CV4997)"),
        ("=One!B5*2+B5", "=#REF!*2+B5"),
    ];
    follow(false, "5:7", &table).await;
}

#[tokio::test]
async fn rule_38_formulas_follow_deleted_columns() {
    let table = [
        ("=One!B4", "=One!B4"),
        ("=One!C4", "=#REF!"),
        ("=One!E4", "=One!C4"),
        ("=SUM(One!C1:D9)", "=SUM(#REF!)"),
        ("=SUM(One!B1:C9)", "=SUM(One!B1:B9)"),
        ("=SUM(One!D1:$F9)", "=SUM(One!C1:$D9)"),
        ("=SUM(One!A1:CV1)", "=SUM(One!A1:CT1)"),
    ];
    follow(false, "C:D", &table).await;
}

#[tokio::test]
async fn rule_38_a_deleted_cell_is_gone_for_good() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "1"), ("A2", "2"), ("A3", "3"), ("C1", "=A2"), ("C2", "=A3")])
        .await
        .unwrap();
    app.write(TWO, &[("A1", "=SUM(One!A2:A2)"), ("A2", "=COUNT(One!A2)")]).await.unwrap();
    assert_eq!(app.delete(ONE, "2").await.unwrap().range, "2:2");
    assert_eq!(
        (app.shown(ONE, "A2").await, app.says(ONE, "C1").await),
        ("3".into(), "#REF!".into())
    );
    app.insert(ONE, "2").await.unwrap();
    app.write(ONE, &[("A2", "2")]).await.unwrap();
    assert_eq!(app.formula(ONE, "C1").await, "=#REF!");
    assert_eq!(app.kept(TWO, &["A1", "A2"]).await, ["=SUM(#REF!)", "=COUNT(#REF!)"]);
    assert_eq!(app.says(TWO, "A2").await, "#REF!");
}

#[tokio::test]
async fn rule_39_references_to_empty_cells_fall_off_the_end() {
    let table = [
        ("=One!B4998", "=One!B5000"),
        ("=One!B4999", "=#REF!"),
        ("=One!B5000", "=#REF!"),
        ("=SUM(One!B4999:B5000)", "=SUM(#REF!)"),
        ("=SUM(One!B4998:B5000)", "=SUM(One!B5000:B5000)"),
        ("=SUM(One!B1:B5000)", "=SUM(One!B1:B5000)"),
        ("=SUM(One!B1:B4997)", "=SUM(One!B1:B4999)"),
    ];
    follow(true, "10:11", &table).await;
}

#[tokio::test]
async fn rules_3_and_36_lines_that_are_not_there_or_not_lines() {
    let mut app = App::new().await;
    let wrong = [
        "",
        "0",
        "0:2",
        "5001",
        "4999:5001",
        "CW",
        "CV:CW",
        "A1",
        "A1:B2",
        "A:5",
        "5:A",
        "$5",
        "$A",
        "5:",
        ":5",
        "5:6:7",
        " 5",
        "5 : 6",
        "One!5",
        "-1",
        "1.5",
    ];
    for lines in wrong {
        assert_eq!(code(app.insert(ONE, lines).await), "BAD_RANGE", "insert {lines:?}");
        assert_eq!(code(app.delete(ONE, lines).await), "BAD_RANGE", "delete {lines:?}");
    }
    for lines in ["1:5000", "5000", "A:CV", "CV", "a:b"] {
        app.insert(ONE, lines).await.unwrap();
        app.delete(ONE, lines).await.unwrap();
    }
}
