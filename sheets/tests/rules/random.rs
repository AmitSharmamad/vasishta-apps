//! Thousands of random actions from fixed seeds, each compared with the model.

use std::collections::BTreeMap;

use serde_json::{json, Value as Json};
use sheets::api::proto::{CellInput, Filter, ImportCsvRequest, WriteCellsRequest};

use crate::{
    app::App,
    calls::{data, whole_record},
    model::{
        expression::{column, sheet_name, Area, End, Expression, Hand, COLUMN, LAST, ROW},
        sheet::{Act, Book, Content},
        sums::values,
        value::{fits, read, Value, UNIT},
    },
};

/// Numbers that look random and are the same for the same seed.
struct Chance(u64);

impl Chance {
    fn below(&mut self, limit: usize) -> usize {
        self.0 = self.0.wrapping_add(0x9e37_79b9_7f4a_7c15);
        let mut mixed = (self.0 ^ (self.0 >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
        mixed = (mixed ^ (mixed >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);
        usize::try_from((mixed ^ (mixed >> 31)) >> 8).unwrap() % limit
    }

    fn one<T: Clone>(&mut self, of: &[T]) -> T {
        of[self.below(of.len())].clone()
    }

    fn once_in(&mut self, times: usize) -> bool {
        self.below(times) == 0
    }
}

/// Writes formulas with spaces, small letters and extra zeros wherever the rules allow them.
impl Hand for Chance {
    fn gap(&mut self) -> String {
        self.one(&["", "", "", "", "", "", "", " ", "\t", "\r\n"]).into()
    }

    fn word(&mut self, word: &str) -> String {
        let change = |one: char, low: bool| if low { one.to_ascii_lowercase() } else { one };
        word.chars().map(|one| change(one, self.once_in(3))).collect()
    }

    fn number(&mut self, units: i128) -> String {
        let mut text = crate::model::value::digits(units);
        if self.once_in(4) && !text.contains('.') {
            text.push_str(".00");
        }
        text
    }

    fn turned(&mut self) -> bool {
        self.once_in(3)
    }
}

/// Where the cells and references of a test lie.
struct Field {
    rows: Vec<u32>,
    columns: Vec<u32>,
    sheets: Vec<u32>,
}

impl Field {
    fn end(chance: &mut Chance, of: &[u32]) -> End {
        End { at: chance.one(of), fixed: chance.once_in(4) }
    }

    fn area(&self, chance: &mut Chance, range: bool) -> Expression {
        let from = [Self::end(chance, &self.rows), Self::end(chance, &self.columns)];
        let mut to = from;
        if range {
            to = [Self::end(chance, &self.rows), Self::end(chance, &self.columns)];
        }
        let sheet = if chance.once_in(2) { None } else { Some(chance.one(&self.sheets)) };
        Expression::Area(Area { sheet, range, from, to }.ordered())
    }

    fn leaf(&self, chance: &mut Chance) -> Expression {
        let texts =
            ["a", "B", "", "5", "é\"x", ">=3", "<>", "=", "<b", "<>5", "<true", "TRUE", " "];
        match chance.below(12) {
            0..=5 => self.area(chance, false),
            6..=8 => Expression::Number(number(chance)),
            9 => Expression::Text(chance.one(&texts).into()),
            10 => Expression::Truth(chance.once_in(2)),
            _ => chance.one(&[Expression::Word("wOrd".into()), Expression::Lost]),
        }
    }

    fn formula(&self, chance: &mut Chance, depth: usize) -> Expression {
        if depth == 0 || chance.once_in(5) {
            return self.leaf(chance);
        }
        match chance.below(10) {
            0..=3 => {
                let signs = ["+", "-", "*", "/", "&", "=", "<>", "<", "<=", ">", ">="];
                let sign = chance.one(&signs);
                let strength =
                    Expression::Pair(Expression::Lost.into(), sign, Expression::Lost.into())
                        .strength();
                let one = self.formula(chance, depth - 1).at_least(strength);
                let two = self.formula(chance, depth - 1).at_least(strength + 1);
                Expression::Pair(one.into(), sign, two.into())
            }
            4 => Expression::Minus(self.formula(chance, depth - 1).at_least(5).into()),
            5 => Expression::Group(self.formula(chance, depth - 1).into()),
            6 => {
                let count = 2 + chance.below(2);
                let given = (0..count).map(|_| self.formula(chance, depth - 1)).collect();
                Expression::Call("IF".into(), given)
            }
            7 => {
                let mut given = vec![self.area(chance, true), self.formula(chance, depth - 1)];
                if chance.once_in(2) {
                    given.push(self.other(chance, &given[0]));
                }
                Expression::Call("SUMIF".into(), given)
            }
            _ => {
                let names = ["SUM", "AVERAGE", "COUNT", "MIN", "MAX", "SUM", "OtherFn"];
                let name = chance.one(&names).into();
                let mut given = Vec::new();
                for _ in 0..=chance.below(3) {
                    let range = chance.once_in(2);
                    given.push(if range {
                        self.area(chance, true)
                    } else {
                        self.formula(chance, depth - 1)
                    });
                }
                Expression::Call(name, given)
            }
        }
    }

    /// A second range for `SUMIF`, mostly beside the first and of the same size.
    fn other(&self, chance: &mut Chance, first: &Expression) -> Expression {
        match first {
            Expression::Area(area) if !chance.once_in(4) && area.to[COLUMN].at < LAST[COLUMN] => {
                let mut area = area.clone();
                area.from[COLUMN].at += 1;
                area.to[COLUMN].at += 1;
                Expression::Area(area)
            }
            _ => self.area(chance, true),
        }
    }

    fn place(&self, chance: &mut Chance) -> (u32, u32) {
        (chance.one(&self.rows), chance.one(&self.columns))
    }
}

/// A number that is not below zero, often one near a limit.
fn number(chance: &mut Chance) -> i128 {
    let largest = 100_000_000_000 * UNIT - 1;
    let known = [0, UNIT, 2 * UNIT, 3 * UNIT, UNIT / 10, UNIT / 2, 1, 3, largest, largest / 2];
    match chance.below(4) {
        0..=2 => chance.one(&known),
        _ => i128::try_from(chance.below(usize::MAX)).unwrap() % (largest + 1),
    }
}

/// An input and what it means.
fn input(chance: &mut Chance, field: &Field, book: &Book) -> (String, Content) {
    let plain =
        ["5", "-3", "0.25", "3", "a", "B", "true", "FALSE", "2027-04-07", "1,200", "=x", "", " "];
    if chance.once_in(2) {
        let text = chance.one(&plain);
        return match text {
            "" => (String::new(), Content::Value(Value::Empty)),
            "=x" => ("'=x".into(), Content::Value(Value::Text("=x".into()))),
            _ if chance.once_in(6) => {
                (format!("'{text}"), Content::Value(Value::Text(text.into())))
            }
            _ => (text.into(), Content::Value(read(text))),
        };
    }
    loop {
        let formula = field.formula(chance, 3);
        let written = format!("={}", formula.written(&|id| sheet_name(&book.name(id)), chance));
        if written.chars().count() <= 1000 {
            return (written, Content::Formula(formula));
        }
    }
}

/// One change, for the model and as the fields of its message.
struct Step {
    sheet: u32,
    act: Act,
    change: &'static str,
    fields: Json,
}

fn cell_name((row, side): (u32, u32)) -> String {
    format!("{}{row}", column(side))
}

fn write(chance: &mut Chance, field: &Field, book: &Book) -> (Act, Json) {
    let mut cells = BTreeMap::new();
    for _ in 0..=chance.below(6) {
        cells.insert(field.place(chance), input(chance, field, book));
    }
    let sent: Vec<Json> = cells
        .iter()
        .map(|(at, (input, _))| json!({"cell": cell_name(*at), "input": input}))
        .collect();
    let cells = cells.into_iter().map(|(at, (_, content))| (at, content)).collect();
    (Act::Write(cells), json!({"cells": sent}))
}

fn import(chance: &mut Chance) -> (Act, Json) {
    let known = [("5", "5"), ("\"1,234.50\"", "1234.5"), ("=A1", "=A1"), ("\"a\nb\"", "a\nb")];
    let more = [("true", "true"), ("", ""), ("'5", "'5"), ("01", "01"), ("x\"y", "x\"y")];
    let all: Vec<(&str, &str)> = known.into_iter().chain(more).collect();
    let (height, width) = (1 + chance.below(3), 1 + chance.below(3));
    let at =
        (1 + u32::try_from(chance.below(4)).unwrap(), 1 + u32::try_from(chance.below(3)).unwrap());
    let (mut cells, mut text) = (Vec::new(), String::new());
    for row in 0..height {
        let mut line = Vec::new();
        for side in 0..width {
            let (mut field, meaning) = chance.one(&all);
            if field.is_empty() {
                field = "\"\"";
            }
            line.push(field);
            let meaning = if meaning.is_empty() { Value::Empty } else { read(meaning) };
            let place = (at.0 + u32::try_from(row).unwrap(), at.1 + u32::try_from(side).unwrap());
            cells.push((place, Content::Value(meaning)));
        }
        text += &line.join(",");
        text += chance.one(&["\n", "\r\n", "\n\n"]);
    }
    (Act::Write(cells), json!({"at": cell_name(at), "separator": "COMMA", "text": text}))
}

fn lines(chance: &mut Chance) -> (usize, u32, u32, Json) {
    let axis = if chance.once_in(3) { COLUMN } else { ROW };
    let near = u32::try_from(chance.below(6)).unwrap() + 1;
    let first = if chance.once_in(8) { LAST[axis] - near } else { near };
    let last = first + u32::try_from(chance.below(if axis == ROW { 3 } else { 2 })).unwrap();
    let last = last.min(LAST[axis]);
    let name = |at: u32| if axis == ROW { at.to_string() } else { column(at) };
    let single = first == last && chance.once_in(2);
    let lines = if single { name(first) } else { format!("{}:{}", name(first), name(last)) };
    (axis, first, last, json!({ "lines": lines }))
}

fn sort(chance: &mut Chance) -> (Act, Json) {
    let first = chance.one(&[1, 2, 3, 4996]);
    let rows = (first, first + 1 + u32::try_from(chance.below(4)).unwrap());
    let from = 1 + u32::try_from(chance.below(2)).unwrap();
    let columns = (from, from + 1 + u32::try_from(chance.below(3)).unwrap());
    let mut by = vec![(from, chance.once_in(2))];
    if chance.once_in(2) {
        by.insert(0, (from + 1, chance.once_in(2)));
    }
    let sent: Vec<Json> =
        by.iter().map(|(at, down)| json!({"column": column(*at), "descending": down})).collect();
    let range = format!("{}:{}", cell_name((rows.0, columns.0)), cell_name((rows.1, columns.1)));
    (Act::Sort { rows, columns, by }, json!({"range": range, "by": sent}))
}

fn step(chance: &mut Chance, book: &Book) -> Step {
    let field = Field {
        rows: vec![1, 2, 3, 4, 5, 6, 1, 2, 3, 4, 5, 6, 4999, 5000],
        columns: vec![1, 2, 3, 4, 1, 2, 3, 4, 1, 2, 3, 4, 100],
        sheets: book.sheets.iter().map(|one| one.id).collect(),
    };
    let sheet = if chance.once_in(40) { 999 } else { chance.one(&field.sheets) };
    let names = ["One", "Two", "two", "Other name", "Q1", "Été", "x_1", "A-b"];
    let (act, method, mut fields) = match chance.below(24) {
        0..=11 => {
            let (act, fields) = write(chance, &field, book);
            (act, "write_cells", fields)
        }
        12..=14 => {
            let (axis, first, last, fields) = lines(chance);
            (Act::Insert { axis, first, last }, "insert", fields)
        }
        15..=16 => {
            let (axis, first, last, fields) = lines(chance);
            (Act::Delete { axis, first, last }, "delete", fields)
        }
        17..=19 => {
            let (act, fields) = sort(chance);
            (act, "sort_rows", fields)
        }
        20 => {
            let (act, fields) = import(chance);
            (act, "import_csv", fields)
        }
        21 => {
            let name = chance.one(&names);
            (Act::Rename(name.into()), "rename_sheet", json!({ "name": name }))
        }
        22 => {
            let name = chance.one(&names);
            let fields = json!({"name": name, "workbook_id": "book_1"});
            let sheet = field.sheets[0];
            return Step { sheet, act: Act::Add(name.into()), change: "add_sheet", fields };
        }
        _ => (Act::Drop, "delete_sheet", json!({})),
    };
    fields["sheet_id"] = format!("sheet_{sheet}").into();
    Step { sheet, act, change: method, fields }
}

/// Sends a step through gRPC where it has a short way, and gives the code of a refusal.
async fn send(app: &mut App, step: &Step) -> Result<(), String> {
    let text = |name: &str| step.fields[name].as_str().unwrap_or_default().to_string();
    let sheet = text("sheet_id");
    let answer = match step.change {
        "insert" => app.insert(&sheet, &text("lines")).await.map(drop),
        "delete" => app.delete(&sheet, &text("lines")).await.map(drop),
        "rename_sheet" => app.rename(&sheet, &text("name")).await.map(drop),
        "add_sheet" => app.add("book_1", &text("name")).await.map(drop),
        "delete_sheet" => app.drop_sheet(&sheet).await.map(drop),
        "import_csv" => {
            let (at, text) = (text("at"), text("text"));
            let request = ImportCsvRequest { sheet_id: sheet, at, text, ..Default::default() };
            app.import(request).await.map(drop)
        }
        "write_cells" => {
            let part = |one: &Json, name: &str| one[name].as_str().unwrap().to_string();
            let cells = step.fields["cells"].as_array().unwrap().iter();
            let cells = cells
                .map(|one| CellInput { cell: part(one, "cell"), input: part(one, "input") })
                .collect();
            let request = WriteCellsRequest { sheet_id: sheet, cells, ..Default::default() };
            app.api.write_cells(request).await.map(drop)
        }
        _ => {
            let by: Vec<String> = step.fields["by"]
                .as_array()
                .unwrap()
                .iter()
                .map(|one| {
                    let sign = if one["descending"] == json!(true) { "-" } else { "" };
                    format!("{sign}{}", one["column"].as_str().unwrap())
                })
                .collect();
            let by: Vec<&str> = by.iter().map(String::as_str).collect();
            app.sort(&sheet, &text("range"), &by).await.map(drop)
        }
    };
    answer.map_err(|status| status.message().split(": ").next().unwrap().into())
}

/// Sends a step as another person's, through the test controls.
async fn send_outside(app: &App, step: &Step) -> Result<(), String> {
    let mut body = step.fields.clone();
    body["name"] = "edit".into();
    body["change"] = step.change.into();
    // `name` is taken by the event itself, so a change with a name of its own can't come this way.
    let (status, answer) = app.control("POST", "/happen", Some(body)).await;
    if status == 200 {
        return Ok(());
    }
    Err(answer["error"]["code"].as_str().unwrap().into())
}

/// What differs, so that a failure can be read.
fn compare(app: &BTreeMap<String, String>, model: &BTreeMap<String, String>, after: &str) {
    let keys = app.keys().chain(model.keys());
    let wrong: Vec<String> = keys
        .filter(|id| app.get(*id) != model.get(*id))
        .map(|id| format!("{id}: wanted {:?}, got {:?}", model.get(id), app.get(id)))
        .collect();
    assert!(wrong.is_empty(), "after {after}\n{}", wrong.join("\n"));
}

/// The data both start from, with plain values and one formula across the sheets.
async fn start(app: &App) -> Book {
    let one = [["5", "a", "2"], ["3", "true", "0.5"], ["5", "B", "7"]];
    app.load(data(&json!(one), &json!([["=SUM(One!A1:C3)"]]))).await;
    let mut book = Book::new(&["One", "Two"]);
    for (row, inputs) in (1..).zip(one) {
        for (side, input) in (1..).zip(inputs) {
            book.sheets[0].cells.insert((row, side), Content::Value(read(input)));
        }
    }
    let end = |at| End { at, fixed: false };
    let (from, to) = ([end(1), end(1)], [end(3), end(3)]);
    let area = Expression::Area(Area { sheet: Some(1), range: true, from, to });
    let sum = Expression::Call("SUM".into(), vec![area]);
    book.sheets[1].cells.insert((1, 1), Content::Formula(sum));
    book
}

/// `GET /changes` applied to the starting data gives the data as it is.
async fn check_changes(app: &App, from: &BTreeMap<String, String>, now: &BTreeMap<String, String>) {
    let mut built = from.clone();
    for record in app.changes().await.iter().filter(|one| one["kind"] == "cell") {
        let id = record["id"].as_str().unwrap().to_string();
        assert_ne!(record["before"], record["after"], "{id}");
        let before = (!record["before"].is_null()).then(|| whole_record(&record["before"]));
        assert_eq!(built.get(&id), before.as_ref(), "{id}");
        if record["after"].is_null() {
            built.remove(&id);
        } else {
            built.insert(id, whole_record(&record["after"]));
        }
    }
    compare(&built, now, "applying the changes");
}

/// Writes one cell's own input again, which must change nothing but the version.
async fn write_again(app: &mut App, chance: &mut Chance, book: &mut Book) {
    let records = app.changes().await;
    let cells: Vec<&Json> =
        records.iter().filter(|one| one["kind"] == "cell" && !one["after"].is_null()).collect();
    if cells.is_empty() {
        return;
    }
    let record = chance.one(&cells);
    let input = record["after"]["input"].as_str().unwrap();
    if input.chars().count() > 1000 {
        return;
    }
    let (sheet, cell) = record["id"].as_str().unwrap().split_once('!').unwrap();
    app.write(sheet, &[(cell, input)]).await.unwrap_or_else(|fault| panic!("{record}: {fault}"));
    book.version += 1;
    compare(&app.all().await, &book.all(), &format!("writing again {record}"));
}

async fn wander(seed: u64, steps: usize) -> (App, usize) {
    let mut chance = Chance(seed);
    let mut app = App::new().await;
    let mut book = start(&app).await;
    let first = app.all().await;
    let mut refused = 0;
    for number in 0..steps {
        let step = step(&mut chance, &book);
        let named = matches!(step.change, "rename_sheet" | "add_sheet");
        let outside = !named && chance.once_in(4);
        let answer =
            if outside { send_outside(&app, &step).await } else { send(&mut app, &step).await };
        let wanted = book.act(step.sheet, &step.act);
        let told = format!("step {number} of seed {seed}: {} {}", step.change, step.fields);
        assert_eq!(answer, wanted.map_err(String::from), "{told}");
        refused += usize::from(wanted.is_err());
        compare(&app.all().await, &book.all(), &told);
        let listed = app.books("").await.remove(0);
        assert_eq!(listed.version, book.version, "{told}");
        let sheets: Vec<(String, String)> =
            listed.sheets.into_iter().map(|one| (one.id, one.name)).collect();
        let wanted: Vec<(String, String)> =
            book.sheets.iter().map(|one| (format!("sheet_{}", one.id), one.name.clone())).collect();
        assert_eq!(sheets, wanted, "{told}");
        if number % 5 == 0 {
            write_again(&mut app, &mut chance, &mut book).await;
        }
        if number % 10 == 0 {
            check_changes(&app, &first, &book.all()).await;
        }
        if number % 100 == 99 {
            app = app.restarted().await;
            compare(&app.all().await, &book.all(), "a restart");
        }
    }
    (app, refused)
}

#[tokio::test]
async fn random_changes_give_what_the_model_gives() {
    for seed in 1..=8 {
        let (_, refused) = wander(seed, 500).await;
        assert!(refused > 10);
    }
}

#[tokio::test]
async fn the_same_actions_give_the_same_data() {
    let (mut one, _) = wander(77, 150).await;
    let (mut two, _) = wander(77, 150).await;
    assert_eq!(one.changes().await, two.changes().await);
    assert_eq!(one.books("").await, two.books("").await);
}

#[tokio::test]
async fn lines_put_in_and_taken_out_give_back_the_same_data() {
    let mut chance = Chance(5);
    let (mut app, _) = wander(5, 60).await;
    app.load(data(&json!([]), &json!([]))).await;
    let mut book = Book::new(&["One", "Two"]);
    let field = Field { rows: (1..=8).collect(), columns: (1..=5).collect(), sheets: vec![1, 2] };
    for number in 0..150 {
        let (act, fields) = write(&mut chance, &field, &book);
        let sheet = chance.one(&[1, 2]);
        let mut step = Step { sheet, act, change: "write_cells", fields };
        step.fields["sheet_id"] = format!("sheet_{sheet}").into();
        send(&mut app, &step).await.unwrap();
        book.act(sheet, &step.act).unwrap();
        let before = app.all().await;
        let lines = chance.one(&["1", "2:4", "8", "9:20", "A", "B:D", "E"]);
        app.insert("sheet_1", lines).await.unwrap();
        app.delete("sheet_1", lines).await.unwrap();
        compare(&app.all().await, &before, &format!("round {number} with {lines}"));
    }
}

/// Thousands of formulas beside the same random data, each worked out and kept as the model does.
#[tokio::test]
async fn random_formulas_give_what_the_model_gives() {
    let mut chance = Chance(2027);
    let mut app = App::new().await;
    for round in 0..25 {
        app.load(data(&json!([]), &json!([]))).await;
        let mut book = Book::new(&["One", "Two"]);
        let field =
            Field { rows: (1..=5).collect(), columns: (1..=4).collect(), sheets: vec![1, 2] };
        for sheet in [1, 2] {
            let pool = ["5", "-3", "0.25", "a", "B", "true", "false", "", "'5", "'", "=1/0", "0"];
            for row in 1..=5 {
                for side in 1..=4 {
                    let text = chance.one(&pool);
                    let name = cell_name((row, side));
                    app.write(&format!("sheet_{sheet}"), &[(&name, text)]).await.unwrap();
                    let content = match text {
                        "" => continue,
                        "'5" | "'" => Content::Value(Value::Text(text[1..].into())),
                        "=1/0" => {
                            let number = |one: i128| Expression::Number(one * UNIT).into();
                            Content::Formula(Expression::Pair(number(1), "/", number(0)))
                        }
                        _ => Content::Value(read(text)),
                    };
                    let at = usize::try_from(sheet - 1).unwrap();
                    book.sheets[at].cells.insert((row, side), content);
                }
            }
        }
        let mut told = BTreeMap::new();
        for row in 1..=400 {
            let (text, content) = input(&mut chance, &field, &book);
            if matches!(content, Content::Formula(_)) {
                book.sheets[0].cells.insert((row, 9), content);
                told.insert(cell_name((row, 9)), text);
            }
        }
        let cells: Vec<(&str, &str)> =
            told.iter().map(|(name, text)| (name.as_str(), text.as_str())).collect();
        app.write("sheet_1", &cells).await.unwrap();
        let (shown, wanted) = (app.all().await, book.all());
        for (id, value) in &wanted {
            let text = id.strip_prefix("sheet_1!").and_then(|cell| told.get(cell));
            assert_eq!(shown.get(id), Some(value), "round {round} {id} written as {text:?}");
        }
    }
}

/// Filters on random columns keep the rows that the model keeps.
#[tokio::test]
async fn random_filters_keep_what_the_model_keeps() {
    let mut chance = Chance(44);
    let (mut app, _) = wander(44, 1).await;
    app.load(data(&json!([]), &json!([]))).await;
    let mut book = Book::new(&["One", "Two"]);
    let pool =
        ["5", "-3", "7.5", "a", "B", "b", "true", "false", "=1/0", "'5", "'", "", "2027-04-07"];
    let mut cells = Vec::new();
    for row in 1..=200 {
        for side in 1..=3 {
            cells.push((cell_name((row, side)), chance.one(&pool)));
        }
    }
    let cells: Vec<(&str, &str)> =
        cells.iter().map(|(name, text)| (name.as_str(), *text)).collect();
    app.write("sheet_1", &cells).await.unwrap();
    for (number, (_, text)) in (0..).zip(&cells) {
        let content = match *text {
            "" => continue,
            "=1/0" => Content::Formula(Expression::Lost),
            _ if text.starts_with('\'') => Content::Value(Value::Text(text[1..].into())),
            _ => Content::Value(read(text)),
        };
        book.sheets[0].cells.insert((number / 3 + 1, number % 3 + 1), content);
    }
    let values = values(&book.sheets);
    let signs = ["", "=", "<>", "<", "<=", ">", ">="];
    let after = ["5", "0", "a", "B", "true", "FALSE", "", "2027", "-3.0", "'5", " 5"];
    for _ in 0..2000 {
        let filters: Vec<(u32, String)> = (0..=chance.below(3))
            .map(|_| {
                let side = 1 + u32::try_from(chance.below(3)).unwrap();
                (side, format!("{}{}", chance.one(&signs), chance.one(&after)))
            })
            .collect();
        let row_fits = |row: u32| {
            filters.iter().all(|(side, criterion)| {
                let value = values.get(&(1, row, *side)).unwrap_or(&Value::Empty);
                fits(value, &Value::Text(criterion.clone()))
            })
        };
        let written = |row: u32| (1..=3).any(|side| values.contains_key(&(1, row, side)));
        let wanted: Vec<u32> = (1..=200).filter(|row| row_fits(*row) && written(*row)).collect();
        let sent: Vec<Filter> = filters
            .iter()
            .map(|(side, criterion)| Filter { column: column(*side), criterion: criterion.clone() })
            .collect();
        let sent: Vec<(&str, &str)> =
            sent.iter().map(|one| (one.column.as_str(), one.criterion.as_str())).collect();
        let rows = app.rows("sheet_1", "", &sent).await.unwrap();
        let rows: Vec<u32> = rows.iter().map(|row| u32::try_from(row.row).unwrap()).collect();
        assert_eq!(rows, wanted, "{filters:?}");
    }
}
