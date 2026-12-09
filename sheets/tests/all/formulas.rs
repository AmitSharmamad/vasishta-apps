//! What formulas give, and what inserting, deleting and sorting do to them.

use sheets::{
    changes::{CellInput, Change, SortColumn},
    data::{Data, Kept},
    desk::Desk,
};

use crate::app::{small, ONE, TWO};

/// The small data, changed through the rules with no server in between.
struct Book(Desk);

impl Book {
    fn new(cells: &[(&str, &str)]) -> Self {
        let mut book = Self(serde_json::from_value::<Data>(small()).unwrap().desk().unwrap());
        book.write(ONE, cells);
        book
    }

    fn write(&mut self, sheet: &str, cells: &[(&str, &str)]) {
        let cells = cells
            .iter()
            .map(|(cell, input)| CellInput { cell: (*cell).into(), input: (*input).into() })
            .collect();
        self.apply(&Change::WriteCells { sheet_id: sheet.into(), cells, if_version: 0 });
    }

    /// The code that writing this into one cell is refused with.
    fn refusal(&self, cell: &str, input: &str) -> &'static str {
        let cells = vec![CellInput { cell: cell.into(), input: input.into() }];
        let change = Change::WriteCells { sheet_id: ONE.into(), cells, if_version: 0 };
        self.0.clone().apply(&change).expect_err("a refusal").code.name()
    }

    fn apply(&mut self, change: &Change) {
        self.0.apply(change).unwrap_or_else(|fault| panic!("{fault:?}"));
    }

    fn insert(&mut self, lines: &str) {
        let (sheet_id, lines) = (ONE.into(), lines.into());
        self.apply(&Change::Insert { sheet_id, lines, if_version: 0 });
    }

    fn delete(&mut self, lines: &str) {
        let (sheet_id, lines) = (ONE.into(), lines.into());
        self.apply(&Change::Delete { sheet_id, lines, if_version: 0 });
    }

    fn sort(&mut self, range: &str, column: &str, descending: bool) {
        let by = vec![SortColumn { column: column.into(), descending }];
        let (sheet_id, range) = (ONE.into(), range.into());
        self.apply(&Change::SortRows { sheet_id, range, by, if_version: 0 });
    }

    /// A column's inputs, or its formulas, from the top.
    fn inputs(&self, sheet: usize, range: &str) -> Vec<String> {
        let range = sheets::address::Range::read(range).unwrap();
        let book = &self.0.workbooks[0];
        let cells = book.sheets[sheet].cells.iter();
        cells.filter(|(place, _)| range.holds(**place)).map(|(_, cell)| book.input(cell)).collect()
    }

    fn shown(&self, cell: &str) -> String {
        self.0.workbooks[0].sheets[0].value(sheets::address::Place::read(cell).unwrap()).to_string()
    }
}

