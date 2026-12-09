//! Rules 1 to 6: the limits, and what a written value means.

use crate::{
    app::{code, App, ONE, TWO},
    calls::BOOK,
};

#[tokio::test]
async fn rule_1_the_corners_of_a_sheet_are_inside_and_the_next_cells_are_not() {
    let mut app = App::new().await;
    for cell in ["A1", "CV1", "A5000", "CV5000", "cv5000"] {
        let reply = app.write(ONE, &[(cell, "1")]).await.unwrap();
        assert_eq!(reply.cells[0].cell, cell.to_uppercase());
    }
    let outside = ["CW1", "A5001", "A0", "AAA1", "A99999999999999999999"];
    let unreadable = ["", "A", "1", "$A$1", "One!A1", "A1:A1", " A1", "A1 ", "A-1", "É1", "1A"];
    for cell in outside.iter().chain(&unreadable) {
        assert_eq!(code(app.write(ONE, &[(cell, "1")]).await), "BAD_CELL", "{cell:?}");
    }
}

#[tokio::test]
async fn rule_1_a_workbook_has_at_most_20_sheets() {
    let mut app = App::new().await;
    for number in 3..=20 {
        app.add(BOOK, &format!("S{number}")).await.unwrap();
    }
    assert_eq!(code(app.add(BOOK, "One more").await), "TOO_BIG");
    let names: Vec<String> = (1..=21).map(|number| format!("S{number}")).collect();
    let names: Vec<&str> = names.iter().map(String::as_str).collect();
    assert_eq!(code(app.create("Too many", &names).await), "TOO_BIG");
    assert_eq!(app.create("Just enough", &names[..20]).await.unwrap().sheets.len(), 20);
}

#[tokio::test]
async fn rule_1_there_are_at_most_50_workbooks() {
    let mut app = App::new().await;
    for number in 3..=50 {
        app.create(&format!("Book {number}"), &[]).await.unwrap();
    }
    assert_eq!(code(app.create("One more", &[]).await), "TOO_BIG");
    assert_eq!(app.books("").await.len(), 50);
}

#[tokio::test]
async fn rule_2_texts_and_formulas_have_a_longest_length_in_characters() {
    let mut app = App::new().await;
    for letter in ["a", "é", "😀"] {
        let longest = letter.repeat(5000);
        app.write(ONE, &[("A1", &longest)]).await.unwrap();
        assert_eq!(app.shown(ONE, "A1").await, longest);
        app.write(ONE, &[("A1", &format!("'{longest}"))]).await.unwrap();
        assert_eq!(app.shown(ONE, "A1").await, longest);
        app.check_refused(
            "BAD_TEXT",
            &[&format!("{longest}{letter}"), &format!("'{longest}{letter}")],
        )
        .await;
    }
    let formula = |length: usize| format!("=\"{}\"", "é".repeat(length - 3));
    app.write(ONE, &[("A1", &formula(1000))]).await.unwrap();
    app.check_refused("BAD_TEXT", &[&formula(1001), &format!("=1{}", " ".repeat(999))]).await;
}

#[tokio::test]
async fn rule_4_the_first_line_that_fits_decides() {
    let mut app = App::new().await;
    app.check(&[
        ("", ""),
        ("'", "'"),
        ("''", "''"),
        ("'12", "'12"),
        ("'=1+1", "'=1+1"),
        ("'true", "'true"),
        ("' a ", "' a "),
        ("=1+1", "2"),
        (" =1+1", "' =1+1"),
        ("true", "TRUE"),
        ("TRUE", "TRUE"),
        ("fAlSe", "FALSE"),
        (" true", "' true"),
        ("true ", "'true "),
        ("wahr", "'wahr"),
        (" ", "' "),
        ("  two  ", "'  two  "),
        ("a\nb\tc", "'a\nb\tc"),
        ("2027-04-07", "'2027-04-07"),
        ("\"quoted\"", "'\"quoted\""),
    ])
    .await;
}

#[tokio::test]
async fn rule_4_an_empty_input_empties_the_cell() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "5"), ("A2", "'")]).await.unwrap();
    let reply = app.write(ONE, &[("A1", "")]).await.unwrap();
    assert_eq!((reply.cells[0].cell.as_str(), reply.cells[0].value.clone()), ("A1", None));
    let rows = app.rows(ONE, "", &[]).await.unwrap();
    assert_eq!(rows.iter().map(|row| row.row).collect::<Vec<_>>(), [2]);
}

#[tokio::test]
async fn rule_5_what_is_a_number_and_what_stays_a_text() {
    let mut app = App::new().await;
    app.check(&[
        ("12", "12"),
        ("-0.50", "-0.5"),
        ("238.40", "238.4"),
        ("0", "0"),
        ("0.5", "0.5"),
        ("99999999999", "99999999999"),
        ("-99999999999.99999999", "-99999999999.99999999"),
        ("0.00000001", "0.00000001"),
        ("1.10000000", "1.1"),
        ("100", "100"),
    ])
    .await;
    for text in [
        "+5",
        ".5",
        "-.5",
        "5.",
        "1,200",
        "€5",
        "5%",
        "1e3",
        "1E3",
        " 12",
        "12 ",
        "01069",
        "00",
        "00.5",
        "-01",
        "- 5",
        "--5",
        "-",
        ".",
        "1.2.3",
        "0x10",
        "١٢",
        "５",
        "1_000",
        "1 000",
        "100000000000",
        "1.123456789",
        "0.000000000",
        "NaN",
        "inf",
        "(5)",
        "−5",
    ] {
        app.check(&[(text, &format!("'{text}"))]).await;
    }
}

#[tokio::test]
async fn rule_6_days_are_texts_in_the_right_order_and_have_no_sums() {
    let mut app = App::new().await;
    let days = ["2027-10-01", "2026-12-31", "2027-04-07"];
    app.write(TWO, &[("A1", days[0]), ("A2", days[1]), ("A3", days[2])]).await.unwrap();
    app.check(&[("=Two!A2<Two!A3", "TRUE"), ("=Two!A3<Two!A1", "TRUE"), ("=Two!A1+1", "#VALUE!")])
        .await;
    let fits = app.rows(TWO, "", &[("A", ">=2027-04-07")]).await.unwrap();
    assert_eq!(fits.iter().map(|row| row.row).collect::<Vec<_>>(), [1, 3]);
    app.sort(TWO, "A1:A3", &["A"]).await.unwrap();
    assert_eq!(app.shown(TWO, "A1").await, days[1]);
    assert_eq!(app.shown(TWO, "A3").await, days[0]);
}
