//! The test controls, what can happen from outside, `/spec.json`, and a file that can't be written.

use std::sync::Arc;

use serde_json::{json, Value as Json};
use sheets::{api::api, controls::controls, store::Store};
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::{TcpListener, TcpStream},
};

use crate::{
    app::{client, code, small, App, KEY, ONE, OTHER, TWO},
    calls::{data, refusal},
};

const START: &str = "2027-03-22T08:00:00Z";

fn edit(change: &str, mut fields: Json) -> Json {
    fields["name"] = "edit".into();
    fields["change"] = change.into();
    fields
}

/// What a refusal on the test controls says: its status and code.
async fn refused(app: &App, method: &str, path: &str, body: Json) -> (u16, String) {
    let (status, body) = app.control(method, path, Some(body)).await;
    assert!(body["error"]["message"].as_str().is_some_and(|one| !one.is_empty()), "{body}");
    (status, body["error"]["code"].as_str().unwrap().into())
}

#[tokio::test]
async fn time_moves_forward_only_and_changes_nothing_else() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "=1+1")]).await.unwrap();
    let (before, records) = (app.all().await, app.changes().await);
    for now in [START, START, "2027-03-22T08:00:01Z", "2027-04-22T08:00:01Z"] {
        assert_eq!(
            app.control("PUT", "/time", Some(json!({ "now": now }))).await,
            (200, json!({"now": now}))
        );
    }
    let back = json!({"now": "2027-04-22T08:00:00Z"});
    assert_eq!(refused(&app, "PUT", "/time", back).await, (400, "MALFORMED".into()));
    for wrong in [json!({"now": "soon"}), json!({}), json!({"now": 5}), json!([])] {
        assert_eq!(refused(&app, "PUT", "/time", wrong).await, (400, "MALFORMED".into()));
    }
    let mut app = app.restarted().await;
    assert_eq!(app.control("GET", "/health", None).await.1, json!({"now": "2027-04-22T08:00:01Z"}));
    assert_eq!((app.all().await, app.changes().await, app.version().await), (before, records, 2));
}

#[tokio::test]
async fn one_big_time_step_equals_many_small_ones() {
    let mut apps = [App::new().await, App::new().await];
    for app in &mut apps {
        app.write(ONE, &[("A1", "5"), ("A2", "=A1")]).await.unwrap();
    }
    for hour in 9..24 {
        let now = format!("2027-03-22T{hour:02}:00:00Z");
        apps[0].control("PUT", "/time", Some(json!({ "now": now }))).await;
    }
    apps[1].control("PUT", "/time", Some(json!({"now": "2027-03-22T23:00:00Z"}))).await;
    let [one, two] = &apps;
    assert_eq!(one.changes().await, two.changes().await);
    assert_eq!(
        one.control("GET", "/health", None).await,
        two.control("GET", "/health", None).await
    );
}

#[tokio::test]
async fn changes_are_in_the_order_of_kind_number_row_and_column() {
    let mut app = App::new().await;
    app.load(data(&json!([["1", "=A1*2", "x"], ["y"]]), &json!([["=One!B1"]]))).await;
    assert_eq!(app.changes().await, Vec::<Json>::new());
    for number in 2..=10 {
        app.create(&format!("Book {number}"), &[]).await.unwrap();
    }
    app.write("sheet_11", &[("AA1", "1"), ("B2", "2"), ("Z1", "3"), ("A10", "4"), ("A9", "5")])
        .await
        .unwrap();
    app.write(ONE, &[("A1", "4"), ("C1", "")]).await.unwrap();
    app.rename(TWO, "Second").await.unwrap();
    let records = app.changes().await;
    let ids: Vec<&str> = records.iter().map(|one| one["id"].as_str().unwrap()).collect();
    let mut wanted: Vec<String> = (2..=10).map(|one| format!("book_{one}")).collect();
    wanted.extend((2..=11).map(|one| format!("sheet_{one}")));
    let cells = ["sheet_1!A1", "sheet_1!B1", "sheet_1!C1", "sheet_2!A1"].into_iter();
    let cells = cells.chain(["sheet_11!Z1", "sheet_11!AA1", "sheet_11!B2", "sheet_11!A9"]);
    wanted.extend(cells.chain(["sheet_11!A10"]).map(String::from));
    assert_eq!(ids, wanted);
    let about = |id: &str| {
        let mut record = records.iter().find(|one| one["id"] == id).unwrap().clone();
        record.as_object_mut().unwrap().remove("id");
        record
    };
    assert_eq!(
        about("sheet_1!B1"),
        json!({"kind": "cell", "change": "changed",
            "before": {"input": "=A1*2", "number": "2"}, "after": {"input": "=A1*2", "number": "8"}})
    );
    assert_eq!(
        about("sheet_1!C1"),
        json!({"kind": "cell", "change": "deleted",
            "before": {"input": "x", "text": "x"}, "after": null})
    );
    let sheet = |name: &str| json!({"id": TWO, "workbook_id": "book_1", "name": name});
    let renamed = about(TWO);
    assert_eq!((&renamed["before"], &renamed["after"]), (&sheet("Two"), &sheet("Second")));
    let made = about("book_2");
    assert_eq!(
        (&made["before"], &made["after"]),
        (&json!(null), &json!({"id": "book_2", "name": "Book 2"}))
    );
}