/// What each formula gives beside A1 = 1, A2 = 2.5, A3 = text, A4 = true, A5 empty, A6 = text 7,
/// A7 = #DIV/0!, and B1 to B7 = 10 to 70.
#[test]
fn formulas_give_what_the_rules_say() {
    let cells = [
        ("A1", "1"),
        ("A2", "2.5"),
        ("A3", "Word"),
        ("A4", "true"),
        ("A6", "'7"),
        ("A7", "=1/0"),
        ("B1", "10"),
        ("B2", "20"),
        ("B3", "30"),
        ("B4", "40"),
        ("B5", "50"),
        ("B6", "60"),
        ("B7", "70"),
    ];
    for (formula, shown) in [
        ("=A1+A2*2", "6"),
        ("=-A2*2", "-5"),
        ("=10-3-2", "5"),
        ("=A5+1", "1"),
        ("=A6+1", "#VALUE!"),
        ("=A4+1", "#VALUE!"),
        ("=-A3", "#VALUE!"),
        ("=A5/A5", "#DIV/0!"),
        ("=A3/0", "#VALUE!"),
        ("=A3+A7", "#DIV/0!"),
        ("=A7+word", "#DIV/0!"),
        ("=word+A7", "#NAME?"),
        ("=1/3*3", "0.99999999"),
        ("=99999999999+1", "#VALUE!"),
        ("=A1&A3&A4&A5&0.50", "1WordTRUE0.5"),
        ("=\"a\"\"b\"", "a\"b"),
        ("=A3=\"word\"", "TRUE"),
        ("=A5=0", "TRUE"),
        ("=A5=\"\"", "TRUE"),
        ("=A5=FALSE", "TRUE"),
        ("=A5", ""),
        ("=99<\"1\"", "TRUE"),
        ("=\"z\"<FALSE", "TRUE"),
        ("=1<2<3", "FALSE"),
        ("=SUM(A1:A6)", "3.5"),
        ("=SUM(A1:A7)", "#DIV/0!"),
        ("=SUM(A6)", "0"),
        ("=SUM((A6))", "#VALUE!"),
        ("=SUM(A1,A2*2,(A5))", "6"),
        ("=SUM(\"1\")", "#VALUE!"),
        ("=AVERAGE(A1:A6)", "1.75"),
        ("=AVERAGE(A3:A5)", "#DIV/0!"),
        ("=COUNT(A1:A7)", "2"),
        ("=COUNT(A7,1/0,\"a\",5)", "1"),
        ("=COUNT(#REF!)", "#REF!"),
        ("=MIN(A1:A6)", "1"),
        ("=MAX(A1:A6,9)", "9"),
        ("=MAX(A3)", "0"),
        ("=IF(A1,\"yes\",A7)", "yes"),
        ("=IF(A5,1)", "FALSE"),
        ("=IF(A3,1,2)", "#VALUE!"),
        ("=IF(A7,1,2)", "#DIV/0!"),
        ("=IF(A1>2,1,2)", "2"),
        ("=foo(A7)", "#NAME?"),
        ("=SUMIF(A1:A7,\">=1\",B1:B7)", "30"),
        ("=SUMIF(A1:A7,\"word\",B1:B7)", "30"),
        ("=SUMIF(A1:A7,A1,B1:B7)", "10"),
        ("=SUMIF(A1:A7,\"\",B1:B7)", "50"),
        ("=SUMIF(A1:A7,A5,B1:B7)", "50"),
        ("=SUMIF(A1:A7,\"<>\",B1:B7)", "160"),
        ("=SUMIF(A1:A7,\"<>1\",B1:B7)", "200"),
        ("=SUMIF(A1:A7,TRUE,B1:B7)", "40"),
        ("=SUMIF(A1:A7,7,B1:B7)", "0"),
        ("=SUMIF(B1:B7,\">60\")", "70"),
        ("=SUMIF(B1:B7,\">60\",A1:A7)", "#DIV/0!"),
        ("=SUMIF(B1:B7,\"<20\",A1:A7)", "1"),
        ("=SUMIF(A1:A7,1,B1:B6)", "#VALUE!"),
        ("=SUMIF(A1:A7,A7,B1:B6)", "#DIV/0!"),
        ("=SUMIF(#REF!,A7)", "#REF!"),
        ("=C1", "#CIRC!"),
        ("=IF(TRUE,1,C1)", "#CIRC!"),
        ("=COUNT(A1:C1)", "#CIRC!"),
        ("=foo(C1)", "#CIRC!"),
        ("=#REF!", "#REF!"),
    ] {
        let mut book = Book::new(&cells);
        book.write(ONE, &[("C1", formula)]);
        assert_eq!(book.shown("C1"), shown, "{formula}");
    }
}

#[test]
fn a_circle_marks_only_its_own_cells() {
    let mut book =
        Book::new(&[("A1", "=B1"), ("B1", "=Two!A1"), ("C1", "=A1+1"), ("D1", "=COUNT(A1)")]);
    book.write(TWO, &[("A1", "=One!A1")]);
    assert_eq!(
        ["A1", "B1", "C1", "D1"].map(|one| book.shown(one)),
        ["#CIRC!", "#CIRC!", "#CIRC!", "0"]
    );
    book.write(TWO, &[("A1", "4")]);
    assert_eq!(["A1", "B1", "C1", "D1"].map(|one| book.shown(one)), ["4", "4", "5", "1"]);
}

#[test]
fn a_chain_of_thousands_is_worked_out() {
    let names: Vec<(String, String)> =
        (2..=5000).map(|row| (format!("A{row}"), format!("=A{}+1", row - 1))).collect();
    let cells: Vec<(&str, &str)> =
        names.iter().map(|one| (one.0.as_str(), one.1.as_str())).collect();
    let mut book = Book::new(&[("A1", "1")]);
    cells.chunks(1000).rev().for_each(|some| book.write(ONE, some));
    assert_eq!(book.shown("A5000"), "5000");
    book.write(ONE, &[("A1", "=A5000")]);
    assert_eq!(book.shown("A2500"), "#CIRC!");
}

