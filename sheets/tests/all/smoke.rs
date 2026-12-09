//! The app stands up: each method once, the key, the test controls, and a restart.

use serde_json::json;
use sheets::api::proto::{
    AddSheetRequest, CreateWorkbookRequest, DeleteRequest, DeleteSheetRequest, ImportCsvRequest,
    InsertRequest, ListWorkbooksRequest, RenameSheetRequest, SortColumn, SortRowsRequest,
};

use crate::app::{client, code, small, App, ONE, OTHER, TWO};

#[tokio::test]
async fn each_method_works_once() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "3"), ("A2", "1.50"), ("A3", "=SUM(A1:A2)")]).await.unwrap();
    app.write(TWO, &[("A1", "=One!A3*2")]).await.unwrap();
    assert_eq!(app.shown(TWO, "A1").await, "9");

    let insert = InsertRequest { sheet_id: ONE.into(), lines: "2".into(), ..Default::default() };
    assert_eq!(app.api.insert(insert).await.unwrap().into_inner().range, "2:2");
    assert_eq!(app.formula(ONE, "A4").await, "=SUM(A1:A3)");
    let delete = DeleteRequest { sheet_id: ONE.into(), lines: "2".into(), ..Default::default() };
    app.api.delete(delete).await.unwrap();

    let by = vec![SortColumn { column: "A".into(), descending: false }];
    let range = "A1:A2".into();
    let sort = SortRowsRequest { sheet_id: ONE.into(), range, by, ..Default::default() };
    app.api.sort_rows(sort).await.unwrap();
    assert_eq!(app.shown(ONE, "A1").await, "1.5");
    assert_eq!(app.rows(ONE, "", &[("A", ">=3")]).await.unwrap().len(), 2);

    let text = "What,Cents\nTrain,1250\n".into();
    let import = ImportCsvRequest { sheet_id: OTHER.into(), text, ..Default::default() };
    assert_eq!(app.api.import_csv(import).await.unwrap().into_inner().range, "A1:B2");

    let create = CreateWorkbookRequest { name: "New".into(), ..Default::default() };
    let made = app.api.create_workbook(create).await.unwrap().into_inner();
    assert_eq!((made.id.as_str(), made.sheets[0].name.as_str()), ("book_3", "Sheet1"));
    let add = AddSheetRequest { workbook_id: made.id, name: "More".into(), ..Default::default() };
    let more = app.api.add_sheet(add).await.unwrap().into_inner();
    assert_eq!((more.version, more.sheets[1].id.as_str()), (2, "sheet_5"));

    let name = "First one".into();
    let rename = RenameSheetRequest { sheet_id: ONE.into(), name, ..Default::default() };
    app.api.rename_sheet(rename).await.unwrap();
    assert_eq!(app.formula(TWO, "A1").await, "='First one'!A3*2");
    let delete = DeleteSheetRequest { sheet_id: ONE.into(), ..Default::default() };
    app.api.delete_sheet(delete).await.unwrap();
    assert_eq!(app.shown(TWO, "A1").await, "#REF!");

    let mut app = app.restarted().await;
    let listed = app.api.list_workbooks(ListWorkbooksRequest::default()).await.unwrap();
    assert_eq!(listed.into_inner().workbooks.len(), 3);
    assert_eq!(app.formula(TWO, "A1").await, "=#REF!*2");
}

#[tokio::test]
async fn only_the_working_key_is_let_in() {
    let mut app = App::new().await;
    for key in [None, Some("wrong"), Some("")] {
        let mut other = client(&app.address, key).await;
        assert_eq!(
            code(other.list_workbooks(ListWorkbooksRequest::default()).await),
            "NOT_SIGNED_IN"
        );
    }
    app.happen(json!({"name": "revoke_key"})).await;
    assert_eq!(code(app.rows(ONE, "", &[]).await), "NOT_SIGNED_IN");
    let mut app = app.restarted().await;
    assert_eq!(code(app.rows(ONE, "", &[]).await), "NOT_SIGNED_IN");
    app.happen(json!({"name": "restore_key"})).await;
    assert!(app.rows(ONE, "", &[]).await.is_ok());
}

