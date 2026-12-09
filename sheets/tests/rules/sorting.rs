//! Rules 40 to 42: sorting.

use crate::app::{code, App, ONE, TWO};

/// Writes a column of inputs with its row number beside it, sorts, and gives the numbers.
async fn order(inputs: &[&str], by: &[&str]) -> String {
    let mut app = App::new().await;
    for (row, input) in (1..).zip(inputs) {
        app.write(ONE, &[(&format!("A{row}"), input), (&format!("B{row}"), &row.to_string())])
            .await
            .unwrap();
    }
    app.sort(ONE, &format!("A1:B{}", inputs.len()), by).await.unwrap();
    let rows = app.rows(ONE, "B1:B5000", &[]).await.unwrap();
    let numbers: Vec<String> = rows.iter().map(|row| crate::calls::said(&row.cells[0])).collect();
    numbers.join(" ")
}

#[tokio::test]
async fn rule_41_the_order_of_kinds_up_and_down() {
    let inputs = [
        "=word", "", "true", "b", "10", "=1/0", "'", "false", "9", "A", "'9", "=C9", "-1", "é", "a",
    ];
    assert_eq!(order(&inputs, &["A"]).await, "13 9 5 7 11 10 15 4 14 8 3 1 6 2 12");
    assert_eq!(order(&inputs, &["-A"]).await, "1 6 3 8 14 4 10 15 11 7 5 9 13 2 12");
}

#[tokio::test]
async fn rule_40_ties_go_to_the_next_column_and_then_keep_their_order() {
    let mut app = App::new().await;
    let text = "b,1,p\na,2,q\nB,2,r\nA,1,s\nb,2,t\na,2,u";
    let fill = sheets::api::proto::ImportCsvRequest {
        sheet_id: ONE.into(),
        text: text.into(),
        ..Default::default()
    };
    for (by, wanted) in [
        (vec!["A"], "qsuprt"),
        (vec!["-A"], "prtqsu"),
        (vec!["A", "B"], "squprt"),
        (vec!["A", "-B"], "qusrtp"),
        (vec!["-B", "-A"], "rtqups"),
        (vec!["b", "a"], "spqurt"),
        (vec!["-C"], "utsrqp"),
    ] {
        app.import(fill.clone()).await.unwrap();
        app.sort(ONE, "C6:A1", &by).await.unwrap();
        let rows = app.rows(ONE, "C1:C6", &[]).await.unwrap();
        let names: String = rows.iter().map(|row| crate::calls::said(&row.cells[0])).collect();
        assert_eq!(names.replace('\'', ""), wanted, "{by:?}");
    }
}

#[tokio::test]
async fn rule_40_only_cells_inside_the_range_move() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "Name"),
        ("B1", "z"),
        ("A2", "c"),
        ("B2", "3"),
        ("C2", "left"),
        ("A4", "a"),
        ("B4", "1"),
        ("A5", "b"),
    ];
    app.write(ONE, &cells).await.unwrap();
    let reply = app.sort(ONE, "A2:B4", &["A"]).await.unwrap();
    assert_eq!((reply.range.as_str(), reply.version), ("A2:B4", 3));
    let wanted = [
        ("A1", "Name"),
        ("A2", "a"),
        ("B2", "1"),
        ("C2", "left"),
        ("A3", "c"),
        ("B3", "3"),
        ("A4", ""),
        ("A5", "b"),
    ];
    for (cell, shown) in wanted {
        assert_eq!(app.shown(ONE, cell).await, shown, "{cell}");
    }
    app.sort(ONE, "A1:B3", &["A"]).await.unwrap();
    assert_eq!(app.shown(ONE, "A3").await, "Name");
}

