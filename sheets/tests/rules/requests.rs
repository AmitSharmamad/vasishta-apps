//! Rules 59 to 62: changes made in between, request ids, refusals and their order, and the key.

use serde_json::{json, Value as Json};
use sheets::api::proto::{
    AddSheetRequest, CellInput, CreateWorkbookRequest, DeleteRequest, DeleteSheetRequest,
    ImportCsvRequest, InsertRequest, ListWorkbooksRequest, ReadRowsRequest, RenameSheetRequest,
    SortColumn, SortRowsRequest, WriteCellsRequest,
};
use tonic::Code as Kind;

use crate::{
    app::{client, code, small, App, Client, KEY, ONE, OTHER, TWO},
    calls::{refusal, BOOK},
};

fn write(cell: &str, input: &str, if_version: i32, request_id: &str) -> WriteCellsRequest {
    WriteCellsRequest {
        sheet_id: ONE.into(),
        cells: vec![CellInput { cell: cell.into(), input: input.into() }],
        if_version,
        request_id: request_id.into(),
    }
}

/// Makes each of the eight changes to a sheet or workbook, and gives what each answered.
async fn each_change(
    api: &mut Client,
    sheet: &str,
    book: &str,
    version: i32,
    id: &str,
) -> Vec<(&'static str, String)> {
    let (sheet_id, lines, name) = (sheet.to_string(), "3".to_string(), "Name".to_string());
    let (if_version, request_id) = (version, id.to_string());
    let by = vec![SortColumn { column: "A".into(), descending: false }];
    let cells = vec![CellInput { cell: "A1".into(), input: "1".into() }];
    let written = WriteCellsRequest { sheet_id, cells, if_version, request_id };
    let sheet_id = || sheet.to_string();
    let request_id = || id.to_string();
    let insert = InsertRequest {
        sheet_id: sheet_id(),
        lines: lines.clone(),
        if_version,
        request_id: request_id(),
    };
    let delete =
        DeleteRequest { sheet_id: sheet_id(), lines, if_version, request_id: request_id() };
    let range = "A1:B2".into();
    let sort =
        SortRowsRequest { sheet_id: sheet_id(), range, by, if_version, request_id: request_id() };
    let import = ImportCsvRequest {
        sheet_id: sheet_id(),
        text: "1".into(),
        if_version,
        request_id: request_id(),
        ..Default::default()
    };
    let add = AddSheetRequest {
        workbook_id: book.into(),
        name: name.clone(),
        if_version,
        request_id: request_id(),
    };
    let rename =
        RenameSheetRequest { sheet_id: sheet_id(), name, if_version, request_id: request_id() };
    let drop = DeleteSheetRequest { sheet_id: sheet_id(), if_version, request_id: request_id() };
    let said = |answer: Result<(), tonic::Status>| {
        answer.map_or_else(|fault| fault.message().to_string(), |()| String::new())
    };
    vec![
        ("write", said(api.write_cells(written).await.map(drop_answer))),
        ("insert", said(api.insert(insert).await.map(drop_answer))),
        ("delete", said(api.delete(delete).await.map(drop_answer))),
        ("sort", said(api.sort_rows(sort).await.map(drop_answer))),
        ("import", said(api.import_csv(import).await.map(drop_answer))),
        ("add", said(api.add_sheet(add).await.map(drop_answer))),
        ("rename", said(api.rename_sheet(rename).await.map(drop_answer))),
        ("drop", said(api.delete_sheet(drop).await.map(drop_answer))),
    ]
}

fn drop_answer<T>(answer: tonic::Response<T>) {
    drop(answer);
}

