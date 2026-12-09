//! Rules 47 to 53: CSV import.

use sheets::api::proto::{Changed, ImportCsvRequest, Separator};
use tonic::Status;

use crate::{
    app::{code, App, ONE},
    calls::said,
};

fn request(text: &str) -> ImportCsvRequest {
    ImportCsvRequest { sheet_id: ONE.into(), text: text.into(), ..Default::default() }
}

fn semicolons(text: &str, decimal_comma: bool) -> ImportCsvRequest {
    ImportCsvRequest { separator: Separator::Semicolon.into(), decimal_comma, ..request(text) }
}

/// Imports into an emptied sheet and gives each row as `1: A=... B=...`.
async fn rows(app: &mut App, request: ImportCsvRequest) -> Vec<String> {
    app.load(crate::app::small()).await;
    app.import(request).await.unwrap();
    let rows = app.rows(ONE, "", &[]).await.unwrap();
    let cells = |row: &sheets::api::proto::Row| {
        row.cells.iter().map(|one| format!("{}={}", one.cell, said(one))).collect::<Vec<_>>()
    };
    rows.iter().map(|row| cells(row).join("|")).collect()
}

/// Imports each field alone and checks what it became.
async fn fields(decimal_comma: bool, table: &[(&str, &str)]) {
    let mut app = App::new().await;
    for (field, wanted) in table {
        let text = format!("x;{field}");
        app.import(semicolons(&text, decimal_comma)).await.unwrap();
        assert_eq!(app.says(ONE, "B1").await, *wanted, "{field:?}");
        let text = format!("x;\"{}\"", field.replace('"', "\"\""));
        app.import(semicolons(&text, decimal_comma)).await.unwrap();
        assert_eq!(app.says(ONE, "B1").await, *wanted, "{field:?} in quotes");
    }
}

/// The message of a refusal, after its code.
fn refused(answer: Result<Changed, Status>, wanted: &str) -> String {
    let status = answer.expect_err("a refusal");
    let (code, rest) = status.message().split_once(": ").unwrap();
    assert_eq!(code, wanted);
    rest.into()
}

#[tokio::test]
async fn rule_47_the_length_the_separator_and_the_first_cell() {
    let mut app = App::new().await;
    assert_eq!(code(app.import(request("")).await), "BAD_CSV");
    for letter in ["é", "😀"] {
        let line = format!("{}\n", letter.repeat(999));
        let longest = line.repeat(1000);
        assert_eq!(app.import(request(&longest)).await.unwrap().range, "A1:A1000");
        assert_eq!(code(app.import(request(&format!("{longest}x"))).await), "BAD_CSV");
    }
    assert_eq!(rows(&mut app, request("a,b;c\td")).await, ["A1='a|B1='b;c\td"]);
    assert_eq!(rows(&mut app, semicolons("a,b;c\td", false)).await, ["A1='a,b|B1='c\td"]);
    let tabs = ImportCsvRequest { separator: Separator::Tab.into(), ..request("a,b;c\td") };
    assert_eq!(rows(&mut app, tabs).await, ["A1='a,b;c|B1='d"]);
    let comma = ImportCsvRequest { separator: Separator::Comma.into(), ..request("a,b") };
    assert_eq!(rows(&mut app, comma).await, ["A1='a|B1='b"]);
    let unknown = ImportCsvRequest { separator: 4, ..request("a,b") };
    assert_eq!(code(app.import(unknown).await), "BAD_CSV");
    let at = |at: &str| ImportCsvRequest { at: at.into(), ..request("1,2\n3,4\n") };
    assert_eq!(app.import(at("c5")).await.unwrap().range, "C5:D6");
    assert_eq!(app.says(ONE, "D6").await, "4");
    for wrong in ["A0", "CW1", "A5001", "$A$1", "A1:B2", "A", "One!A1"] {
        assert_eq!(code(app.import(at(wrong)).await), "BAD_CELL", "{wrong}");
    }
}

