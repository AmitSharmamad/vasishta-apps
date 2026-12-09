//! Rules 33 and 35: circles, and working everything out anew.

use crate::app::{App, ONE, TWO};

#[tokio::test]
async fn rule_33_every_named_cell_counts_for_a_circle() {
    let mut app = App::new().await;
    app.check(&[
        ("=Z1", "#CIRC!"),
        ("=One!Z2+1", "#CIRC!"),
        ("=SUM(A1:Z3)", "#CIRC!"),
        ("=IF(TRUE,1,Z4)", "#CIRC!"),
        ("=COUNT(Z5)", "#CIRC!"),
        ("=foo(Z6)", "#CIRC!"),
        ("=SUMIF(Z7,1,A1)", "#CIRC!"),
        ("=SUMIF(A8,Z8)", "#CIRC!"),
        ("=#REF!+Z9", "#CIRC!"),
        ("=1/0&word&Z10", "#CIRC!"),
        ("=Two!Z11", ""),
    ])
    .await;
}

#[tokio::test]
async fn rule_33_a_circle_across_sheets_marks_only_its_own_cells() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "=Two!B1"), ("B1", "=A1+1"), ("C1", "=COUNT(A1)"), ("D1", "=A1&word")])
        .await
        .unwrap();
    app.write(ONE, &[("E1", "=IF(FALSE,A1,3)"), ("F1", "=word&A1")]).await.unwrap();
    app.write(TWO, &[("B1", "=SUM(C1:D9)"), ("D9", "=IF(FALSE,One!A1,5)")]).await.unwrap();
    for (sheet, cell, shown) in [
        (ONE, "A1", "#CIRC!"),
        (TWO, "B1", "#CIRC!"),
        (TWO, "D9", "#CIRC!"),
        (ONE, "B1", "#CIRC!"),
        (ONE, "C1", "0"),
        (ONE, "D1", "#CIRC!"),
        (ONE, "E1", "3"),
        (ONE, "F1", "#NAME?"),
    ] {
        assert_eq!(app.says(sheet, cell).await, shown, "{sheet} {cell}");
    }
    app.write(TWO, &[("D9", "5")]).await.unwrap();
    assert_eq!(app.says(ONE, "B1").await, "6");
    assert_eq!(app.says(ONE, "C1").await, "1");
}

#[tokio::test]
async fn rule_33_two_circles_joined_one_way_and_a_cell_between_them() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "=A2"),
        ("A2", "=A1+B1"),
        ("B1", "=COUNT(C1)"),
        ("C1", "=C2"),
        ("C2", "=IF(TRUE,7,C1)"),
        ("D1", "=IF(TRUE,8,C2)"),
    ];
    app.write(ONE, &cells).await.unwrap();
    for (cell, shown) in [("A1", "#CIRC!"), ("A2", "#CIRC!"), ("B1", "0"), ("C2", "#CIRC!")] {
        assert_eq!(app.says(ONE, cell).await, shown, "{cell}");
    }
    assert_eq!(app.says(ONE, "D1").await, "8");
}

#[tokio::test]
async fn rule_33_a_sort_can_make_a_circle() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "=SUM(B1:B2)"), ("B3", "=A1"), ("B1", "4")]).await.unwrap();
    assert_eq!(app.says(ONE, "B3").await, "4");
    app.delete(ONE, "2").await.unwrap();
    assert_eq!(app.formula(ONE, "A1").await, "=SUM(B1:B1)");
    assert_eq!(app.says(ONE, "B2").await, "4");

    app.write(TWO, &[("A1", "2"), ("A2", "1"), ("B1", "=$B$2"), ("B2", "5")]).await.unwrap();
    app.sort(TWO, "A1:B2", &["A"]).await.unwrap();
    assert_eq!(app.formula(TWO, "B2").await, "=$B$2");
    assert_eq!(app.says(TWO, "B2").await, "#CIRC!");
}

#[tokio::test]
async fn rule_35_a_change_reaches_all_sheets_before_its_reply() {
    let mut app = App::new().await;
    let reply = app.write(ONE, &[("C1", "=B1*2"), ("B1", "=A1*2"), ("A1", "3")]).await.unwrap();
    let shown: Vec<String> = reply.cells.iter().map(crate::calls::said).collect();
    assert_eq!(shown, ["12", "6", "3"]);
    app.write(TWO, &[("A1", "=One!C1"), ("A2", "=SUMIF(One!A1:C1,\">5\")")]).await.unwrap();
    app.write(ONE, &[("A1", "10")]).await.unwrap();
    assert_eq!((app.says(TWO, "A1").await, app.says(TWO, "A2").await), ("40".into(), "70".into()));
    app.write(ONE, &[("B1", "")]).await.unwrap();
    assert_eq!((app.says(TWO, "A1").await, app.says(TWO, "A2").await), ("0".into(), "10".into()));
}