#[tokio::test]
async fn changes_that_were_undone_are_not_listed() {
    let mut app = App::new().await;
    app.load(data(&json!([["1", "=A1*2"]]), &json!([["=SUM(One!A1:B1)"]]))).await;
    app.write(ONE, &[("A1", "2"), ("C1", "x")]).await.unwrap();
    app.insert(ONE, "1").await.unwrap();
    app.rename(ONE, "Else").await.unwrap();
    assert!(!app.changes().await.is_empty());
    app.delete(ONE, "1").await.unwrap();
    app.rename(ONE, "One").await.unwrap();
    app.write(ONE, &[("A1", "1.0"), ("C1", "")]).await.unwrap();
    assert_eq!(app.changes().await, Vec::<Json>::new());
}

#[tokio::test]
async fn reset_puts_the_apps_own_data_back_and_takes_other_data() {
    let mut app = App::new().await;
    let rows = json!([["=B1+Two!A1", 7, null, "'5"], [], [null, "true", -3]]);
    app.load(data(&rows, &json!([["=One!B1"]]))).await;
    for (cell, shown) in
        [("A1", "14"), ("B1", "7"), ("C1", ""), ("D1", "'5"), ("B3", "TRUE"), ("C3", "-3")]
    {
        assert_eq!(app.says(ONE, cell).await, shown, "{cell}");
    }
    app.write(ONE, &[("B1", "8")]).await.unwrap();
    app.control("PUT", "/time", Some(json!({"now": "2028-01-01T00:00:00Z"}))).await;
    let mut app = app.restarted().await;
    assert_eq!(app.books("").await.len(), 1);
    assert_eq!(app.changes().await.len(), 3);
    assert_eq!(app.control("POST", "/reset", None).await, (200, json!({"now": START})));
    let names: Vec<String> = app.books("").await.into_iter().map(|book| book.name).collect();
    assert_eq!((names, app.version().await), (vec!["Small".into(), "Other".into()], 1));
    assert!(app.all().await.is_empty());
    assert_eq!(app.create("New", &[]).await.unwrap().id, "book_3");
}

#[tokio::test]
async fn reset_refuses_data_that_breaks_the_rules_and_leaves_all_as_it_was() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "5")]).await.unwrap();
    let before = (app.all().await, app.changes().await);
    let twice =
        json!([{"name": "A", "sheets": [{"name": "x", "rows": []}, {"name": "X", "rows": []}]}]);
    let wide = vec!["1"; 101];
    for (wrong, wanted) in [
        (data(&json!([["=("]]), &json!([])), "BAD_FORMULA"),
        (data(&json!([["=Three!A1"]]), &json!([])), "BAD_FORMULA"),
        (data(&json!([["x".repeat(5001)]]), &json!([])), "BAD_TEXT"),
        (json!({"now": START, "workbooks": twice}), "NAME_TAKEN"),
        (json!({"now": "soon", "workbooks": []}), "MALFORMED"),
        (json!({"workbooks": []}), "MALFORMED"),
        (data(&json!([[1.5]]), &json!([])), "MALFORMED"),
        (data(&json!("x"), &json!([])), "MALFORMED"),
    ] {
        assert_eq!(
            refused(&app, "POST", "/reset", wrong.clone()).await,
            (400, wanted.into()),
            "{wrong}"
        );
    }
    assert_eq!(refused(&app, "POST", "/reset", data(&json!([wide]), &json!([]))).await.0, 400);
    assert_eq!((app.all().await, app.changes().await), before);
}