#[test]
fn references_follow_inserted_and_deleted_lines() {
    let formulas =
        ["=A2", "=$A$4", "=SUM(A2:A4)", "=SUM(A4:A5)", "=SUM(A1:A3)", "=A5000", "=SUM(A1:A5000)"];
    let after = |act: fn(&mut Book)| {
        let mut book =
            Book::new(&[("A1", "1"), ("A2", "2"), ("A3", "3"), ("A4", "4"), ("A5", "5")]);
        for (row, formula) in (1..).zip(formulas) {
            let formula =
                formula.replace('A', "One!A").replace(":One!", ":").replace("$One!A", "One!$A");
            book.write(TWO, &[(&format!("A{row}"), &formula)]);
        }
        act(&mut book);
        book.inputs(1, "A1:A9").iter().map(|one| one.replace("One!", "")).collect::<Vec<_>>()
    };
    assert_eq!(
        after(|book| book.insert("4:5")),
        ["=A2", "=$A$6", "=SUM(A2:A6)", "=SUM(A6:A7)", "=SUM(A1:A3)", "=#REF!", "=SUM(A1:A5000)"]
    );
    assert_eq!(
        after(|book| book.delete("3:4")),
        ["=A2", "=#REF!", "=SUM(A2:A2)", "=SUM(A3:A3)", "=SUM(A1:A2)", "=A4998", "=SUM(A1:A4998)"]
    );
    assert_eq!(after(|book| book.insert("A"))[..3], ["=B2", "=$B$4", "=SUM(B2:B4)"]);
    assert_eq!(after(|book| book.delete("A"))[..3], ["=#REF!", "=#REF!", "=SUM(#REF!)"]);
}

#[test]
fn a_sort_moves_whole_rows_and_copies_their_formulas() {
    let mut book = Book::new(&[
        ("A1", "3"),
        ("B1", "=A1*$D$1"),
        ("C1", "=A1+D1"),
        ("A2", "1"),
        ("B2", "=A2*$D$1"),
        ("C2", "=A2+D2"),
        ("A3", "2"),
        ("B3", "=A3*$D$1"),
        ("C3", "=Two!A1"),
        ("D1", "10"),
        ("E1", "=A1"),
    ]);
    book.sort("A1:C3", "A", false);
    assert_eq!(book.inputs(0, "A1:A3"), ["1", "2", "3"]);
    assert_eq!(book.inputs(0, "B1:B3"), ["=A1*$D$1", "=A2*$D$1", "=A3*$D$1"]);
    assert_eq!(book.inputs(0, "C1:C3"), ["=A1+D1", "=#REF!", "=A3+D3"]);
    assert_eq!((book.shown("E1"), book.inputs(0, "E1:E1")), ("1".into(), vec!["=A1".into()]));
}

#[test]
fn a_sort_orders_kinds_and_keeps_empty_last() {
    let inputs = ["b", "'5", "", "true", "=1/0", "10", "A", "false", "9", "=word", "a"];
    let places: Vec<(String, String)> =
        (1..=inputs.len()).map(|row| (format!("A{row}"), format!("B{row}"))).collect();
    let cells = places.iter().zip(inputs);
    let cells: Vec<(&str, &str)> =
        cells.flat_map(|((name, at), input)| [(name.as_str(), at.as_str()), (at, input)]).collect();
    let mut book = Book::new(&cells);
    book.sort("A1:B11", "B", false);
    let names = |book: &Book| book.inputs(0, "A1:A11").join(" ");
    assert_eq!(names(&book), "B9 B6 B2 B7 B11 B1 B8 B4 B5 B10 B3");
    book.sort("A1:B11", "B", true);
    assert_eq!(names(&book), "B5 B10 B4 B8 B1 B7 B11 B2 B6 B9 B3");
}

#[test]
fn the_starting_data_loads_and_shows_no_error() {
    let text = include_str!("../../data/sheets.json");
    let desk = serde_json::from_str::<Data>(text).unwrap().desk().unwrap();
    assert_eq!(desk.workbooks.len(), 6);
    for book in &desk.workbooks {
        for sheet in &book.sheets {
            for (place, cell) in &sheet.cells {
                let shown = cell.value.to_string();
                assert!(!shown.starts_with('#'), "{} {} {place} {shown}", book.name, sheet.name);
            }
        }
    }
}

#[test]
fn zeros_spaces_and_ranges_where_one_value_stands() {
    let mut book =
        Book::new(&[("A1", "-0"), ("A2", "-0.00"), ("A3", "-01"), ("A4", "=007.50+A01")]);
    assert_eq!(book.inputs(0, "A1:A4"), ["0", "0", "-01", "=7.5+A01"]);
    assert_eq!(book.shown("A4"), "#NAME?");
    for formula in ["=SUM(A1 :A2)", "=SUM(A1: A2)", "=SUMIF(A1:A2,A1:A2)", "=SUMIF(A1:A2,A1:A1)"] {
        assert_eq!(book.refusal("B1", formula), "BAD_FORMULA", "{formula}");
    }
    book.write(ONE, &[("B1", "=SUM (A1:A2)"), ("B2", "=SUMIF(A1:A2,A1)")]);
    assert_eq!(book.inputs(0, "B1:B2"), ["=SUM(A1:A2)", "=SUMIF(A1:A2,A1)"]);
}

