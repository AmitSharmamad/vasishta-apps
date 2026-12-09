//! Rules 43 to 46: reading rows, listing workbooks and writing cells.

use sheets::api::proto::WriteCellsRequest;

use crate::{
    app::{code, App, ONE, OTHER, TWO},
    calls::said,
};

#[tokio::test]
async fn rule_43_rows_have_the_written_cells_inside_the_range() {
    let mut app = App::new().await;
    let cells =
        [("AA2", "x"), ("Z2", "=A9"), ("B2", "'"), ("C4", "1"), ("A4", "true"), ("E5", "e")];
    app.write(ONE, &cells).await.unwrap();
    let named = |rows: Vec<sheets::api::proto::Row>| {
        let names = |row: &sheets::api::proto::Row| {
            let cells: Vec<String> = row.cells.iter().map(|one| one.cell.clone()).collect();
            format!("{}: {}", row.row, cells.join(" "))
        };
        rows.iter().map(names).collect::<Vec<_>>()
    };
    let all = app.rows(ONE, "", &[]).await.unwrap();
    assert!(all.iter().all(|row| row.version == 2));
    assert_eq!(said(&all[0].cells[0]), "'");
    assert_eq!((said(&all[0].cells[1]), all[0].cells[1].formula.as_str()), (String::new(), "=A9"));
    assert_eq!(named(all), ["2: B2 Z2 AA2", "4: A4 C4", "5: E5"]);
    assert_eq!(named(app.rows(ONE, "c5:a2", &[]).await.unwrap()), ["2: B2", "4: A4 C4"]);
    assert_eq!(named(app.rows(ONE, "A5:C2", &[]).await.unwrap()), ["2: B2", "4: A4 C4"]);
    assert_eq!(named(app.rows(ONE, "C4", &[]).await.unwrap()), ["4: C4"]);
    assert_eq!(app.rows(ONE, "A6:CV5000", &[]).await.unwrap(), []);
    assert_eq!(app.rows(TWO, "", &[]).await.unwrap(), []);
}

#[tokio::test]
async fn rules_3_and_43_ranges_that_are_not_there_or_not_ranges() {
    let mut app = App::new().await;
    for range in [
        "A1:CW1", "A1:A5001", "CW1", "A0", "A1:", ":A1", "A1:B2:C3", "$A$1", "One!A1", "A:B",
        "1:2", "A", "1", " A1", "A1 :B2", "A1;B2", "A1:B",
    ] {
        assert_eq!(code(app.rows(ONE, range, &[]).await), "BAD_RANGE", "{range:?}");
    }
}

#[tokio::test]
async fn rule_45_workbooks_are_listed_by_number_with_their_sheets_in_order() {
    let mut app = App::new().await;
    for number in 3..=11 {
        app.create(&format!("Übersicht {number}"), &["b", "a"]).await.unwrap();
    }
    app.write(OTHER, &[("B7", "x"), ("D2", "'"), ("AA1", "=A1")]).await.unwrap();
    let all = app.books("").await;
    let ids: Vec<&str> = all.iter().map(|book| book.id.as_str()).collect();
    let wanted: Vec<String> = (1..=11).map(|number| format!("book_{number}")).collect();
    assert_eq!(ids, wanted);
    let sheets: Vec<(&str, &str)> =
        all[2].sheets.iter().map(|one| (one.id.as_str(), one.name.as_str())).collect();
    assert_eq!(sheets, [("sheet_4", "b"), ("sheet_5", "a")]);
    assert_eq!((all[0].sheets[0].used.as_str(), all[1].sheets[0].used.as_str()), ("", "A1:AA7"));
    for (contains, count) in
        [("übersicht", 9), ("SICHT 1", 2), ("small", 1), ("ubersicht", 0), (" ", 9), ("*", 0)]
    {
        assert_eq!(app.books(contains).await.len(), count, "{contains:?}");
    }
    app.write(OTHER, &[("AA1", ""), ("B7", "")]).await.unwrap();
    assert_eq!(app.books("other").await[0].sheets[0].used, "A1:D2");
}

#[tokio::test]
async fn rule_46_from_1_to_1000_cells_each_named_once() {
    let mut app = App::new().await;
    let names: Vec<String> = (1..=1001).map(|row| format!("A{row}")).collect();
    let cells: Vec<(&str, &str)> = names.iter().map(|name| (name.as_str(), "1")).collect();
    assert_eq!(app.write(ONE, &cells[..1000]).await.unwrap().cells.len(), 1000);
    assert_eq!(code(app.write(ONE, &cells).await), "BAD_CELL");
    assert_eq!(code(app.write(ONE, &[]).await), "BAD_CELL");
    for twice in ["B1", "b1"] {
        assert_eq!(
            code(app.write(ONE, &[("B1", "1"), ("B2", "1"), (twice, "1")]).await),
            "BAD_CELL"
        );
    }
    assert_eq!(app.version().await, 2);
}

#[tokio::test]
async fn rule_46_all_cells_are_written_or_none_and_come_back_in_their_order() {
    let mut app = App::new().await;
    let reply = app.write(ONE, &[("b2", "=A1"), ("C9", ""), ("A1", "7.10")]).await.unwrap();
    let cells: Vec<(&str, String)> =
        reply.cells.iter().map(|one| (one.cell.as_str(), said(one))).collect();
    assert_eq!(cells, [("B2", "7.1".into()), ("C9", String::new()), ("A1", "7.1".into())]);
    assert_eq!((reply.version, reply.cells[0].formula.as_str()), (2, "=A1"));
    let before = app.all().await;
    for last in [("CW1", "1"), ("A3", "=("), ("A3", &"x".repeat(5001))] {
        assert!(app.write(ONE, &[("A1", "8"), ("A2", "9"), last]).await.is_err());
    }
    assert_eq!(app.all().await, before);
}

/// Rules 2 and 46 allow a thousand texts of 5000 characters in one request.
#[tokio::test]
async fn rules_2_and_46_the_largest_write_is_taken() {
    let mut app = App::new().await;
    app.api = app.api.clone().max_decoding_message_size(usize::MAX);
    let text = "x".repeat(5000);
    let names: Vec<String> = (1..=1000).map(|row| format!("A{row}")).collect();
    let cells: Vec<(&str, &str)> = names.iter().map(|one| (one.as_str(), text.as_str())).collect();
    let answer = app.write(ONE, &cells).await;
    assert_eq!(answer.map(|one| one.version).map_err(|one| one.message().to_string()), Ok(2));
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_43_all_rows_are_from_one_moment() {
    let mut app = App::new().await;
    let names: Vec<String> = (1..=200).map(|row| format!("A{row}")).collect();
    let mut writing = app.api.clone();
    let cells = names.clone();
    let writer = tokio::spawn(async move {
        for number in 2..60 {
            let cells = cells.iter().map(|cell| sheets::api::proto::CellInput {
                cell: cell.clone(),
                input: number.to_string(),
            });
            let request = WriteCellsRequest {
                sheet_id: ONE.into(),
                cells: cells.collect(),
                ..Default::default()
            };
            assert_eq!(writing.write_cells(request).await.unwrap().into_inner().version, number);
        }
    });
    let mut seen = 0;
    while !writer.is_finished() {
        let rows = app.rows(ONE, "", &[]).await.unwrap();
        for row in &rows {
            assert_eq!(
                (row.version, said(&row.cells[0])),
                (rows[0].version, row.version.to_string())
            );
        }
        assert!(rows.is_empty() || rows.len() == 200);
        seen += rows.len();
    }
    writer.await.unwrap();
    assert!(seen > 0);
}
