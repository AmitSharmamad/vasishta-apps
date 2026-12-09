//! Rules 11 to 23: how formulas are written, what they give, and how they are kept.

use crate::{
    app::{App, ONE, TWO},
    calls::BOOK,
};

/// One: A1 = 1, A2 = 2.5, A3 = Word, A4 = true, A5 empty, A6 = text 7, A7 = #DIV/0!, A8 = "".
async fn app() -> App {
    let mut app = App::new().await;
    let cells = [
        ("A1", "1"),
        ("A2", "2.5"),
        ("A3", "Word"),
        ("A4", "true"),
        ("A6", "'7"),
        ("A7", "=1/0"),
        ("A8", "'"),
    ];
    app.write(ONE, &cells).await.unwrap();
    app
}

#[tokio::test]
async fn rule_11_the_parts_of_a_formula() {
    let mut app = app().await;
    app.check(&[
        ("=\"say \"\"hi\"\"\"", "'say \"hi\""),
        ("=\"\"\"\"", "'\""),
        ("=\"\"", "'"),
        ("=\" a  b \"", "' a  b "),
        ("=007.50", "7.5"),
        ("=00.5", "0.5"),
        ("= \t\r\n1 \n+\t2 ", "3"),
        ("=SUM (1 , 2)", "3"),
        ("=true", "TRUE"),
        ("=False", "FALSE"),
        ("=((2))", "2"),
        ("=\"1.5\"", "'1.5"),
    ])
    .await;
    app.check_refused(
        "BAD_FORMULA",
        &[
            "=.5",
            "=5.",
            "=1 2",
            "=1. 5",
            "=SUM(A1: A2)",
            "=SUM(1;2)",
            "=One !A1",
            "=One! A1",
            "=A 1",
            "=\"a",
            "=1,5",
            "=$ A1",
            "=1e3",
            "=5%",
            "=2^3",
        ],
    )
    .await;
}

#[tokio::test]
async fn rule_11_no_space_inside_a_range() {
    let mut app = app().await;
    app.check_refused(
        "BAD_FORMULA",
        &["=SUM(A1 :A2)", "=SUM(A1 : A2)", "=SUM(A1: A2)", "=SUM(A1\n:A2)", "=SUM(One!A1 :A2)"],
    )
    .await;
}

#[tokio::test]
async fn rule_12_operators_go_from_the_strongest_and_from_left_to_right() {
    let mut app = app().await;
    app.check(&[
        ("=2+3*4", "14"),
        ("=(2+3)*4", "20"),
        ("=10-3-2", "5"),
        ("=10-(3-2)", "9"),
        ("=100/10/2", "5"),
        ("=100/10*2", "20"),
        ("=2*3/4", "1.5"),
        ("=-2*-3", "6"),
        ("=2--3", "5"),
        ("=--2", "2"),
        ("=2/-4", "-0.5"),
        ("=-A2+1", "-1.5"),
        ("=1&2+3", "'15"),
        ("=1+2&3*4", "'312"),
        ("=1&2=12", "FALSE"),
        ("=1&2=\"12\"", "TRUE"),
        ("=\"a\"&\"b\"<\"b\"", "TRUE"),
        ("=1=1=1", "FALSE"),
        ("=1=1=TRUE", "TRUE"),
        ("=3>2>1", "TRUE"),
        ("=1<>2<>TRUE", "FALSE"),
        ("=1<2=TRUE", "TRUE"),
        ("=2<=2", "TRUE"),
        ("=2>=3", "FALSE"),
        ("=-1&2", "'-12"),
    ])
    .await;
}