#[test]
fn an_import_with_empty_fields_past_the_edge_is_refused() {
    let mut book = Book::new(&[("A1", "1")]);
    for (at, text) in [("CV5000", "1,"), ("CV5000", ","), ("A5000", "1\n\"\"")] {
        let change = Change::ImportCsv {
            sheet_id: ONE.into(),
            at: at.into(),
            separator: String::new(),
            decimal_comma: false,
            text: text.into(),
            if_version: 0,
        };
        assert_eq!(book.0.apply(&change).unwrap_err().code.name(), "TOO_BIG");
    }
}

type Cause<'a> = &'a dyn Fn(&mut Book);

#[test]
fn the_app_may_make_a_formula_longer_than_can_be_written() {
    let rename = |book: &mut Book| {
        let (sheet_id, name) = (TWO.into(), "A longer name".into());
        book.apply(&Change::RenameSheet { sheet_id, name, if_version: 0 });
    };
    let insert = |book: &mut Book| book.insert("9");
    let delete = |book: &mut Book| book.delete("9");
    let nothing = |_: &mut Book| {};
    let causes: [(&str, Cause); 4] =
        [("B9", &insert), ("B9", &delete), ("Two!B1", &rename), ("Q1!B9", &nothing)];
    for (reference, cause) in causes {
        let mut book = Book::new(&[("B9", "1")]);
        let (workbook_id, name) = ("book_1".into(), "Q1".into());
        book.apply(&Change::AddSheet { workbook_id, name, if_version: 0 });
        let count = 1000 / (reference.len() + 1);
        let mut formula = format!("={}", vec![reference; count].join("+"));
        formula = format!("{formula:<1000}");
        book.write(ONE, &[("A1", &formula)]);
        cause(&mut book);
        let long = book.inputs(0, "A1:A1").remove(0);
        assert!(long.len() > 1000, "{reference}");
        assert_eq!(book.refusal("A1", &long), "BAD_TEXT");
        let kept = serde_json::to_string(&Kept::of(&book.0)).unwrap();
        assert_eq!(serde_json::from_str::<Kept>(&kept).unwrap().desk().unwrap(), book.0);
    }
}

#[test]
fn the_work_of_a_workbook_has_a_limit() {
    let whole = format!("=SUM({})", vec!["B1:CV5000"; 20].join(","));
    // 20 times 495000 is 9900000, and 20 times 5000 makes it full.
    let rest = format!("=COUNT({})", vec!["Two!A1:A5000"; 20].join(","));
    let mut book = Book::new(&[("A1", &whole), ("A2", &rest), ("A3", "5")]);
    assert_eq!(book.refusal("A3", "=A9"), "TOO_MUCH_WORK");
    assert_eq!(book.refusal("A3", "=IF(TRUE,1,foo(A9))"), "TOO_MUCH_WORK");
    book.write(ONE, &[("A3", "=1+1")]);

    // Two cells are free: one named, and one for a text of 20 characters.
    let less = rest.replacen("A1:", "A3:", 1);
    let text = |length: usize| "x".repeat(length);
    book.write(ONE, &[("A2", &less), ("A4", &text(39))]);
    book.write(ONE, &[("A3", "=A4")]);
    assert_eq!(book.refusal("A4", &text(40)), "TOO_MUCH_WORK");
    assert_eq!(book.refusal("A3", "=A4&\"\""), "TOO_MUCH_WORK");
    assert_eq!(book.refusal("A3", "=SUMIF(A4,A4)"), "TOO_MUCH_WORK");
    book.write(ONE, &[("A4", &text(40)), ("A3", "=COUNT(A4)")]);
    book.write(ONE, &[("A4", "1"), ("A3", "")]);

    // A range that grows can go past it too.
    let part = format!("=SUM({})", vec!["Two!A1:CV1000"; 25].join(","));
    let mut book = Book::new(&["A1", "A2", "A3", "A4"].map(|cell| (cell, part.as_str())));
    let (sheet_id, lines) = (TWO.into(), "5".into());
    let insert = Change::Insert { sheet_id, lines, if_version: 0 };
    assert_eq!(book.0.apply(&insert).unwrap_err().code.name(), "TOO_MUCH_WORK");
}
