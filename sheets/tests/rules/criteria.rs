//! Rules 24 to 29: criteria, the same in `SUMIF` and in filters.

use crate::app::{App, ONE, OTHER, TWO};

/// The values that are tested; each has its own power of two beside it in column B.
const VALUES: [(&str, &str); 13] = [
    ("A1", "5"),
    ("A2", "'5"),
    ("A3", "Open"),
    ("A4", "true"),
    ("A5", "false"),
    ("A6", ""),
    ("A7", "'"),
    ("A8", "=1/0"),
    ("A9", "2027-04-07"),
    ("A10", "-3.5"),
    ("A11", "'=x"),
    ("A12", "*"),
    ("A13", "'true"),
];

async fn app() -> App {
    let mut app = App::new().await;
    app.write(TWO, &VALUES).await.unwrap();
    for row in 1..=13 {
        app.write(TWO, &[(&format!("B{row}"), &(1 << row).to_string())]).await.unwrap();
    }
    app
}

/// Checks which rows a criterion fits, as a filter and in `SUMIF`.
async fn check(table: &[(&str, &[i32])]) {
    let mut app = app().await;
    let mut wrong = Vec::new();
    for (criterion, wanted) in table {
        let rows = app.rows(TWO, "", &[("A", criterion)]).await.unwrap();
        let rows: Vec<i32> = rows.iter().map(|row| row.row).collect();
        if rows != *wanted {
            wrong.push(format!("filter {criterion:?}: wanted {wanted:?}, got {rows:?}"));
        }
        app.write(
            ONE,
            &[("A1", &format!("'{criterion}")), ("A2", "=SUMIF(Two!A1:A13,A1,Two!B1:B13)")],
        )
        .await
        .unwrap();
        let sum = app.says(ONE, "A2").await;
        if sum != wanted.iter().map(|row| 1 << row).sum::<i32>().to_string() {
            wrong.push(format!("SUMIF {criterion:?}: wanted {wanted:?}, got the sum {sum}"));
        }
    }
    assert!(wrong.is_empty(), "{}", wrong.join("\n"));
}

#[tokio::test]
async fn rule_24_how_a_criterion_is_read() {
    check(&[
        ("5", &[1]),
        ("=5", &[1]),
        ("5.00", &[1]),
        ("=-3.50", &[10]),
        ("open", &[3]),
        ("=OPEN", &[3]),
        ("TRUE", &[4]),
        ("=False", &[5]),
        ("==x", &[11]),
        ("'5", &[]),
        (" 5", &[]),
        ("= 5", &[1]),
        (">=  1", &[1]),
        ("= open", &[3]),
        ("= ", &[6, 7]),
        ("=2027-04-07", &[9]),
        ("<>=x", &[1, 2, 3, 4, 5, 6, 7, 9, 10, 12, 13]),
    ])
    .await;
}

#[tokio::test]
async fn rule_25_only_values_of_the_same_kind_fit() {
    check(&[
        (">=1", &[1]),
        ("<5", &[10]),
        ("<=5", &[1, 10]),
        (">5", &[]),
        ("<true", &[5]),
        (">=false", &[4, 5]),
        (">FALSE", &[4]),
        ("<>5", &[2, 3, 4, 5, 6, 7, 9, 10, 11, 12, 13]),
        ("<>true", &[1, 2, 3, 5, 6, 7, 9, 10, 11, 12, 13]),
        ("<>open", &[1, 2, 4, 5, 6, 7, 9, 10, 11, 12, 13]),
        ("0", &[]),
        ("<=0", &[10]),
    ])
    .await;
}

#[tokio::test]
async fn rule_26_a_criterion_with_nothing_after_its_operator() {
    check(&[
        ("", &[6, 7]),
        ("=", &[6, 7]),
        ("<>", &[1, 2, 3, 4, 5, 9, 10, 11, 12, 13]),
        ("<", &[]),
        ("<=", &[]),
        (">", &[]),
        (">=", &[]),
        ("<zzz", &[2, 3, 9, 11, 12, 13]),
    ])
    .await;
}

#[tokio::test]
async fn rule_27_errors_never_fit_and_there_are_no_wildcards() {
    check(&[("*", &[12]), ("O*", &[]), ("Ope?", &[]), ("#DIV/0!", &[])]).await;
}

#[tokio::test]
async fn rule_28_words_come_after_days() {
    check(&[
        (">=2027-04-01", &[2, 3, 9, 11, 13]),
        (">2027-04-07", &[2, 3, 11, 13]),
        ("<2027-04-07", &[12]),
    ])
    .await;
}

