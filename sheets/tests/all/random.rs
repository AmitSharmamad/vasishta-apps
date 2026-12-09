//! Random edits: what the cells show never depends on how the workbook came to be.

use proptest::prelude::*;
use serde_json::json;
use sheets::{
    calculate::worked_out,
    changes::{CellInput, Change, SortColumn},
    data::{differences, Data, Kept},
    desk::Desk,
    value::{Fault, Value},
    workbook::Workbook,
};

/// A cell in the small corner where the edits happen, so that they meet often.
fn cell() -> impl Strategy<Value = String> {
    (0..4u8, 1..9u32).prop_map(|(column, row)| format!("{}{row}", char::from(b'A' + column)))
}

fn reference() -> impl Strategy<Value = String> {
    let dollars = prop::sample::select(vec![("", ""), ("$", ""), ("", "$"), ("$", "$")]);
    let sheet = prop::sample::select(vec!["", "", "One!", "Two!"]);
    (sheet, dollars, cell()).prop_map(|(sheet, (one, two), cell)| {
        format!("{sheet}{one}{}{two}{}", &cell[..1], &cell[1..])
    })
}

fn range() -> impl Strategy<Value = String> {
    (reference(), cell()).prop_map(|(from, to)| format!("{from}:{to}"))
}

fn formula() -> impl Strategy<Value = String> {
    let leaf = prop_oneof![
        4 => reference(),
        2 => (0..20u32).prop_map(|one| one.to_string()),
        1 => prop::sample::select(vec!["0.1", "\"a\"", "\"\"", "TRUE", "word", "#REF!"])
            .prop_map(String::from),
    ];
    let signs = vec!["+", "-", "*", "/", "&", "=", "<>", "<", ">="];
    let names = vec!["SUM", "AVERAGE", "COUNT", "MIN", "MAX", "OTHER"];
    let criteria = vec!["\">=3\"", "\"a\"", "\"<>\"", "\"\"", "5", "A1"];
    leaf.prop_recursive(3, 12, 3, move |inner| {
        prop_oneof![
            (inner.clone(), prop::sample::select(signs.clone()), inner.clone())
                .prop_map(|(one, sign, two)| format!("({one}){sign}{two}")),
            inner.clone().prop_map(|one| format!("-{one}")),
            (prop::sample::select(names.clone()), range(), inner.clone())
                .prop_map(|(name, range, one)| format!("{name}({range},{one})")),
            (inner.clone(), inner.clone(), inner)
                .prop_map(|(one, two, three)| format!("IF({one},{two},{three})")),
            (range(), prop::sample::select(criteria.clone()), range())
                .prop_map(|(one, criterion, two)| format!("SUMIF({one},{criterion},{two})")),
            (range(), prop::sample::select(criteria.clone()))
                .prop_map(|(one, criterion)| format!("SUMIF({one},{criterion})")),
        ]
    })
}

fn input() -> impl Strategy<Value = String> {
    prop_oneof![
        4 => formula().prop_map(|one| format!("={one}")),
        3 => (-50..50i32).prop_map(|one| one.to_string()),
        1 => prop::sample::select(vec!["", "0.25", "a", "B", "true", "'7", "'", "'=x", "=(", "2027-04-07"])
            .prop_map(String::from),
    ]
}

fn lines() -> impl Strategy<Value = String> {
    prop_oneof![
        (1..9u32, 0..3u32).prop_map(|(from, more)| format!("{from}:{}", from + more)),
        prop::sample::select(vec!["A", "B", "C:D", "B:C"]).prop_map(String::from),
    ]
}

fn change() -> impl Strategy<Value = Change> {
    let sheet_id =
        || prop::sample::select(vec!["sheet_1", "sheet_2", "sheet_4"]).prop_map(String::from);
    let cells = prop::collection::vec((cell(), input()), 1..6).prop_map(|cells| {
        cells.into_iter().map(|(cell, input)| CellInput { cell, input }).collect()
    });
    let by = prop::collection::vec((0..4u8, any::<bool>()), 1..3).prop_map(|by| {
        let column = |at| char::from(b'A' + at).to_string();
        by.into_iter()
            .map(|(at, descending)| SortColumn { column: column(at), descending })
            .collect()
    });
    let text = prop::sample::select(vec!["1,2\n3,x", "\"1,000\",=A1\n,true", "1\n2,3"]);
    let name = prop::sample::select(vec!["One", "Two", "Three", "Other name", "Q1"])
        .prop_map(String::from);
    prop_oneof![
        8 => (sheet_id(), cells)
            .prop_map(|(sheet_id, cells)| Change::WriteCells { sheet_id, cells, if_version: 0 }),
        2 => (sheet_id(), lines())
            .prop_map(|(sheet_id, lines)| Change::Insert { sheet_id, lines, if_version: 0 }),
        2 => (sheet_id(), lines())
            .prop_map(|(sheet_id, lines)| Change::Delete { sheet_id, lines, if_version: 0 }),
        2 => (sheet_id(), 1..5u32, 5..9u32, by).prop_map(|(sheet_id, from, to, by)| {
            Change::SortRows { sheet_id, range: format!("A{from}:D{to}"), by, if_version: 0 }
        }),
        1 => (sheet_id(), cell(), text).prop_map(|(sheet_id, at, text)| Change::ImportCsv {
            sheet_id,
            at,
            separator: String::new(),
            decimal_comma: false,
            text: text.into(),
            if_version: 0,
        }),
        1 => (sheet_id(), name.clone())
            .prop_map(|(sheet_id, name)| Change::RenameSheet { sheet_id, name, if_version: 0 }),
        1 => name.prop_map(|name| {
            Change::AddSheet { workbook_id: "book_1".into(), name, if_version: 0 }
        }),
        1 => sheet_id().prop_map(|sheet_id| Change::DeleteSheet { sheet_id, if_version: 0 }),
    ]
}

