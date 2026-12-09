//! Rules 30 to 32 and 34: errors in cells, which one wins, and unknown words.

use crate::app::{App, ONE};

/// A1 = #DIV/0!, A2 = #VALUE!, A3 = #NAME?, A4 = #REF!, A5 = 5, B1 to B5 = 1 to 5.
async fn app() -> App {
    let mut app = App::new().await;
    let cells = [
        ("A1", "=1/0"),
        ("A2", "=1+\"a\""),
        ("A3", "=word"),
        ("A4", "=#REF!"),
        ("A5", "5"),
        ("B1", "1"),
        ("B2", "2"),
        ("B3", "3"),
        ("B4", "4"),
        ("B5", "5"),
    ];
    app.write(ONE, &cells).await.unwrap();
    app
}

#[tokio::test]
async fn rule_30_an_error_spreads_except_in_four_places() {
    let mut app = app().await;
    app.check(&[
        ("=A1", "#DIV/0!"),
        ("=-A2", "#VALUE!"),
        ("=A3&\"x\"", "#NAME?"),
        ("=A4=A4", "#REF!"),
        ("=(A1)", "#DIV/0!"),
        ("=SUM(A1:A5)", "#DIV/0!"),
        ("=AVERAGE(A2:A5)", "#VALUE!"),
        ("=MIN(A3:A5)", "#NAME?"),
        ("=MAX(A4:A5)", "#REF!"),
        ("=IF(FALSE,A1,7)", "7"),
        ("=COUNT(A1:A5)", "1"),
        ("=COUNT(A4)", "0"),
        ("=COUNT(1/0,word,(A1),3)", "1"),
        ("=COUNT((#REF!))", "0"),
        ("=COUNT(#REF!+1)", "0"),
        ("=COUNT(#REF!)", "#REF!"),
        ("=COUNT(1,#REF!)", "#REF!"),
        ("=SUMIF(A1:A5,5,B1:B5)", "5"),
        ("=SUMIF(A1:A5,\"<>5\",B1:B5)", "0"),
        ("=SUMIF(A1:A5,\">1\")", "5"),
        ("=SUMIF(B1:B5,5,A1:A5)", "5"),
        ("=SUMIF(B1:B5,\">=4\",A1:A5)", "#REF!"),
    ])
    .await;
}

#[tokio::test]
async fn rule_31_which_error_wins() {
    let mut app = app().await;
    app.check(&[
        ("=A1+A2", "#DIV/0!"),
        ("=A2+A1", "#VALUE!"),
        ("=\"a\"+A1", "#DIV/0!"),
        ("=TRUE/0", "#VALUE!"),
        ("=0/\"a\"", "#VALUE!"),
        ("=\"a\"/A4", "#REF!"),
        ("=A3&A1", "#NAME?"),
        ("=A4<A3", "#REF!"),
        ("=SUM(A3,A1)", "#NAME?"),
        ("=SUM(\"a\",A1)", "#VALUE!"),
        ("=SUM(A1,\"a\")", "#DIV/0!"),
        ("=MAX(1,A4,\"a\")", "#REF!"),
        ("=SUMIF(#REF!,A1,#REF!)", "#REF!"),
        ("=SUMIF(A1:A5,A1,#REF!)", "#DIV/0!"),
        ("=SUMIF(A1:A5,1,#REF!)", "#REF!"),
        ("=SUMIF(A1:A5,A3,B1:B2)", "#NAME?"),
        ("=SUMIF(B1:B5,\">0\",A1:A4)", "#VALUE!"),
        ("=SUMIF(B1:B5,\">0\",A1:A5)", "#DIV/0!"),
        ("=SUMIF(B1:B5,\">1\",A1:A5)", "#VALUE!"),
    ])
    .await;
    app.write(ONE, &[("D1", "1"), ("E1", "=A4"), ("D2", "=A3"), ("E2", "=A1")]).await.unwrap();
    app.check(&[
        ("=SUM(D1:E2)", "#REF!"),
        ("=MIN(D2:E2,D1:E1)", "#NAME?"),
        ("=SUMIF(B1:C2,\"<>9\",D1:E2)", "#REF!"),
    ])
    .await;
}

#[tokio::test]
async fn rule_32_unknown_words_and_functions() {
    let mut app = app().await;
    app.check(&[
        ("=word", "#NAME?"),
        ("=Größe", "#NAME?"),
        ("=x_1", "#NAME?"),
        ("=A01", "#NAME?"),
        ("=ABCD1", "#NAME?"),
        ("=A1B", "#NAME?"),
        ("=A_1", "#NAME?"),
        ("=B", "#NAME?"),
        ("=SUM", "#NAME?"),
        ("=word+A1", "#NAME?"),
        ("=A1+word", "#DIV/0!"),
        ("=VLOOKUP(A1,B1:B5,2)", "#NAME?"),
        ("=foo(1/0)", "#NAME?"),
        ("=foo(#REF!)", "#NAME?"),
        ("=A1(5)", "#NAME?"),
        ("=IF(TRUE,1,foo(2))", "1"),
    ])
    .await;
    app.write(ONE, &[("C1", "= Foo( a5 , Bar )&größe")]).await.unwrap();
    assert_eq!(app.formula(ONE, "C1").await, "=Foo(A5,Bar)&größe");
}

#[tokio::test]
async fn rule_34_a_lost_reference_can_be_written_and_plain_errors_are_texts() {
    let mut app = app().await;
    app.check(&[
        ("=#REF!", "#REF!"),
        ("=SUM(#REF!)", "#REF!"),
        ("=#REF!*2", "#REF!"),
        ("#REF!", "'#REF!"),
        ("#DIV/0!", "'#DIV/0!"),
        ("#VALUE!", "'#VALUE!"),
        ("#NAME?", "'#NAME?"),
        ("#CIRC!", "'#CIRC!"),
    ])
    .await;
    app.write(ONE, &[("C1", "= SUM( #REF! , 1 )")]).await.unwrap();
    assert_eq!(app.formula(ONE, "C1").await, "=SUM(#REF!,1)");
}