#[tokio::test]
async fn rule_13_arithmetic_takes_numbers_and_empty_only() {
    let mut app = app().await;
    app.check(&[
        ("=A5+1", "1"),
        ("=A5*5", "0"),
        ("=-A5", "0"),
        ("=A5-2", "-2"),
        ("=A5/2", "0"),
        ("=2/A5", "#DIV/0!"),
        ("=0/0", "#DIV/0!"),
        ("=A6+1", "#VALUE!"),
        ("=1+\"1\"", "#VALUE!"),
        ("=-\"1\"", "#VALUE!"),
        ("=-TRUE", "#VALUE!"),
        ("=TRUE*1", "#VALUE!"),
        ("=1-A4", "#VALUE!"),
        ("=A8+1", "#VALUE!"),
        ("=1/FALSE", "#VALUE!"),
    ])
    .await;
}

#[tokio::test]
async fn rule_14_joining_makes_texts() {
    let mut app = app().await;
    app.check(&[
        ("=1.50&\"\"", "'1.5"),
        ("=TRUE&A4&FALSE", "'TRUETRUEFALSE"),
        ("=A5&A5", "'"),
        ("=A3&\" \"&A2", "'Word 2.5"),
        ("=1&2", "'12"),
        ("=(1&2)+1", "#VALUE!"),
        ("=A3&A7", "#DIV/0!"),
    ])
    .await;
    app.write(TWO, &[("A1", &"é".repeat(2500)), ("A2", "x")]).await.unwrap();
    app.write(TWO, &[("B1", "=A1&A1"), ("B2", "=A1&A1&A2")]).await.unwrap();
    assert_eq!(app.shown(TWO, "B1").await.chars().count(), 5000);
    assert_eq!(app.says(TWO, "B2").await, "#VALUE!");
}

#[tokio::test]
async fn rule_15_comparing_values_of_one_kind_and_of_two() {
    let mut app = app().await;
    app.check(&[
        ("=10>9", "TRUE"),
        ("=\"10\">\"9\"", "FALSE"),
        ("=A3=\"wORD\"", "TRUE"),
        ("=\"É\"=\"é\"", "TRUE"),
        ("=\"é\"=\"e\"", "FALSE"),
        ("=\"z\"<\"é\"", "TRUE"),
        ("=\"Z\"<\"a\"", "FALSE"),
        ("=\"_\"<\"A\"", "TRUE"),
        ("=\"ab\"<\"abc\"", "TRUE"),
        ("=\"a b\"<\"ab\"", "TRUE"),
        ("=FALSE<TRUE", "TRUE"),
        ("=99999999999<\"\"", "TRUE"),
        ("=\"zzz\"<FALSE", "TRUE"),
        ("=5<FALSE", "TRUE"),
        ("=1=TRUE", "FALSE"),
        ("=7=A6", "FALSE"),
        ("=1<>\"1\"", "TRUE"),
        ("=A5=0", "TRUE"),
        ("=A5<1", "TRUE"),
        ("=A5>-1", "TRUE"),
        ("=A5=\"\"", "TRUE"),
        ("=A5=A8", "TRUE"),
        ("=A5<\"a\"", "TRUE"),
        ("=A5=FALSE", "TRUE"),
        ("=TRUE>A5", "TRUE"),
        ("=A5=A9", "TRUE"),
        ("=A5<A9", "FALSE"),
        ("=A5>=A9", "TRUE"),
        ("=A5<>A9", "FALSE"),
        ("=A7=A7", "#DIV/0!"),
        ("=\"😀\">\"ｚ\"", "TRUE"),
    ])
    .await;
}

#[tokio::test]
async fn rule_16_references_to_this_sheet_and_others() {
    let mut app = app().await;
    for name in ["Other sheet", "Q1_x", "Ä", "2027", "A1", "a-b", "Say \"x\", (y)"] {
        let sheet = app.add(BOOK, name).await.unwrap().sheets.pop().unwrap().id;
        app.write(&sheet, &[("A1", "3"), ("B2", "4")]).await.unwrap();
    }
    app.check(&[
        ("=a1+$a1+A$1+$A$1", "4"),
        ("='Other sheet'!B2", "4"),
        ("='OTHER SHEET'!$b$2", "4"),
        ("=SUM('other sheet'!A1:B9)", "7"),
        ("=Q1_x!A1", "3"),
        ("=q1_X!A1", "3"),
        ("=one!A1", "1"),
        ("='One'!A1", "1"),
        ("='Ä'!A1+'ä'!B2", "7"),
        ("='2027'!A1", "3"),
        ("=A1!B2", "4"),
        ("='a-b'!A1", "3"),
        ("='Say \"x\", (y)'!A1", "3"),
    ])
    .await;
    let unquoted = ["=Other sheet!A1", "=2027!A1", "=a-b!A1", "=Nowhere!A1", "='No where'!A1"];
    app.check_refused("BAD_FORMULA", &unquoted).await;
    app.check_refused("BAD_FORMULA", &["=Sheet1!A1", "=!A1", "=''!A1", "=SUM(One!A1:Two!A2)"])
        .await;
}

