//! The app's own starting data, as RULES.md describes it.

use serde_json::{json, Value as Json};

use crate::{
    app::App,
    calls::said,
    model::value::{digits, read, rounded, Value, UNIT},
};

fn given() -> Json {
    serde_json::from_str(include_str!("../../data/sheets.json")).unwrap()
}

async fn app() -> App {
    let app = App::new().await;
    app.load(given()).await;
    app
}

/// The id of a sheet by the names of its workbook and itself.
async fn sheet(app: &mut App, book: &str, name: &str) -> String {
    let sheets = app.books(book).await.remove(0).sheets;
    sheets.into_iter().find(|one| one.name == name).unwrap().id
}

fn units(text: &str) -> i128 {
    match read(text) {
        Value::Number(units) => units,
        other => panic!("{other:?} is no number"),
    }
}

#[tokio::test]
async fn the_starting_data_has_six_workbooks_of_several_sheets() {
    let mut app = app().await;
    assert_eq!(app.control("GET", "/health", None).await.1, json!({"now": "2027-03-22T08:00:00Z"}));
    let books = app.books("").await;
    assert_eq!(books.len(), 6);
    for book in &books {
        assert!(book.sheets.len() > 1 && book.version == 1, "{}", book.name);
    }
    for name in [
        "expenses 2027",
        "expenses 2026",
        "team offsite budget",
        "compass 2.0",
        "sales by customer and month",
        "household budget",
    ] {
        assert_eq!(app.books(name).await.len(), 1, "{name}");
    }
    let sales = sheet(&mut app, "sales", "Sales").await;
    let rows = app.rows(&sales, "", &[]).await.unwrap().len();
    assert!((380..=420).contains(&rows), "{rows}");
    assert_eq!(app.changes().await, Vec::<Json>::new());
}

#[tokio::test]
async fn each_workbook_of_the_starting_data_has_formulas_across_its_sheets() {
    let mut app = app().await;
    let mut without = Vec::new();
    for book in app.books("").await {
        let mut across = false;
        for sheet in &book.sheets {
            let rows = app.rows(&sheet.id, "", &[]).await.unwrap();
            across |= rows.iter().flat_map(|row| &row.cells).any(|cell| cell.formula.contains('!'));
        }
        if !across {
            without.push(book.name);
        }
    }
    assert_eq!(without, Vec::<String>::new());
}

#[tokio::test]
async fn the_starting_data_has_its_two_mistakes() {
    let mut app = app().await;
    let lines = sheet(&mut app, "Expenses 2027", "Lines").await;
    let summary = sheet(&mut app, "Expenses 2027", "Summary").await;
    let amounts = app.rows(&lines, "G2:G5000", &[]).await.unwrap();
    let amounts: Vec<i128> = amounts.iter().map(|row| units(&said(&row.cells[0]))).collect();
    let (last, others) = amounts.split_last().unwrap();
    assert!(*last != 0);
    let all = app.rows(&summary, "", &[("A", "All lines")]).await.unwrap();
    assert_eq!(said(&all[0].cells[1]), digits(others.iter().sum()));

    let budget = sheet(&mut app, "Compass", "Budget").await;
    let shoot = app.rows(&budget, "", &[("C", "1,200")]).await.unwrap();
    assert_eq!((shoot.len(), said(&shoot[0].cells[2]).as_str()), (1, "'1,200"));
    let planned = app.rows(&budget, "", &[("A", "All")]).await.unwrap();
    assert_eq!(said(&planned[0].cells[1]), "4725");
}

/// The sales of each month and customer, added up here from the seats and prices in the file.
#[tokio::test]
async fn the_sums_of_the_starting_data_are_right() {
    let mut app = app().await;
    let text = |one: &Json| one.as_str().map_or_else(|| one.to_string(), String::from);
    let data = given();
    let rows = data["workbooks"][4]["sheets"][0]["rows"].as_array().unwrap();
    let sum = |column: usize, name: &str| -> String {
        let fits = rows[1..].iter().filter(|row| text(&row[column]).to_lowercase() == name);
        digits(fits.map(|row| rounded(units(&text(&row[4])) * units(&text(&row[5])), UNIT)).sum())
    };
    for (name, column, shown, count) in [("By customer", 1, 2, 28), ("By month", 0, 1, 15)] {
        let sheet = sheet(&mut app, "sales", name).await;
        let rows = app.rows(&sheet, "A2:C5000", &[("A", "<>All")]).await.unwrap();
        assert_eq!(rows.len(), count);
        for row in rows {
            let name = said(&row.cells[0]);
            let wanted = sum(column, &name[1..].to_lowercase());
            assert_eq!(said(&row.cells[shown]), wanted, "{name}");
        }
    }
}

#[tokio::test]
async fn the_starting_data_survives_being_written_again_and_a_restart() {
    let mut app = app().await;
    let before = app.all().await;
    let mut app = {
        let data = given();
        for (book, listed) in data["workbooks"].as_array().unwrap().iter().zip(app.books("").await)
        {
            let sheets = listed.sheets.iter().map(|one| one.id.clone()).rev();
            for (id, sheet) in sheets.zip(book["sheets"].as_array().unwrap().iter().rev()) {
                app.insert(&id, "2:3").await.unwrap();
                app.delete(&id, "2:3").await.unwrap();
                assert!(sheet["rows"].is_array());
            }
        }
        assert_eq!(app.changes().await, Vec::<Json>::new());
        app.restarted().await
    };
    assert_eq!(app.all().await, before);
}