#[tokio::test]
async fn rule_42_a_formula_that_moves_is_changed_as_if_copied() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "x"),
        ("A2", "3"),
        ("B2", "=A2*$E$1+E$1+$E1"),
        ("C2", "=SUM(A$1:A2)&Two!A2&Two!A$2"),
        ("D2", "=A1"),
        ("A3", "2"),
        ("A4", "1"),
        ("B4", "=SUM(A2:A4)"),
        ("C4", "=SUM(A3:A$5)"),
        ("D4", "=A1&#REF!"),
        ("E4", "=A4"),
        ("B3", "=A3+word"),
    ];
    app.write(ONE, &cells).await.unwrap();
    app.sort(ONE, "A2:D4", &["A"]).await.unwrap();
    for (cell, formula) in [
        ("B4", "=A4*$E$1+E$1+$E3"),
        ("C4", "=SUM(A$1:A4)&Two!A4&Two!A$2"),
        ("D4", "=A3"),
        ("B2", "=SUM(#REF!)"),
        ("C2", "=SUM(A1:A$5)"),
        ("D2", "=#REF!&#REF!"),
        ("B3", "=A3+word"),
        ("E4", "=A4"),
    ] {
        assert_eq!(app.formula(ONE, cell).await, formula, "{cell}");
    }
    assert_eq!(app.says(ONE, "E4").await, "3");
}

#[tokio::test]
async fn rule_42_a_range_whose_ends_pass_each_other_is_turned_round() {
    let mut app = App::new().await;
    let cells = [("A5", "2"), ("B5", "=SUM(C$3:D4)"), ("A6", "1"), ("B6", "=SUM($C4:D$5)")];
    app.write(ONE, &cells).await.unwrap();
    app.write(ONE, &[("A2", "3"), ("A3", "4"), ("A4", "5")]).await.unwrap();
    app.sort(ONE, "A2:B6", &["A"]).await.unwrap();
    assert_eq!(app.kept(ONE, &["B2", "B3"]).await, ["=SUM(#REF!)", "=SUM(C2:D$3)"]);
}

#[tokio::test]
async fn rule_42_a_row_that_would_leave_the_bottom_is_lost() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "2"), ("B1", "=Two!A4999"), ("C1", "=Two!A5000"), ("A2", "1")])
        .await
        .unwrap();
    app.write(TWO, &[("A5000", "7")]).await.unwrap();
    app.sort(ONE, "A1:C2", &["A"]).await.unwrap();
    assert_eq!(app.kept(ONE, &["B2", "C2"]).await, ["=Two!A5000", "=#REF!"]);
    assert_eq!(app.says(ONE, "B2").await, "7");
}

#[tokio::test]
async fn rule_41_the_values_are_those_shown_before_the_sort() {
    let mut app = App::new().await;
    let cells =
        [("A1", "=B$1"), ("A2", "=B$2"), ("A3", "=B$3"), ("B1", "3"), ("B2", "1"), ("B3", "2")];
    app.write(ONE, &cells).await.unwrap();
    app.sort(ONE, "A1:A3", &["A"]).await.unwrap();
    assert_eq!(app.kept(ONE, &["A1", "A2", "A3"]).await, ["=B$2", "=B$3", "=B$1"]);
    app.sort(ONE, "A1:B3", &["-A"]).await.unwrap();
    assert_eq!(app.kept(ONE, &["A1", "A2", "A3"]).await, ["=B$1", "=B$3", "=B$2"]);
    let mut shown = Vec::new();
    for cell in ["A1", "A2", "A3", "B1", "B2", "B3"] {
        shown.push(app.says(ONE, cell).await);
    }
    assert_eq!(shown, ["2", "3", "1", "2", "1", "3"]);
}

#[tokio::test]
async fn rule_40_the_sort_columns_and_the_range() {
    let mut app = App::new().await;
    app.sort(ONE, "B2:F9", &["B", "-C", "D", "E", "F"]).await.unwrap();
    app.sort(ONE, "A1:CV5000", &["CV"]).await.unwrap();
    app.sort(ONE, "B2", &["B"]).await.unwrap();
    let wrong: [&[&str]; 10] = [
        &[],
        &["A"],
        &["G"],
        &["B", "B"],
        &["B", "-b"],
        &["B", "C", "D", "E", "F", "B"],
        &[""],
        &["CW"],
        &["B2"],
        &["$B"],
    ];
    for by in wrong {
        assert_eq!(code(app.sort(ONE, "B2:F9", by).await), "BAD_SORT", "{by:?}");
    }
    let six = ["A", "B", "C", "D", "E", "F"];
    assert_eq!(code(app.sort(ONE, "A1:F9", &six).await), "BAD_SORT");
    for range in ["", "A1:CW2", "A1:A5001", "A0:A2", "$A$1:B2", "One!A1:B2", "A:B", "1:2", "A1:"] {
        assert_eq!(code(app.sort(ONE, range, &["A"]).await), "BAD_RANGE", "{range:?}");
    }
}