#[tokio::test]
async fn rule_17_a_range_stands_only_as_a_whole_argument() {
    let mut app = app().await;
    app.check_refused(
        "BAD_FORMULA",
        &[
            "=A1:A2",
            "=(A1:A2)",
            "=-A1:A2",
            "=A1:A2+1",
            "=SUM((A1:A2))",
            "=SUM(A1:A2+1)",
            "=IF(A1:A2,1,2)",
            "=IF(TRUE,A1:A2,2)",
            "=IF(TRUE,1,A1:A2)",
            "=SUM(A1:A2&\"\")",
            "=A1:A1",
            "=SUM(A1:A2:A3)",
        ],
    )
    .await;
    app.check(&[("=SUM(A1:A1)", "1"), ("=foo(A1:A2)", "#NAME?")]).await;
}

#[tokio::test]
async fn rule_18_the_functions() {
    let mut app = app().await;
    app.check(&[
        ("=sum(A1:A6)", "3.5"),
        ("=Sum(A3:A6)", "0"),
        ("=average(A1:A6)", "1.75"),
        ("=AVERAGE(A3:A6)", "#DIV/0!"),
        ("=count(A1:A8)", "2"),
        ("=COUNT(A3:A6)", "0"),
        ("=min(A1:A6)", "1"),
        ("=MIN(-3,A1:A6)", "-3"),
        ("=max(A1:A6)", "2.5"),
        ("=MAX(-3,-4)", "-3"),
        ("=MIN(A3:A6)", "0"),
        ("=MAX(A3:A6)", "0"),
        ("=if(TRUE,1,2)", "1"),
        ("=IF(FALSE,1,2)", "2"),
        ("=IF(FALSE,1)", "FALSE"),
        ("=IF(TRUE,1)", "1"),
        ("=SUM(A1:A2,A2:A3)", "6"),
        ("=MAX(A1:B2,9)", "9"),
        ("=sumif(A1:A2,\">1\")", "2.5"),
    ])
    .await;
}

#[tokio::test]
async fn rule_18_and_22_the_number_of_arguments() {
    let mut app = app().await;
    let ones = |count: usize| vec!["1"; count].join(",");
    for name in ["SUM", "AVERAGE", "COUNT", "MIN", "MAX"] {
        assert!(app.write(ONE, &[("Z1", &format!("={name}({})", ones(30)))]).await.is_ok());
        let wrong = [format!("={name}()"), format!("={name}({})", ones(31))];
        app.check_refused("BAD_FORMULA", &[&wrong[0], &wrong[1]]).await;
    }
    app.check_refused(
        "BAD_FORMULA",
        &["=IF()", "=IF(1)", "=IF(1,2,3,4)", "=SUMIF(A1)", "=SUMIF(A1,1,A1,1)", "=SUM(1,)"],
    )
    .await;
    app.check_refused("BAD_FORMULA", &["=SUM(,1)", "=IF(1,,2)", "=SUM(1 2)"]).await;
}

