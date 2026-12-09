//! Rules 54 to 59: workbooks, sheets and versions.

use crate::{
    app::{code, App, ONE, OTHER, TWO},
    calls::BOOK,
};

#[tokio::test]
async fn rule_54_the_names_of_workbooks() {
    let mut app = App::new().await;
    for name in ["x", "a/b: [c]? 'd'!*\\", "in  between", &"é".repeat(100)] {
        assert_eq!(app.create(name, &[]).await.unwrap().name, name);
    }
    for name in ["", " ", " a", "a ", "a\nb", "a\tb", "a\u{7f}", "a\u{85}b", &"é".repeat(101)] {
        assert_eq!(code(app.create(name, &[]).await), "BAD_NAME", "{name:?}");
    }
    for name in ["Small", "sMALL", &"É".repeat(100)] {
        assert_eq!(code(app.create(name, &[]).await), "NAME_TAKEN", "{name:?}");
    }
}

#[tokio::test]
async fn rule_54_the_names_of_sheets() {
    let mut app = App::new().await;
    for name in ["x", "in  between", "\"q\" (1), $A$1 #REF =", &"é".repeat(50)] {
        let book = app.add(BOOK, name).await.unwrap();
        assert_eq!(book.sheets.last().unwrap().name, name);
    }
    let mut wrong: Vec<String> = "'!:[]/\\?*\n\t\0".chars().map(|one| format!("a{one}b")).collect();
    wrong.extend([String::new(), " ".into(), " a".into(), "a ".into(), "é".repeat(51)]);
    for name in &wrong {
        assert_eq!(code(app.add(BOOK, name).await), "BAD_NAME", "{name:?}");
        assert_eq!(code(app.rename(ONE, name).await), "BAD_NAME", "{name:?}");
        assert_eq!(code(app.create("New", &["fine", name]).await), "BAD_NAME", "{name:?}");
    }
    for name in ["Two", "TWO", "X", &"É".repeat(50)] {
        assert_eq!(code(app.add(BOOK, name).await), "NAME_TAKEN", "{name:?}");
        assert_eq!(code(app.rename(ONE, name).await), "NAME_TAKEN", "{name:?}");
    }
    assert_eq!(code(app.create("New", &["same", "Same"]).await), "NAME_TAKEN");
    app.add("book_2", "Two").await.unwrap();
}

#[tokio::test]
async fn rule_55_new_workbooks_and_sheets() {
    let mut app = App::new().await;
    let names = |book: &sheets::api::proto::Workbook| {
        book.sheets.iter().map(|one| format!("{} {}", one.id, one.name)).collect::<Vec<_>>()
    };
    let plain = app.create("Plain", &[]).await.unwrap();
    assert_eq!((plain.id.as_str(), plain.version), ("book_3", 1));
    assert_eq!(names(&plain), ["sheet_4 Sheet1"]);
    let two = app.create("Named", &["z", "a"]).await.unwrap();
    assert_eq!(names(&two), ["sheet_5 z", "sheet_6 a"]);
    let more = app.add("book_4", "Last").await.unwrap();
    assert_eq!((names(&more)[2].as_str(), more.version), ("sheet_7 Last", 2));
    app.drop_sheet("sheet_7").await.unwrap();
    assert_eq!(names(&app.add("book_4", "Last").await.unwrap())[2], "sheet_8 Last");
    let mut app = app.restarted().await;
    app.drop_sheet("sheet_8").await.unwrap();
    let mut app = app.restarted().await;
    assert_eq!(names(&app.add("book_4", "Last").await.unwrap())[2], "sheet_9 Last");
}

#[tokio::test]
async fn rule_56_a_new_name_in_every_formula() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "5"), ("B1", "=one!A1+A1"), ("B2", "=\"One\"&One")]).await.unwrap();
    app.write(TWO, &[("A1", "=IF(FALSE,foo(One!A1),SUM(One!A1:A2))")]).await.unwrap();
    app.write(OTHER, &[("A1", "One!A1")]).await.unwrap();
    for (name, written) in
        [("New one", "'New one'"), ("Q1", "'Q1'"), ("ONE", "ONE"), ("oNe", "oNe")]
    {
        app.rename(ONE, name).await.unwrap();
        assert_eq!(
            app.kept(ONE, &["B1", "B2"]).await,
            [format!("={written}!A1+A1"), "=\"One\"&One".into()]
        );
        let two = format!("=IF(FALSE,foo({written}!A1),SUM({written}!A1:A2))");
        assert_eq!(app.formula(TWO, "A1").await, two);
        assert_eq!(app.says(TWO, "A1").await, "5");
    }
    let before = app.version().await;
    assert_eq!(app.rename(ONE, "oNe").await.unwrap().version, before + 1);
    app.check(&[("=ONE!A1", "5")]).await;
    app.rename(ONE, "Else").await.unwrap();
    app.check_refused("BAD_FORMULA", &["=One!A1"]).await;
    app.add(BOOK, "One").await.unwrap();
    assert_eq!(app.formula(ONE, "B1").await, "=Else!A1+A1");
}

#[tokio::test]
async fn rule_57_a_deleted_sheet_is_lost_to_every_formula() {
    let mut app = App::new().await;
    let cells = [("A1", "=Two!A1"), ("A2", "=SUM(Two!A1:B2,1)"), ("A3", "=IF(TRUE,1,Two!A1)")];
    app.write(ONE, &cells).await.unwrap();
    app.write(TWO, &[("A1", "5")]).await.unwrap();
    let book = app.drop_sheet(TWO).await.unwrap();
    assert_eq!((book.sheets.len(), book.version), (1, 4));
    let wanted = ["=#REF!", "=SUM(#REF!,1)", "=IF(TRUE,1,#REF!)"];
    assert_eq!(app.kept(ONE, &["A1", "A2", "A3"]).await, wanted);
    app.add(BOOK, "Two").await.unwrap();
    assert_eq!(app.kept(ONE, &["A1", "A2", "A3"]).await, wanted);
    assert_eq!(
        (app.says(ONE, "A1").await, app.says(ONE, "A3").await),
        ("#REF!".into(), "1".into())
    );
    assert_eq!(code(app.rows(TWO, "", &[]).await), "NO_SHEET");
    app.drop_sheet("sheet_4").await.unwrap();
    assert_eq!(code(app.drop_sheet(ONE).await), "LAST_SHEET");
    assert_eq!(code(app.drop_sheet(OTHER).await), "LAST_SHEET");
}

#[tokio::test]
async fn rule_58_each_accepted_change_adds_one_to_its_own_workbook() {
    let mut app = App::new().await;
    app.write(ONE, &[("A1", "1")]).await.unwrap();
    assert_eq!(app.write(ONE, &[("A1", "1")]).await.unwrap().version, 3);
    assert_eq!(app.insert(TWO, "1").await.unwrap().version, 4);
    assert_eq!(app.delete(TWO, "1").await.unwrap().version, 5);
    assert_eq!(app.sort(ONE, "A1:B2", &["A"]).await.unwrap().version, 6);
    assert_eq!(app.add(BOOK, "New").await.unwrap().version, 7);
    assert_eq!(app.rename(ONE, "One").await.unwrap().version, 8);
    assert_eq!(app.drop_sheet("sheet_4").await.unwrap().version, 9);
    assert!(app.drop_sheet("sheet_4").await.is_err());
    assert!(app.write(ONE, &[("A1", "=")]).await.is_err());
    let versions: Vec<i32> = app.books("").await.iter().map(|book| book.version).collect();
    assert_eq!(versions, [9, 1]);
}