#[tokio::test]
async fn the_controls_reset_move_the_time_and_tell_what_changed() {
    let mut app = App::new().await;
    app.write(ONE, &[("B1", "=A1+1")]).await.unwrap();
    let cells = json!([{"cell": "A1", "input": "'5"}]);
    let edit = json!({"name": "edit", "change": "write_cells", "sheet_id": ONE, "cells": cells});
    let seen = app.happen(edit).await;
    assert_eq!(seen, json!({"version": 3, "cells": [{"cell": "A1", "text": "5"}]}));
    let added = |id: &str, after| json!({"kind": "cell", "id": id, "change": "added", "before": null, "after": after});
    let wanted = [
        added("sheet_1!A1", json!({"input": "'5", "text": "5"})),
        added("sheet_1!B1", json!({"input": "=A1+1", "error": "#VALUE!"})),
    ];
    assert_eq!(app.changes().await, wanted);

    let later = json!({"now": "2027-03-23T08:00:00Z"});
    assert_eq!(app.control("PUT", "/time", Some(later.clone())).await, (200, later));
    let earlier = json!({"now": "2027-03-22T08:00:00Z"});
    assert_eq!(app.control("PUT", "/time", Some(earlier.clone())).await.0, 400);
    assert_eq!(app.control("POST", "/reset", None).await, (200, earlier.clone()));
    assert_eq!(app.changes().await, Vec::<serde_json::Value>::new());
    assert_eq!(app.control("POST", "/reset", Some(small())).await, (200, earlier.clone()));
    assert_eq!(app.control("GET", "/health", None).await, (200, earlier));
}

#[tokio::test]
async fn another_person_can_make_every_change() {
    let app = App::new().await;
    let cells = json!([{"cell": "A1", "input": "2"}, {"cell": "A2", "input": "1"}]);
    for (method, fields, reply) in [
        ("write_cells", json!({"sheet_id": ONE, "cells": cells}), json!({"version": 2})),
        ("insert", json!({"sheet_id": ONE, "lines": "7:5"}), json!({"version": 3, "range": "5:7"})),
        ("delete", json!({"sheet_id": ONE, "lines": "D:C"}), json!({"version": 4, "range": "C:D"})),
        (
            "sort_rows",
            json!({"sheet_id": ONE, "range": "A1:A2", "by": [{"column": "A"}]}),
            json!({"version": 5, "range": "A1:A2"}),
        ),
        (
            "import_csv",
            json!({"sheet_id": TWO, "text": "1;2", "separator": "SEMICOLON"}),
            json!({"version": 6, "range": "A1:B1"}),
        ),
        ("create_workbook", json!({"name": "New"}), json!({"id": "book_3", "name": "New"})),
        ("add_sheet", json!({"workbook_id": "book_1", "name": "More"}), json!({"version": 7})),
        ("rename_sheet", json!({"sheet_id": ONE, "name": "First"}), json!({"version": 8})),
        ("delete_sheet", json!({"sheet_id": TWO}), json!({"version": 9})),
    ] {
        let change = json!({ method: fields });
        let seen = app.happen(json!({"name": "edit", "change": change})).await;
        for (name, wanted) in reply.as_object().unwrap() {
            assert_eq!(&seen[name], wanted, "{method} {seen}");
        }
    }
    let changes = app.changes().await;
    let names: Vec<_> = changes.iter().map(|one| one["after"]["name"].as_str()).collect();
    assert_eq!(names[..4], [Some("New"), Some("First"), None, Some("New").map(|_| "Sheet1")]);
    for wrong in [
        json!({"name": "edit", "change": {}}),
        json!({"name": "edit", "change": {"undo": {}}}),
        json!({"name": "edit", "change": {"insert": {"sheet_id": ONE, "lines": "1"}}, "lines": "1"}),
        json!({"name": "edit", "change": {"insert": {"sheet_id": ONE, "lines": "1", "request_id": "x"}}}),
    ] {
        let (status, body) = app.control("POST", "/happen", Some(wrong)).await;
        assert_eq!((status, body["error"]["code"].as_str()), (400, Some("MALFORMED")), "{body}");
    }
}