#[tokio::test]
async fn rule_19_references_pass_over_what_worked_out_arguments_refuse() {
    let mut app = app().await;
    app.check(&[
        ("=SUM(A1,A3,A4,A5,A6,A8)", "1"),
        ("=SUM((A1),A2)", "3.5"),
        ("=SUM((A3))", "#VALUE!"),
        ("=SUM((A6))", "#VALUE!"),
        ("=SUM((A5),1)", "1"),
        ("=AVERAGE((A5),4)", "4"),
        ("=AVERAGE((A5))", "#DIV/0!"),
        ("=MIN((A5),4)", "4"),
        ("=MAX((A5),-4)", "-4"),
        ("=AVERAGE(A5+0,4)", "2"),
        ("=COUNT((A5),A5+0)", "1"),
        ("=SUM(TRUE)", "#VALUE!"),
        ("=SUM(\"5\")", "#VALUE!"),
        ("=MAX(\"a\",5)", "#VALUE!"),
        ("=AVERAGE(FALSE)", "#VALUE!"),
        ("=COUNT(1,\"1\",TRUE,(A3),(A1))", "2"),
        ("=SUM(IF(TRUE,A5),2)", "2"),
        ("=SUM(IF(TRUE,A6),2)", "#VALUE!"),
    ])
    .await;
}

#[tokio::test]
async fn rule_20_if_works_out_only_what_it_chooses() {
    let mut app = app().await;
    app.check(&[
        ("=IF(0,1,2)", "2"),
        ("=IF(-0.5,1,2)", "1"),
        ("=IF(A5,1,2)", "2"),
        ("=IF(A3,1,2)", "#VALUE!"),
        ("=IF(A8,1,2)", "#VALUE!"),
        ("=IF(\"TRUE\",1,2)", "#VALUE!"),
        ("=IF(A7,1,2)", "#DIV/0!"),
        ("=IF(TRUE,1,A7)", "1"),
        ("=IF(FALSE,1/0,2)", "2"),
        ("=IF(TRUE,A7,1)", "#DIV/0!"),
        ("=IF(FALSE,1,word)", "#NAME?"),
        ("=IF(TRUE,1,#REF!)", "1"),
        ("=IF(FALSE,A7)", "FALSE"),
    ])
    .await;
}

#[tokio::test]
async fn rule_21_an_empty_result_counts_as_empty_everywhere() {
    let mut app = app().await;
    app.write(TWO, &[("A1", "=B1"), ("A2", "=IF(TRUE,B1)"), ("A3", "=(A1)"), ("C1", "x")])
        .await
        .unwrap();
    for cell in ["A1", "A2", "A3"] {
        assert_eq!(app.says(TWO, cell).await, "", "{cell}");
    }
    app.check(&[
        ("=Two!A1+1", "1"),
        ("=Two!A3&\"x\"", "'x"),
        ("=Two!A2=\"\"", "TRUE"),
        ("=COUNT(Two!A1:A3)", "0"),
        ("=AVERAGE((Two!A1),6)", "6"),
        ("=SUMIF(Two!A1,\"=\",A2)", "2.5"),
    ])
    .await;
    assert_eq!(app.formula(TWO, "A1").await, "=B1");
    assert_eq!(app.rows(TWO, "", &[("A", "=")]).await.unwrap().len(), 3);
    assert_eq!(app.rows(TWO, "", &[("A", "<>")]).await.unwrap().len(), 0);
}

#[tokio::test]
async fn rule_22_formulas_that_are_refused() {
    let mut app = app().await;
    app.check_refused(
        "BAD_FORMULA",
        &[
            "=",
            "= ",
            "=1+",
            "=*2",
            "=+5",
            "=(1",
            "=1)",
            "=()",
            "=A1 A2",
            "=SUM(A1",
            "=1==2",
            "=1><2",
            "=#DIV/0!",
            "=#N/A",
            "=$",
            "=@A1",
            "={1}",
            "='One",
            "=SUMIF(1,1)",
            "=SUMIF(\"a\",1)",
            "=SUMIF(A1+1,1)",
            "=SUMIF((A1),1)",
            "=SUMIF(A1,1,5)",
            "=SUMIF(A1,1,A1&A2)",
            "=SUMIF(A1:A2,1,(A1))",
            "=SUM(B:B)",
            "=SUM(2:3)",
            "=SUM($B:$B)",
            "=SUM(One!B:B)",
            "=foo(B:B)",
            "=CW1",
            "=A5001",
            "=ZZZ1",
            "=SUM(A1:A5001)",
            "=SUM(A1:CW1)",
            "=A99999999999999999999",
            "=Two!CW1",
            "=100000000000",
            "=0.123456789",
            "=SUM(1,123456789012.5)",
        ],
    )
    .await;
    assert_eq!(app.version().await, 2);
    app.check(&[("=CV5000", ""), ("=COUNT(A1:CV5000)", "#CIRC!")]).await;
    app.check(&[("=99999999999.99999999", "99999999999.99999999")]).await;
}