/// A workbook whose sheets One and Two have something in them, and an empty one.
fn start() -> Desk {
    let rows = json!([["1", "2", "=A1+B1"], ["3", "=SUM(Two!A1:B3)", "a"], [null, "=B2", "0.5"]]);
    let data = json!({
        "now": "2027-03-22T08:00:00Z",
        "workbooks": [
            {"name": "Small", "sheets": [{"name": "One", "rows": rows}, {"name": "Two", "rows": [rows[0]]}]},
            {"name": "Other", "sheets": [{"name": "Sheet1", "rows": []}]},
        ],
    });
    serde_json::from_value::<Data>(data).unwrap().desk().unwrap()
}

/// For each formula, which formulas it names, found cell by cell.
fn check_values(book: &Workbook) {
    let mut spots = Vec::new();
    for (at, sheet) in book.sheets.iter().enumerate() {
        for (place, cell) in &sheet.cells {
            if let Some(formula) = &cell.formula {
                spots.push((at, *place, formula, &cell.value));
            }
        }
    }
    let count = spots.len();
    let mut reaches = vec![vec![false; count]; count];
    for (from, (at, _, formula, _)) in spots.iter().enumerate() {
        for area in formula.areas() {
            let sheet = area.sheet.unwrap_or(book.sheets[*at].id);
            let named = book.sheets.iter().position(|one| one.id == sheet);
            assert!(named.is_some(), "a formula names a sheet that is not there");
            for (to, (other, place, ..)) in spots.iter().enumerate() {
                reaches[from][to] |= named == Some(*other) && area.range().holds(*place);
            }
        }
    }
    for middle in 0..count {
        for from in 0..count {
            for to in 0..count {
                reaches[from][to] |= reaches[from][middle] && reaches[middle][to];
            }
        }
    }
    for (number, (at, place, _, value)) in spots.iter().enumerate() {
        let wanted = if reaches[number][number] {
            Value::Fault(Fault::Circle)
        } else {
            worked_out(&book.sheets, *at, *place)
        };
        assert_eq!(**value, wanted, "{} {place}", book.sheets[*at].name);
    }
}

/// The same inputs, written one by one from the last cell to the first.
fn written_anew(desk: &Desk) -> Desk {
    let mut anew = desk.clone();
    for (book, fresh) in desk.workbooks.iter().zip(0..) {
        for sheet in &mut anew.workbooks[fresh].sheets {
            sheet.cells.clear();
        }
        for sheet in book.sheets.iter().rev() {
            for (place, cell) in sheet.cells.iter().rev() {
                let cells = vec![CellInput { cell: place.to_string(), input: book.input(cell) }];
                let sheet_id = format!("sheet_{}", sheet.id);
                anew.apply(&Change::WriteCells { sheet_id, cells, if_version: 0 }).unwrap();
            }
        }
        anew.workbooks[fresh].version = book.version;
    }
    anew
}

proptest! {
    #![proptest_config(ProptestConfig { cases: 1500, failure_persistence: None, ..Default::default() })]

    #[test]
    fn every_change_gives_what_working_out_from_nothing_gives(
        changes in prop::collection::vec(change(), 1..25)
    ) {
        let mut desk = start();
        for one in &changes {
            let mut next = desk.clone();
            if next.apply(one).is_ok() {
                desk = next;
            }
            desk.workbooks.iter().for_each(check_values);
        }
        prop_assert_eq!(&written_anew(&desk), &desk);
        let kept = serde_json::to_string(&Kept::of(&desk)).unwrap();
        let again = serde_json::from_str::<Kept>(&kept).unwrap().desk().unwrap();
        prop_assert_eq!(&again, &desk);
        prop_assert!(differences(&again, &desk).is_empty());
    }

    #[test]
    fn lines_put_in_and_taken_out_again_leave_all_as_it_was(
        changes in prop::collection::vec(change(), 1..12),
        lines in lines(),
    ) {
        let mut desk = start();
        for one in &changes {
            let mut next = desk.clone();
            if next.apply(one).is_ok() {
                desk = next;
            }
        }
        let sheet_id = format!("sheet_{}", desk.workbooks[0].sheets[0].id);
        let mut after = desk.clone();
        after.apply(&Change::Insert { sheet_id: sheet_id.clone(), lines: lines.clone(), if_version: 0 }).unwrap();
        after.apply(&Change::Delete { sheet_id, lines, if_version: 0 }).unwrap();
        prop_assert!(differences(&desk, &after).is_empty());
    }
}