#[tokio::test]
async fn rule_48_lines_and_the_byte_order_mark() {
    let mut app = App::new().await;
    let three = ["A1='a|B1=1", "A2='b|B2=2"];
    for text in [
        "a,1\nb,2",
        "a,1\nb,2\n",
        "a,1\r\nb,2\r\n",
        "\u{feff}a,1\nb,2",
        "\n\r\na,1\n\n\r\n\nb,2\n\n",
        "\u{feff}\"a\",1\r\nb,\"2\"",
    ] {
        assert_eq!(rows(&mut app, request(text)).await, three, "{text:?}");
    }
    assert_eq!(rows(&mut app, request("a\rb\nc")).await, ["A1='a\rb", "A2='c"]);
    assert_eq!(rows(&mut app, request("a\n \nb")).await, ["A1='a", "A2=' ", "A3='b"]);
    assert_eq!(rows(&mut app, request("a\n\"\"\nb")).await, ["A1='a", "A3='b"]);
    for nothing in ["\n", "\r\n\r\n", "\u{feff}", "\u{feff}\n"] {
        assert_eq!(code(app.import(request(nothing)).await), "BAD_CSV", "{nothing:?}");
    }
}

#[tokio::test]
async fn rule_49_quotes() {
    let mut app = App::new().await;
    for (text, wanted) in [
        ("\"a,b\",c", vec!["A1='a,b|B1='c"]),
        ("\"say \"\"hi\"\"\",c", vec!["A1='say \"hi\"|B1='c"]),
        ("\"a\nb\r\n\nc\",d\ne,f", vec!["A1='a\nb\r\n\nc|B1='d", "A2='e|B2='f"]),
        ("5\" pipe,b\"\"c", vec!["A1='5\" pipe|B1='b\"\"c"]),
        (" \"a\",b", vec!["A1=' \"a\"|B1='b"]),
        ("\"\"\"\",b", vec!["A1='\"|B1='b"]),
        ("\"\",b", vec!["B1='b"]),
        ("a,\"b\"", vec!["A1='a|B1='b"]),
    ] {
        assert_eq!(rows(&mut app, request(text)).await, wanted, "{text:?}");
    }
    for (text, line) in [
        ("a,b\nc,\"d", "2"),
        ("\"a\"b,c", "1"),
        ("a\nb\n\"c\" \n", "3"),
        ("a\n\"b\"\rc", "2"),
        ("\"", "1"),
        ("a\nb\nc\n\"d\"\"", "4"),
    ] {
        let message = refused(app.import(request(text)).await, "BAD_CSV");
        assert!(message.contains(line), "{text:?}: {message}");
    }
}

#[tokio::test]
async fn rule_50_every_line_has_as_many_fields_as_the_first() {
    let mut app = App::new().await;
    for (text, line) in [("a,b\nc,d\ne", "3"), ("a\nb,", "2"), ("a,b\nc,d,e\nf", "2")] {
        let message = refused(app.import(request(text)).await, "BAD_CSV");
        assert!(message.contains(line), "{text:?}: {message}");
    }
    assert_eq!(rows(&mut app, request("a,b,\n,,\nc,,d")).await, ["A1='a|B1='b", "A3='c|C3='d"]);
}

#[tokio::test]
async fn rule_51_what_a_field_becomes() {
    fields(
        false,
        &[
            ("5", "5"),
            ("-0.50", "-0.5"),
            ("TRUE", "TRUE"),
            ("false", "FALSE"),
            ("", ""),
            ("=1+1", "'=1+1"),
            ("'5", "''5"),
            ("'", "''"),
            (" 5", "' 5"),
            ("01069", "'01069"),
            ("2027-04-07", "'2027-04-07"),
            ("#REF!", "'#REF!"),
            ("€5", "'€5"),
        ],
    )
    .await;
}

#[tokio::test]
async fn rule_51_texts_that_look_like_formulas_stay_texts_when_written_again() {
    let mut app = App::new().await;
    app.import(request("=1+1,'5,'")).await.unwrap();
    let before = app.all().await;
    for record in app.changes().await {
        let cell = record["id"].as_str().unwrap().split('!').nth(1).unwrap().to_string();
        app.write(ONE, &[(&cell, record["after"]["input"].as_str().unwrap())]).await.unwrap();
    }
    assert_eq!(app.all().await, before);
}

#[tokio::test]
async fn rule_52_numbers_with_a_decimal_point() {
    fields(
        false,
        &[
            ("1,234.50", "1234.5"),
            ("-1,234", "-1234"),
            ("1,234", "1234"),
            ("12,345,678,901.12345678", "12345678901.12345678"),
            ("123,456", "123456"),
            ("123,456,789,012", "'123,456,789,012"),
            ("1234567.5", "1234567.5"),
            ("1234,567.5", "'1234,567.5"),
            ("1,234567", "'1,234567"),
            ("1,23", "'1,23"),
            ("1,2345", "'1,2345"),
            (",234", "',234"),
            ("1,,234", "'1,,234"),
            ("1,234,", "'1,234,"),
            ("1,234.", "'1,234."),
            ("1.234,5", "'1.234,5"),
            ("1.5,000", "'1.5,000"),
            ("0,123", "'0,123"),
            ("012,345", "'012,345"),
            ("1.234.567", "'1.234.567"),
            ("1 234", "'1 234"),
            ("1.123456789", "'1.123456789"),
            ("-,123", "'-,123"),
        ],
    )
    .await;
}