#[tokio::test]
async fn rule_59_each_change_is_refused_at_another_version() {
    let mut app = App::new().await;
    for number in 1..42 {
        app.write(ONE, &[("A9", &number.to_string())]).await.unwrap();
    }
    for version in [1, 41, 43, -1] {
        for (change, said) in each_change(&mut app.api, ONE, BOOK, version, "").await {
            assert!(said.starts_with("CHANGED: ") && said.contains("42"), "{change}: {said}");
        }
    }
    assert_eq!(app.version().await, 42);
    assert_eq!(
        app.api.write_cells(write("A1", "1", 42, "")).await.unwrap().into_inner().version,
        43
    );
    app.write(OTHER, &[("A1", "1")]).await.unwrap();
    app.api.write_cells(write("A1", "1", 43, "")).await.unwrap();
    app.api.write_cells(write("A1", "1", 0, "")).await.unwrap();
    let edit = json!({"name": "edit", "change": "insert", "sheet_id": TWO, "lines": "1"});
    app.happen(edit).await;
    assert_eq!(code(app.api.write_cells(write("A1", "1", 45, "")).await), "CHANGED");
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_59_of_many_changes_at_the_same_time_one_is_made() {
    let mut app = App::new().await;
    for version in 1..20 {
        let calls: Vec<_> = (0..20)
            .map(|number| {
                let mut caller = app.api.clone();
                tokio::spawn(async move {
                    caller.write_cells(write("A1", &number.to_string(), version, "")).await
                })
            })
            .collect();
        let mut made = 0;
        for call in calls {
            match call.await.unwrap() {
                Ok(reply) => made += reply.into_inner().version - version,
                Err(status) => assert_eq!(status.code(), Kind::Aborted),
            }
        }
        assert_eq!((made, app.version().await), (1, version + 1));
    }
}

#[tokio::test]
async fn rule_60_the_same_request_again_gives_the_first_reply_and_changes_nothing() {
    let mut app = App::new().await;
    let request = write("b1", "=A1+1", 1, "once");
    let first = app.api.write_cells(request.clone()).await.unwrap().into_inner();
    app.write(ONE, &[("A1", "5")]).await.unwrap();
    let before = app.all().await;
    assert_eq!(app.api.write_cells(request.clone()).await.unwrap().into_inner(), first);
    let mut app = app.restarted().await;
    assert_eq!(app.api.write_cells(request.clone()).await.unwrap().into_inner(), first);
    assert_eq!((app.all().await, app.version().await), (before, 3));

    let others = [
        write("B1", "=A1+1", 1, "once"),
        write("b1", "=A1+1 ", 1, "once"),
        write("b1", "=A1+1", 0, "once"),
        WriteCellsRequest { sheet_id: "sheet_99".into(), ..request.clone() },
        WriteCellsRequest { cells: Vec::new(), ..request.clone() },
    ];
    for other in others {
        let answer = app.api.write_cells(other.clone()).await;
        assert_eq!(code(answer), "REQUEST_ID_USED", "{other:?}");
    }
    for (change, said) in each_change(&mut app.api, ONE, BOOK, 0, "once").await {
        assert!(said.starts_with("REQUEST_ID_USED: "), "{change}: {said}");
    }
    app.control("POST", "/reset", None).await;
    let insert = InsertRequest { sheet_id: ONE.into(), lines: "1".into(), ..Default::default() };
    app.api.insert(InsertRequest { request_id: "once".into(), ..insert }).await.unwrap();
}

#[tokio::test]
async fn rule_60_each_change_can_be_sent_twice() {
    let mut app = App::new().await;
    let create =
        CreateWorkbookRequest { name: "New".into(), request_id: "c".into(), ..Default::default() };
    let first = app.api.create_workbook(create.clone()).await.unwrap().into_inner();
    app.add("book_3", "Later").await.unwrap();
    assert_eq!(app.api.create_workbook(create).await.unwrap().into_inner(), first);
    assert_eq!(app.books("").await.len(), 3);

    let name = "Added".into();
    let add =
        AddSheetRequest { workbook_id: BOOK.into(), name, if_version: 1, request_id: "a".into() };
    let first = app.api.add_sheet(add.clone()).await.unwrap().into_inner();
    assert_eq!(app.api.add_sheet(add).await.unwrap().into_inner(), first);
    let drop =
        DeleteSheetRequest { sheet_id: "sheet_6".into(), if_version: 2, request_id: "d".into() };
    let first = app.api.delete_sheet(drop.clone()).await.unwrap().into_inner();
    assert_eq!(app.api.delete_sheet(drop).await.unwrap().into_inner(), first);

    app.write(ONE, &[("A1", "2"), ("A2", "1")]).await.unwrap();
    let insert = InsertRequest { sheet_id: ONE.into(), lines: "1".into(), ..Default::default() };
    let insert = InsertRequest { request_id: "i".into(), ..insert };
    let first = app.api.insert(insert.clone()).await.unwrap().into_inner();
    assert_eq!(app.api.insert(insert).await.unwrap().into_inner(), first);
    assert_eq!(app.says(ONE, "A2").await, "2");
    let lines = "1".into();
    let delete =
        DeleteRequest { sheet_id: ONE.into(), lines, if_version: 0, request_id: "e".into() };
    let first = app.api.delete(delete.clone()).await.unwrap().into_inner();
    assert_eq!(app.api.delete(delete).await.unwrap().into_inner(), first);
    assert_eq!((app.says(ONE, "A1").await, app.version().await), ("2".into(), 6));
}

#[tokio::test]
async fn rule_60_the_first_reply_comes_back_word_for_word_with_every_kind_of_cell() {
    let mut app = App::new().await;
    let inputs = [
        ("A1", ""),
        ("A2", "=B9"),
        ("A3", "true"),
        ("A4", "=1/0"),
        ("A5", "'"),
        ("A6", "0"),
        ("A7", "=\"formula\""),
    ];
    let cells = inputs.map(|(cell, input)| CellInput { cell: cell.into(), input: input.into() });
    let request = WriteCellsRequest { cells: cells.into(), ..write("A1", "", 0, "each kind") };
    let first = app.api.write_cells(request.clone()).await.unwrap().into_inner();
    assert_eq!(app.api.write_cells(request).await.unwrap().into_inner(), first);
}

#[tokio::test]
async fn rule_60_the_length_of_an_id_and_an_id_that_was_refused() {
    let mut app = App::new().await;
    app.api.write_cells(write("A1", "1", 0, &"é".repeat(64))).await.unwrap();
    assert_eq!(
        code(app.api.write_cells(write("A1", "1", 0, &"e".repeat(65))).await),
        "BAD_REQUEST_ID"
    );
    assert_eq!(code(app.api.write_cells(write("A1", "=", 0, "again")).await), "BAD_FORMULA");
    assert_eq!(code(app.api.write_cells(write("A1", "2", 9, "again")).await), "CHANGED");
    app.api.write_cells(write("A1", "3", 0, "again")).await.unwrap();
    assert_eq!(app.says(ONE, "A1").await, "3");
    app.api.write_cells(write("A1", "4", 0, "")).await.unwrap();
    app.api.write_cells(write("A1", "5", 0, "")).await.unwrap();
    assert_eq!(app.says(ONE, "A1").await, "5");
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_60_the_same_request_many_times_at_once_is_made_once() {
    let mut app = App::new().await;
    let calls: Vec<_> = (0..30)
        .map(|_| {
            let mut caller = app.api.clone();
            let insert = InsertRequest {
                sheet_id: ONE.into(),
                lines: "1".into(),
                if_version: 0,
                request_id: "x".into(),
            };
            tokio::spawn(async move { caller.insert(insert).await.unwrap().into_inner() })
        })
        .collect();
    for call in calls {
        assert_eq!(call.await.unwrap().version, 2);
    }
    assert_eq!(app.version().await, 2);
}

#[tokio::test]
async fn rule_62_the_first_thing_that_is_wrong_is_named() {
    let mut app = App::new().await;
    let long = "x".repeat(65);
    let no_sheet = |request| WriteCellsRequest { sheet_id: "sheet_9".into(), ..request };
    assert_eq!(
        code(app.api.write_cells(no_sheet(write("", "=", 9, &long))).await),
        "BAD_REQUEST_ID"
    );
    assert_eq!(code(app.api.write_cells(no_sheet(write("", "=", 9, ""))).await), "NO_SHEET");
    assert_eq!(code(app.api.write_cells(write("", "=", 9, "")).await), "CHANGED");
    assert_eq!(code(app.write(ONE, &[("", "=")]).await), "BAD_CELL");
    assert_eq!(code(app.write(ONE, &[("A1", "="), ("", "1")]).await), "BAD_FORMULA");
    assert_eq!(code(app.write(ONE, &[("A1", "="), ("A1", "1")]).await), "BAD_FORMULA");
    assert_eq!(code(app.write(ONE, &[("A1", "1"), ("A1", "="), ("A2", "=")]).await), "BAD_CELL");
    let long = "x".repeat(5001);
    assert_eq!(code(app.write(ONE, &[("A1", &long), ("A2", "=")]).await), "BAD_TEXT");
    assert_eq!(code(app.sort(ONE, "A", &[]).await), "BAD_RANGE");
    assert_eq!(code(app.rows(ONE, "A", &[("", "")]).await), "BAD_RANGE");
    assert_eq!(code(app.rows("sheet_9", "A", &[("", "")]).await), "NO_SHEET");
    let import = |at: &str, separator, text: &str| ImportCsvRequest {
        sheet_id: ONE.into(),
        at: at.into(),
        separator,
        text: text.into(),
        ..Default::default()
    };
    assert_eq!(code(app.import(import("A", 9, "")).await), "BAD_CELL");
    assert_eq!(code(app.import(import("CV1", 0, "a,b\nc")).await), "BAD_CSV");
    assert_eq!(code(app.create(" ", &["a", "a"]).await), "BAD_NAME");
    assert_eq!(code(app.create("Small", &["a", "/"]).await), "BAD_NAME");
    let many: Vec<String> = (0..21).map(|one| one.to_string()).collect();
    let mut many: Vec<&str> = many.iter().map(String::as_str).collect();
    assert_eq!(code(app.create("Small", &many).await), "NAME_TAKEN");
    many[20] = "0";
    assert_eq!(code(app.create("New", &many).await), "NAME_TAKEN");
    for name in &many[..18] {
        app.add(BOOK, name).await.unwrap();
    }
    assert_eq!(code(app.add(BOOK, "two").await), "NAME_TAKEN");
    assert_eq!(code(app.add(BOOK, "three").await), "TOO_BIG");
}

#[tokio::test]
async fn each_code_has_its_status() {
    let mut app = App::new().await;
    let wanted = |kind, name: &str| (kind, name.to_string());
    let bad = Kind::InvalidArgument;
    assert_eq!(refusal(app.write(ONE, &[]).await), wanted(bad, "BAD_CELL"));
    assert_eq!(refusal(app.insert(ONE, "").await), wanted(bad, "BAD_RANGE"));
    assert_eq!(
        refusal(app.write(ONE, &[("A1", &"x".repeat(5001))]).await),
        wanted(bad, "BAD_TEXT")
    );
    assert_eq!(refusal(app.write(ONE, &[("A1", "=")]).await), wanted(bad, "BAD_FORMULA"));
    assert_eq!(refusal(app.sort(ONE, "A1", &[]).await), wanted(bad, "BAD_SORT"));
    assert_eq!(refusal(app.rows(ONE, "", &[("", "")]).await), wanted(bad, "BAD_FILTER"));
    let empty = ImportCsvRequest { sheet_id: ONE.into(), ..Default::default() };
    assert_eq!(refusal(app.import(empty).await), wanted(bad, "BAD_CSV"));
    assert_eq!(refusal(app.create("", &[]).await), wanted(bad, "BAD_NAME"));
    let long = write("A1", "1", 0, &"x".repeat(65));
    assert_eq!(refusal(app.api.write_cells(long).await), wanted(bad, "BAD_REQUEST_ID"));
    for id in ["sheet_9", "", "SHEET_1", "sheet_01", "1", "book_1", "sheet_99999999999999999999"] {
        assert_eq!(refusal(app.insert(id, "1").await), wanted(Kind::NotFound, "NO_SHEET"), "{id}");
    }
    for id in ["book_9", "", "Small", "sheet_1"] {
        assert_eq!(refusal(app.add(id, "x").await), wanted(Kind::NotFound, "NO_WORKBOOK"), "{id}");
    }
    let exists = Kind::AlreadyExists;
    assert_eq!(refusal(app.create("small", &[]).await), wanted(exists, "NAME_TAKEN"));
    app.api.write_cells(write("A1", "1", 0, "id")).await.unwrap();
    let used = app.api.write_cells(write("A1", "2", 0, "id")).await;
    assert_eq!(refusal(used), wanted(exists, "REQUEST_ID_USED"));
    let changed = app.api.write_cells(write("A1", "2", 1, "")).await;
    assert_eq!(refusal(changed), wanted(Kind::Aborted, "CHANGED"));
    let last = app.drop_sheet(OTHER).await;
    assert_eq!(refusal(last), wanted(Kind::FailedPrecondition, "LAST_SHEET"));
    app.write(ONE, &[("A5000", "1")]).await.unwrap();
    assert_eq!(refusal(app.insert(ONE, "1").await), wanted(Kind::ResourceExhausted, "TOO_BIG"));
}

/// Each byte of a character such as 😀 takes three in the header that carries the message, and
/// common callers drop an answer whose headers have more than 8192 bytes.
#[tokio::test]
async fn a_refusal_stays_short_enough_to_arrive_however_long_the_request() {
    let mut app = App::new().await;
    let long = "😀".repeat(20_000);
    let formula = format!("='{}'!A1", "😀".repeat(990));
    let wrong = [
        ("NO_SHEET", app.insert(&long, "1").await.err(), "ListWorkbooks gives the ids"),
        ("NO_WORKBOOK", app.add(&long, "x").await.err(), "ListWorkbooks gives the ids"),
        ("BAD_RANGE", app.insert(ONE, &long).await.err(), "columns such as C:D, up to CV"),
        ("BAD_RANGE", app.rows(ONE, &long, &[]).await.err(), "such as A2:F40, inside A1:CV5000"),
        ("BAD_FILTER", app.rows(ONE, "", &[(&long, "")]).await.err(), "a column such as C"),
        ("BAD_SORT", app.sort(ONE, "A1:B2", &[&long]).await.err(), "not a column of A1:B2"),
        ("BAD_CELL", app.write(ONE, &[(&long, "1")]).await.err(), "a cell from A1 to CV5000"),
        ("BAD_FORMULA", app.write(ONE, &[("A1", &formula)]).await.err(), "starts with ="),
    ];
    for (code, status, advice) in wrong {
        let message = status.unwrap().message().to_string();
        assert!(message.starts_with(&format!("{code}: ")) && message.ends_with(advice), "{code}");
        assert!(message.len() * 3 < 7500, "{code}: {} bytes", message.len());
    }
}

#[tokio::test]
async fn a_missing_wrong_or_revoked_key_is_refused_by_every_method() {
    let mut app = App::new().await;
    let before = app.all().await;
    let keys =
        [None, Some(""), Some("wrong"), Some("KEY-FOR-TESTS"), Some("key-for-tests2"), Some(KEY)];
    for key in keys {
        if key == Some(KEY) {
            app.happen(json!({"name": "revoke_key"})).await;
            app.load(small()).await;
        }
        let mut caller = client(&app.address, key).await;
        let wanted = (Kind::Unauthenticated, "NOT_SIGNED_IN".to_string());
        assert_eq!(refusal(caller.list_workbooks(ListWorkbooksRequest::default()).await), wanted);
        assert_eq!(refusal(caller.read_rows(ReadRowsRequest::default()).await), wanted);
        let create = CreateWorkbookRequest { request_id: "x".repeat(65), ..Default::default() };
        assert_eq!(refusal(caller.create_workbook(create).await), wanted);
        for (id, sheet) in [("", ONE), ("", "sheet_9"), (&"x".repeat(65), ONE)] {
            for (change, said) in each_change(&mut caller, sheet, BOOK, 0, id).await {
                assert!(said.starts_with("NOT_SIGNED_IN: "), "{key:?} {change}: {said}");
            }
        }
    }
    app.happen(json!({"name": "restore_key"})).await;
    assert_eq!((app.all().await, app.version().await), (before, 1));
    assert_eq!(app.changes().await, Vec::<Json>::new());
}