#[tokio::test]
async fn rule_24_a_criterion_of_sumif_that_is_no_text() {
    let mut app = app().await;
    app.check(&[
        ("=SUMIF(Two!A1:A13,5,Two!B1:B13)", "2"),
        ("=SUMIF(Two!A1:A13,Two!A2,Two!B1:B13)", "2"),
        ("=SUMIF(Two!A1:A13,TRUE,Two!B1:B13)", "16"),
        ("=SUMIF(Two!A1:A13,1=2,Two!B1:B13)", "32"),
        ("=SUMIF(Two!A1:A13,Two!A6,Two!B1:B13)", "192"),
        ("=SUMIF(Two!A1:A13,Two!A7,Two!B1:B13)", "192"),
        ("=SUMIF(Two!A1:A13,\">=\"&2+3,Two!B1:B13)", "2"),
        ("=SUMIF(Two!A1:A13,0-3.5,Two!B1:B13)", "1024"),
    ])
    .await;
}

#[tokio::test]
async fn rule_29_the_two_ranges_of_sumif() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "1"),
        ("B1", "2"),
        ("A2", "3"),
        ("B2", "1"),
        ("D5", "10"),
        ("E5", "'20"),
        ("D6", "true"),
        ("E6", "40"),
        ("F5", "1"),
    ];
    app.write(ONE, &cells).await.unwrap();
    app.check(&[
        ("=SUMIF(A1:B2,\">0\",D5:E6)", "50"),
        ("=SUMIF(A1:B2,1,D5:E6)", "50"),
        ("=SUMIF(A1:B2,1)", "2"),
        ("=SUMIF(A1:B2,2,D5:E6)", "0"),
        ("=SUMIF(A1:B2,9,D5:E6)", "0"),
        ("=SUMIF(A1:B2,1,D5:D8)", "#VALUE!"),
        ("=SUMIF(A1:B2,1,D5:E7)", "#VALUE!"),
        ("=SUMIF(A1:B2,1,D5)", "#VALUE!"),
        ("=SUMIF(A1:A2,1,D5:E5)", "#VALUE!"),
        ("=SUMIF(A1,1,D5)", "10"),
        ("=SUMIF(A1,1,D5:D5)", "10"),
        ("=SUMIF(A1:B2,\"a\")", "0"),
        ("=SUMIF(G1:G6,\"\",D1:D6)", "10"),
    ])
    .await;
}

#[tokio::test]
async fn rule_44_up_to_10_filters_that_must_all_fit() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "Travel"),
        ("B1", "10"),
        ("A2", "travel"),
        ("B2", "200"),
        ("A3", "Meals"),
        ("B3", "300"),
        ("D3", "x"),
    ];
    app.write(OTHER, &cells).await.unwrap();
    let before = app.all().await;
    let numbers = |rows: Vec<sheets::api::proto::Row>| {
        rows.iter().map(|row| (row.row, row.cells.len())).collect::<Vec<_>>()
    };
    let both = app.rows(OTHER, "", &[("a", "TRAVEL"), ("B", ">=100")]).await.unwrap();
    assert_eq!(numbers(both), [(2, 2)]);
    let twice = app.rows(OTHER, "", &[("B", ">10"), ("B", "<300")]).await.unwrap();
    assert_eq!(numbers(twice), [(2, 2)]);
    let outside = app.rows(OTHER, "A1:A3", &[("B", ">=100")]).await.unwrap();
    assert_eq!(numbers(outside), [(2, 1), (3, 1)]);
    assert_eq!(numbers(app.rows(OTHER, "D1:D3", &[("B", ">=100")]).await.unwrap()), [(3, 1)]);
    assert_eq!(numbers(app.rows(OTHER, "", &[("CV", "=")]).await.unwrap()).len(), 3);
    assert!(app.rows(OTHER, "", &[("A", "<>"); 10]).await.is_ok());
    assert_eq!(crate::app::code(app.rows(OTHER, "", &[("A", "<>"); 11]).await), "BAD_FILTER");
    for column in ["", "CW", "A1", "1", "$A", "A:B", " A", "AAAA", "É"] {
        let answer = app.rows(OTHER, "", &[("A", ""), (column, "1")]).await;
        assert_eq!(crate::app::code(answer), "BAD_FILTER", "{column:?}");
    }
    assert_eq!(app.all().await, before);
}