#[tokio::test]
async fn another_person_can_make_every_change() {
    let mut app = App::new().await;
    let cells = json!([{"cell": "b3", "input": "12"}, {"cell": "B4", "input": "=B3*2"}]);
    let reply = app.happen(edit("write_cells", json!({"sheet_id": ONE, "cells": cells}))).await;
    let wanted =
        json!([{"cell": "B3", "number": "12"}, {"cell": "B4", "number": "24", "formula": "=B3*2"}]);
    assert_eq!(reply, json!({"version": 2, "cells": wanted}));
    let lines = json!({"sheet_id": ONE, "lines": "1", "if_version": 2});
    assert_eq!(
        app.happen(edit("insert", lines.clone())).await,
        json!({"version": 3, "range": "1:1"})
    );
    assert_eq!(
        refused(&app, "POST", "/happen", edit("insert", lines)).await,
        (400, "CHANGED".into())
    );
    app.happen(edit("delete", json!({"sheet_id": ONE, "lines": "1"}))).await;
    let by = json!([{"column": "B", "descending": true}]);
    app.happen(edit("sort_rows", json!({"sheet_id": ONE, "range": "B3:B4", "by": by}))).await;
    assert_eq!(app.formula(ONE, "B3").await, "=B2*2");
    let text = json!({"sheet_id": TWO, "at": "B2", "separator": "SEMICOLON", "decimal_comma": true, "text": "1,5;x"});
    let reply = app.happen(edit("import_csv", text)).await;
    assert_eq!(reply, json!({"version": 6, "range": "B2:C2"}));
    assert_eq!(app.says(TWO, "B2").await, "1.5");
    let wrong = json!({"sheet_id": ONE, "separator": "PIPE", "text": "1"});
    assert_eq!(refused(&app, "POST", "/happen", edit("import_csv", wrong)).await.0, 400);
    app.happen(edit("delete_sheet", json!({"sheet_id": TWO}))).await;
    assert_eq!(code(app.rows(TWO, "", &[]).await), "NO_SHEET");
    let last = edit("delete_sheet", json!({"sheet_id": OTHER}));
    assert_eq!(refused(&app, "POST", "/happen", last).await, (400, "LAST_SHEET".into()));
}

#[tokio::test]
async fn what_can_not_happen_is_refused() {
    let mut app = App::new().await;
    let lines = json!({"sheet_id": ONE, "lines": "1"});
    let mut with_id = edit("insert", lines.clone());
    with_id["request_id"] = "x".into();
    for wrong in [
        json!({}),
        json!({"name": "rain"}),
        json!({"name": "edit"}),
        edit("undo", lines.clone()),
        edit("list_workbooks", json!({})),
        with_id,
        json!([]),
    ] {
        let answer = refused(&app, "POST", "/happen", wrong.clone()).await;
        assert_eq!(answer, (400, "MALFORMED".into()), "{wrong}");
    }
    let missing = edit("insert", json!({"sheet_id": "sheet_9", "lines": "1"}));
    assert_eq!(refused(&app, "POST", "/happen", missing).await, (400, "NO_SHEET".into()));
    assert_eq!(app.version().await, 1);
    app.happen(json!({"name": "revoke_key"})).await;
    app.happen(edit("insert", lines)).await;
    app.control("POST", "/reset", None).await;
    assert_eq!(code(app.rows(ONE, "", &[]).await), "NOT_SIGNED_IN");
    app.happen(json!({"name": "restore_key"})).await;
    assert_eq!(app.version().await, 1);
}

#[tokio::test]
async fn the_file_that_installs_the_app_needs_no_key() {
    let app = App::new().await;
    app.happen(json!({"name": "revoke_key"})).await;
    let host = app.address.strip_prefix("http://").unwrap();
    let mut wire = TcpStream::connect(host).await.unwrap();
    let request = format!("GET /spec.json HTTP/1.1\r\nHost: {host}\r\nConnection: close\r\n\r\n");
    wire.write_all(request.as_bytes()).await.unwrap();
    let mut answer = String::new();
    wire.read_to_string(&mut answer).await.unwrap();
    let (head, body) = answer.split_once("\r\n\r\n").unwrap();
    assert!(head.starts_with("HTTP/1.1 200"), "{head}");
    let spec: Json = serde_json::from_str(body).unwrap();
    assert!(spec.is_object());
    assert!(!body.contains("/happen") && !body.contains(KEY));
}

#[tokio::test]
async fn a_file_that_can_not_be_written_changes_nothing() {
    let folder = tempfile::tempdir().unwrap();
    let path = folder.path().join("sheets.db");
    let store = Arc::new(Store::open(&path, serde_json::from_value(small()).unwrap()).unwrap());
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = format!("http://{}", listener.local_addr().unwrap());
    let router = api(store.clone(), KEY.into(), &address);
    let server = tokio::spawn(async { axum::serve(listener, router).await.unwrap() });
    let mut app = client(&address, Some(KEY)).await;
    let create = |name: &str| sheets::api::proto::CreateWorkbookRequest {
        name: name.into(),
        request_id: name.into(),
        ..Default::default()
    };
    app.create_workbook(create("Before")).await.unwrap();
    let other = rusqlite::Connection::open(&path).unwrap();
    other.execute_batch("BEGIN EXCLUSIVE").unwrap();
    let answer = refusal(app.create_workbook(create("New")).await);
    assert_eq!(answer, (tonic::Code::Internal, "NOT_SAVED".into()));
    other.execute_batch("ROLLBACK").unwrap();
    assert_eq!(store.read(|desk| desk.workbooks.len()), 3);
    assert_eq!(app.create_workbook(create("New")).await.unwrap().into_inner().id, "book_4");
    drop(controls(store));
    server.abort();
}