#[tokio::test]
async fn rule_52_numbers_with_a_decimal_comma() {
    fields(
        true,
        &[
            ("1.234,50", "1234.5"),
            ("-238,40", "-238.4"),
            ("0,5", "0.5"),
            ("1.234", "1234"),
            ("12.345.678.901,00000001", "12345678901.00000001"),
            ("1234,5", "1234.5"),
            ("1234.5", "'1234.5"),
            ("238.40", "'238.40"),
            ("1234.567,5", "'1234.567,5"),
            ("1,234.50", "'1,234.50"),
            ("0.123", "'0.123"),
            (",5", "',5"),
            ("5,", "'5,"),
            ("1,234,567", "'1,234,567"),
            ("2027-04-07", "'2027-04-07"),
            ("22.03.2027", "'22.03.2027"),
        ],
    )
    .await;
    let mut app = App::new().await;
    let comma = ImportCsvRequest { decimal_comma: true, ..request("\"1.234,50\",7,5") };
    assert_eq!(rows(&mut app, comma).await, ["A1=1234.5|B1=7|C1=5"]);
}

#[tokio::test]
async fn rule_53_an_import_writes_over_its_range_and_nothing_else() {
    let mut app = App::new().await;
    let cells = [
        ("A1", "old"),
        ("B2", "=A1"),
        ("B3", "old"),
        ("C3", "old"),
        ("D3", "out"),
        ("B4", "out"),
        ("A2", "=SUM(B2:C3)"),
    ];
    app.write(ONE, &cells).await.unwrap();
    let import = ImportCsvRequest { at: "B2".into(), ..request("1,2\n,4\n") };
    let reply = app.import(import).await.unwrap();
    assert_eq!((reply.version, reply.range.as_str()), (3, "B2:C3"));
    for (cell, shown) in [
        ("A1", "'old"),
        ("B2", "1"),
        ("C2", "2"),
        ("B3", ""),
        ("C3", "4"),
        ("D3", "'out"),
        ("B4", "'out"),
        ("A2", "7"),
    ] {
        assert_eq!(app.says(ONE, cell).await, shown, "{cell}");
    }
    assert_eq!(app.formula(ONE, "B2").await, "");
}

#[tokio::test]
async fn rules_2_and_3_an_import_that_does_not_fit() {
    let mut app = App::new().await;
    let long = "x".repeat(5001);
    assert_eq!(code(app.import(request(&format!("a,{long}"))).await), "BAD_TEXT");
    assert_eq!(code(app.import(request(&format!("{long}\n\"b"))).await), "BAD_CSV");
    app.import(request(&long[1..])).await.unwrap();
    let at = |at: &str, text: &str| ImportCsvRequest { at: at.into(), ..request(text) };
    assert_eq!(app.import(at("CU4999", "1,2\n3,4")).await.unwrap().range, "CU4999:CV5000");
    for (cell, text) in [("CV1", "1,2"), ("A5000", "1\n2"), ("CV5000", "1\n2")] {
        assert_eq!(code(app.import(at(cell, text)).await), "TOO_BIG", "{cell} {text:?}");
    }
    assert_eq!(code(app.import(at("CV1", &format!("1,{long}"))).await), "BAD_TEXT");
    app.import(request(&",".repeat(99))).await.unwrap();
    app.import(request(&"1\n".repeat(5000))).await.unwrap();
    assert_eq!(code(app.import(request(&"1\n".repeat(5001))).await), "TOO_BIG");
}

/// A CSV that does not fit gives `TOO_BIG`, also when only its empty fields lie outside the sheet.
#[tokio::test]
async fn rule_3_an_import_whose_empty_fields_do_not_fit_is_refused() {
    let mut app = App::new().await;
    let wide = ",".repeat(100);
    for (at, text) in [("CV5000", "1,"), ("A4999", "1\n2\n\"\""), ("A1", wide.as_str())] {
        let import = ImportCsvRequest { at: at.into(), ..request(text) };
        let answer = app.import(import).await.map(|reply| reply.range);
        let answer = answer.map_err(|status| status.message()[..7].to_string());
        assert_eq!(answer, Err("TOO_BIG".into()), "{at}");
    }
}