#[tokio::test]
async fn rule_22_at_most_50_deep() {
    let mut app = app().await;
    let deep = |open: &str, close: &str, count: usize| {
        format!("={}1{}", open.repeat(count), close.repeat(count))
    };
    let parts = [("(", ")", "1"), ("SUM(", ")", "1"), ("-", "", "1"), ("foo(", ")", "#NAME?")];
    for (open, close, shown) in parts {
        app.check(&[(&deep(open, close, 50), shown)]).await;
        app.check_refused("BAD_FORMULA", &[&deep(open, close, 51)]).await;
    }
    app.check(&[(&deep("-(", ")", 25), "-1")]).await;
    app.check_refused("BAD_FORMULA", &[&deep("-(", ")", 26)]).await;
    let long = format!("=1{}", "+(1)".repeat(200));
    app.check(&[(&long, "201"), (&format!("=1{}", "+1".repeat(499)), "500")]).await;
}

#[tokio::test]
async fn rule_23_formulas_are_kept_in_one_way_of_writing() {
    let mut app = App::new().await;
    for name in ["Other sheet", "Q1", "Année", "Plain"] {
        app.add(BOOK, name).await.unwrap();
    }
    let mut wrong = Vec::new();
    for (input, wanted) in [
        ("= sum( b9:b2 ) * 0.190", "=SUM(B2:B9)*0.19"),
        ("=  ( ( a1 ) ) ", "=((A1))"),
        ("=$b$2 + b$2 + $b2", "=$B$2+B$2+$B2"),
        ("=SUM($B9:A$2)", "=SUM(A$2:$B9)"),
        ("=SUM(B$9:$A2)", "=SUM($A2:B$9)"),
        ("=SUM(c3:a5)", "=SUM(A3:C5)"),
        ("=SUM(a1:a1)", "=SUM(A1:A1)"),
        ("=if(true , \" a \"\"b \" , false)", "=IF(TRUE,\" a \"\"b \",FALSE)"),
        ("=007.500 - 00 - 1.0", "=7.5-0-1"),
        ("=q1!a1", "='Q1'!A1"),
        ("='q1'!a1", "='Q1'!A1"),
        ("='plain'!a1", "=Plain!A1"),
        ("=sumif('other SHEET'!b2:a1, \">=1.50\")", "=SUMIF('Other sheet'!A1:B2,\">=1.50\")"),
        ("='ANNÉE'!a1", "='Année'!A1"),
        ("=one!z9", "=One!Z9"),
        ("=Foo( 1 , wOrd )", "=Foo(1,wOrd)"),
        ("=1 <> 2", "=1<>2"),
        ("=- - 1", "=--1"),
        ("=average(1)+Count(1)+miN(1)+mAx(1)", "=AVERAGE(1)+COUNT(1)+MIN(1)+MAX(1)"),
        ("=a1\n&\tb1", "=A1&B1"),
    ] {
        let kept = app.write(ONE, &[("Z1", input)]).await;
        let kept = kept.map(|mut one| one.cells.remove(0).formula).unwrap_or_default();
        if kept != wanted {
            wrong.push(format!("{input:?}: wanted {wanted:?}, got {kept:?}"));
        }
    }
    assert!(wrong.is_empty(), "{}", wrong.join("\n"));
}
