//! Statements, lists and the order of errors: rules 34 to 39, and every error code.

use axum::http::Method;
use bank::contract::{AccountName, Frequency, GetStatementRequest, PaymentStatus};
use serde_json::{json, Value};
use tonic::Code;

use crate::customer::{again, between, holding, invalid, on, refused, to_payee, Customer};
use AccountName::{Current, Savings};

fn from_to(from: &str, to: &str) -> GetStatementRequest {
    GetStatementRequest {
        account: Current.into(),
        from_day: from.to_owned(),
        to_day: to.to_owned(),
        contains: String::new(),
    }
}

async fn found(me: &mut Customer, contains: &str) -> Vec<i64> {
    let request = GetStatementRequest {
        contains: contains.to_owned(),
        ..from_to("2027-03-22", "2027-03-22")
    };
    let entries = me.statement(request).await.expect("a statement");
    entries.into_iter().map(|one| one.cents).collect()
}

#[tokio::test]
async fn rule_34_both_days_are_included() {
    let mut me = Customer::new().await;
    for (cents, at) in [
        (1, "2027-03-22T22:59:59Z"),
        (2, "2027-03-22T23:00:00Z"),
        (3, "2027-03-23T22:59:59Z"),
        (4, "2027-03-23T23:00:00Z"),
    ] {
        me.app.forward(at).await;
        me.receive(cents).await;
    }
    for (from, to, expected) in [
        ("2027-03-22", "2027-03-22", vec![1]),
        ("2027-03-23", "2027-03-23", vec![2, 3]),
        ("2027-03-22", "2027-03-23", vec![1, 2, 3]),
        ("2027-03-24", "2027-12-31", vec![4]),
        ("2027-03-25", "2027-12-31", vec![]),
        ("2026-12-31", "2027-02-28", vec![]),
    ] {
        let entries = me.statement(from_to(from, to)).await.expect("a statement");
        let cents: Vec<i64> = entries.iter().map(|one| one.cents).collect();
        assert_eq!(cents, expected, "{from} to {to}");
    }
    let entries = me.entries(Current).await;
    let after: Vec<_> = entries.iter().map(|one| one.balance_after).collect();
    assert_eq!(after, [100_001, 100_003, 100_006, 100_010].map(Some));
}

#[tokio::test]
async fn rule_34_the_days_are_needed_in_order_and_366_apart_at_most() {
    let mut me = Customer::new().await;
    for (from, to) in [
        ("", "2027-03-22"),
        ("2027-03-22", ""),
        ("", ""),
        ("2027-03-22", "2027-03-21"),
        ("2027-03-22", "2028-03-23"),
        ("2026-03-22", "2027-03-24"),
        ("2027-03-22", "2027-03-32"),
        ("2027-02-29", "2027-03-22"),
        ("-262143-01-01", "-262143-01-01"),
    ] {
        assert_eq!(
            me.statement(from_to(from, to)).await,
            invalid("BAD_DAY"),
            "{from} to {to}"
        );
    }
    for (from, to) in [("2027-03-22", "2028-03-22"), ("2026-03-22", "2027-03-23")] {
        me.statement(from_to(from, to)).await.expect("a statement");
    }
}

#[tokio::test]
async fn rule_34_a_statement_needs_its_account() {
    let mut me = Customer::new().await;
    for account in [0, 3, -1] {
        let request = GetStatementRequest {
            account,
            ..from_to("2027-03-22", "2027-03-22")
        };
        assert_eq!(me.statement(request).await, invalid("BAD_ACCOUNT"));
    }
}

#[tokio::test]
async fn rule_35_contains_looks_in_the_name_and_the_reference() {
    let mut me = Customer::new().await;
    for (cents, payer, reference) in [
        (1, "Bäckerei GRÜN", "Rolls"),
        (2, "Work", "shop for a grünen day"),
        (3, "Nobody", "100% off_"),
    ] {
        let what = json!({"name": "money_in", "cents": cents, "payer": payer,
            "iban": "DE00200000000000000001", "reference": reference});
        me.app.happen(&what).await;
    }
    for (contains, expected) in [
        ("", vec![1, 2, 3]),
        ("grün", vec![1, 2]),
        ("GRÜN", vec![1, 2]),
        ("rOLLs", vec![1]),
        ("workshop", vec![]),
        ("%", vec![3]),
        ("_", vec![3]),
        ("DE00", vec![]),
        ("pay", vec![]),
    ] {
        assert_eq!(found(&mut me, contains).await, expected, "{contains}");
    }
}

#[tokio::test]
async fn rule_35_a_filtered_entry_keeps_its_balance() {
    let mut me = Customer::new().await;
    me.receive(5).await;
    me.pay(between(Current, Savings, 7)).await;
    let request = GetStatementRequest {
        contains: "savings".to_owned(),
        ..from_to("2027-03-22", "2027-03-22")
    };
    let entries = me.statement(request).await.expect("a statement");
    assert_eq!(entries.len(), 1);
    assert_eq!(entries[0].balance_after, Some(99_998));
}

#[tokio::test]
async fn rule_36_a_refused_request_changes_nothing() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 100)).await;
    let before = me.app.changes().await;
    let accounts = me.accounts().await;
    me.ask(to_payee("payee_1", 99_901))
        .await
        .expect_err("no money");
    me.ask(to_payee("payee_9", 1)).await.expect_err("no payee");
    me.ask(on("2027-03-21", to_payee("payee_1", 1)))
        .await
        .expect_err("a bad day");
    me.ask_order(again(Frequency::Weekly, 1, "2027-03-22", ""))
        .await
        .expect_err("a bad day");
    me.add("Ann", "DE00300000000000000001")
        .await
        .expect_err("a known payee");
    me.cancel("pay_1").await.expect_err("too late");
    me.cancel_order("order_1").await.expect_err("no order");
    assert_eq!(me.app.changes().await, before);
    assert_eq!(me.accounts().await, accounts);
    assert_eq!(me.pay(to_payee("payee_1", 1)).await.id, "pay_3");
    let order = again(Frequency::Weekly, 1, "2027-03-23", "");
    assert_eq!(me.order(order).await.id, "order_1");
    assert_eq!(
        me.add("Cy", "DE00300000000000000003")
            .await
            .expect("a payee")
            .id,
        "payee_3"
    );
}

/// The numbers of the payments on a page, and whether more follow.
async fn page(me: &mut Customer, status: PaymentStatus, number: i32) -> (Vec<String>, bool) {
    let reply = me.payments(status.into(), number).await.expect("a page");
    let ids = reply.payments.into_iter().map(|one| one.id).collect();
    (ids, reply.more.expect("always sent"))
}

fn numbers(from: u32, to: u32) -> Vec<String> {
    (to..=from).rev().map(|one| format!("pay_{one}")).collect()
}

#[tokio::test]
async fn rule_37_fifty_payments_are_a_page() {
    let mut me = Customer::new().await;
    let any = PaymentStatus::Unspecified;
    for _ in 2..=50 {
        me.pay(to_payee("payee_1", 1)).await;
    }
    assert_eq!(page(&mut me, any, 1).await, (numbers(50, 1), false));
    assert_eq!(page(&mut me, any, 2).await, (vec![], false));
    me.pay(to_payee("payee_1", 1)).await;
    assert_eq!(page(&mut me, any, 0).await, (numbers(51, 2), true));
    assert_eq!(page(&mut me, any, 1).await, (numbers(51, 2), true));
    assert_eq!(page(&mut me, any, 2).await, (numbers(1, 1), false));
    assert_eq!(page(&mut me, any, 3).await, (vec![], false));
    assert_eq!(page(&mut me, any, i32::MAX).await, (vec![], false));
    assert_eq!(
        page(&mut me, PaymentStatus::Pending, 1).await,
        (numbers(51, 2), false)
    );
    for number in [-1, i32::MIN] {
        assert_eq!(me.payments(0, number).await, invalid("BAD_PAGE"));
    }
}

#[tokio::test]
async fn rule_37_payments_are_kept_by_status() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 1)).await;
    me.pay(on("2027-03-23", to_payee("payee_1", 900_000))).await;
    me.at("2027-03-23T06:00:00").await;
    me.pay(to_payee("payee_1", 1)).await;
    me.pay(on("2027-03-24", to_payee("payee_1", 1))).await;
    me.pay(to_payee("payee_1", 1)).await;
    me.cancel("pay_6").await.expect("cancelled");
    for (status, ids) in [
        (PaymentStatus::Settled, vec!["pay_2", "pay_1"]),
        (PaymentStatus::Failed, vec!["pay_3"]),
        (PaymentStatus::Pending, vec!["pay_4"]),
        (PaymentStatus::Scheduled, vec!["pay_5"]),
        (PaymentStatus::Cancelled, vec!["pay_6"]),
    ] {
        let ids: Vec<String> = ids.into_iter().map(str::to_owned).collect();
        assert_eq!(page(&mut me, status, 1).await, (ids, false));
    }
    for status in [6, -1] {
        assert_eq!(me.payments(status, 1).await, invalid("BAD_STATUS"));
    }
}

#[tokio::test]
async fn rule_37_pending_card_payments_are_on_the_first_page_newest_first() {
    let mut me = Customer::new().await;
    me.charge(1, "First").await;
    me.charge(900_000, "Declined").await;
    me.at("2027-03-23T12:00:00").await;
    me.charge(2, "Second").await;
    me.charge(3, "Third").await;
    for (status, number, expected) in [
        (
            PaymentStatus::Unspecified,
            0,
            vec!["Third", "Second", "First"],
        ),
        (PaymentStatus::Pending, 1, vec!["Third", "Second", "First"]),
        (PaymentStatus::Unspecified, 2, vec![]),
        (PaymentStatus::Pending, 2, vec![]),
        (PaymentStatus::Settled, 1, vec![]),
        (PaymentStatus::Scheduled, 1, vec![]),
    ] {
        let reply = me.payments(status.into(), number).await.expect("a page");
        let names: Vec<_> = reply
            .card_payments
            .iter()
            .map(|one| one.name.as_str())
            .collect();
        assert_eq!(names, expected, "{status:?} {number}");
    }
    me.at("2027-03-24T06:00:00").await;
    let reply = me.payments(0, 1).await.expect("a page");
    let second = &reply.card_payments[1];
    assert_eq!(reply.card_payments.len(), 2);
    assert_eq!((second.name.as_str(), second.cents), ("Second", 2));
    assert_eq!(
        (second.day.as_str(), second.settles.as_str()),
        ("2027-03-23", "2027-03-25")
    );
}

#[tokio::test]
async fn rule_37_payees_and_orders_go_by_number() {
    let mut me = Customer::new().await;
    for number in 3..=11 {
        let iban = format!("DE00300000000000000{number:03}");
        me.add(&format!("Payee {}", 20 - number), &iban)
            .await
            .expect("a payee");
        me.order(again(Frequency::Weekly, number, "2027-03-23", ""))
            .await;
    }
    me.order(again(Frequency::Weekly, 1, "2027-03-23", ""))
        .await;
    let payees: Vec<String> = me.payees("").await.into_iter().map(|one| one.id).collect();
    let expected: Vec<String> = (1..=11).map(|one| format!("payee_{one}")).collect();
    assert_eq!(payees, expected);
    let orders: Vec<String> = me.orders().await.into_iter().map(|one| one.id).collect();
    let expected: Vec<String> = (1..=10).map(|one| format!("order_{one}")).collect();
    assert_eq!(orders, expected);
}

/// Starts with everything wrong and puts right one thing at a time, in the order of rule 38.
#[tokio::test]
async fn rule_38_the_first_thing_wrong_with_a_payment_is_the_error() {
    let mut me = Customer::with(holding(250_000, 1)).await;
    let mut request = bank::contract::CreatePaymentRequest {
        request_id: String::new(),
        from_account: 0,
        payee_id: "payee_9".to_owned(),
        to_account: 9,
        cents: 0,
        reference: "a".repeat(141),
        day: "never".to_owned(),
    };
    assert_eq!(me.send(request.clone()).await, invalid("BAD_ACCOUNT"));
    request.to_account = 0;
    assert_eq!(me.send(request.clone()).await, invalid("BAD_REQUEST_ID"));
    request.request_id = "one".to_owned();
    assert_eq!(me.send(request.clone()).await, invalid("BAD_ACCOUNT"));
    request.from_account = Current.into();
    assert_eq!(me.send(request.clone()).await, invalid("BAD_AMOUNT"));
    request.cents = 250_001;
    assert_eq!(me.send(request.clone()).await, invalid("BAD_TEXT"));
    request.reference = String::new();
    assert_eq!(me.send(request.clone()).await, invalid("BAD_DAY"));
    request.day = String::new();
    assert_eq!(
        me.send(request.clone()).await,
        refused(Code::NotFound, "NO_PAYEE")
    );
    request.payee_id = "payee_1".to_owned();
    assert_eq!(
        me.send(request.clone()).await,
        refused(Code::FailedPrecondition, "NO_MONEY")
    );
    request.cents = 250_000;
    assert_eq!(
        me.send(request.clone()).await,
        refused(Code::FailedPrecondition, "OVER_LIMIT")
    );
    request.cents = 200_000;
    me.send(request).await.expect("nothing is wrong now");
}

#[tokio::test]
async fn rule_38_the_first_thing_wrong_with_an_order_is_the_error() {
    let mut me = Customer::new().await;
    let mut request = bank::contract::CreateStandingOrderRequest {
        request_id: String::new(),
        payee_id: "payee_9".to_owned(),
        cents: 0,
        reference: "a".repeat(141),
        frequency: 9,
        first_day: "never".to_owned(),
        last_day: "2027-03-01".to_owned(),
    };
    assert_eq!(
        me.send_order(request.clone()).await,
        invalid("BAD_FREQUENCY")
    );
    request.frequency = 0;
    assert_eq!(
        me.send_order(request.clone()).await,
        invalid("BAD_REQUEST_ID")
    );
    request.request_id = "one".to_owned();
    assert_eq!(me.send_order(request.clone()).await, invalid("BAD_AMOUNT"));
    request.cents = 1;
    assert_eq!(me.send_order(request.clone()).await, invalid("BAD_TEXT"));
    request.reference = String::new();
    assert_eq!(
        me.send_order(request.clone()).await,
        invalid("BAD_FREQUENCY")
    );
    request.frequency = Frequency::Weekly.into();
    assert_eq!(me.send_order(request.clone()).await, invalid("BAD_DAY"));
    request.first_day = "2027-03-23".to_owned();
    assert_eq!(me.send_order(request.clone()).await, invalid("BAD_DAY"));
    request.last_day = String::new();
    assert_eq!(
        me.send_order(request.clone()).await,
        refused(Code::NotFound, "NO_PAYEE")
    );
    request.payee_id = "payee_1".to_owned();
    me.send_order(request).await.expect("nothing is wrong now");
}

#[tokio::test]
async fn rule_38_the_fields_of_the_other_calls_go_in_order_too() {
    let mut me = Customer::new().await;
    assert_eq!(me.add("", "").await, invalid("BAD_TEXT"));
    assert_eq!(
        me.add("", "DE00300000000000000001").await,
        invalid("BAD_TEXT")
    );
    assert_eq!(me.payments(9, -1).await, invalid("BAD_STATUS"));
    let mut request = from_to("", "");
    request.account = 0;
    assert_eq!(me.statement(request).await, invalid("BAD_ACCOUNT"));
}

#[tokio::test]
async fn a_record_is_found_only_by_its_exact_id() {
    let mut me = Customer::new().await;
    me.order(again(Frequency::Weekly, 1, "2027-03-23", ""))
        .await;
    for number in [
        "",
        "0",
        "01",
        "+1",
        " 1",
        "1 ",
        "99",
        "-1",
        "18446744073709551617",
    ] {
        let id = format!("pay_{number}");
        assert_eq!(
            me.payment(&id).await,
            refused(Code::NotFound, "NO_PAYMENT"),
            "{id}"
        );
        assert_eq!(
            me.cancel(&id).await,
            refused(Code::NotFound, "NO_PAYMENT"),
            "{id}"
        );
        let id = format!("order_{number}");
        assert_eq!(
            me.cancel_order(&id).await,
            refused(Code::NotFound, "NO_ORDER"),
            "{id}"
        );
        let id = format!("payee_{number}");
        let answer = me.ask(to_payee(&id, 1)).await;
        assert_eq!(answer, refused(Code::NotFound, "NO_PAYEE"), "{id}");
    }
    assert_eq!(me.payment("").await, refused(Code::NotFound, "NO_PAYMENT"));
    assert_eq!(
        me.payment("PAY_1").await,
        refused(Code::NotFound, "NO_PAYMENT")
    );
    assert_eq!(
        me.payment("order_1").await,
        refused(Code::NotFound, "NO_PAYMENT")
    );
    assert_eq!(
        me.cancel_order("pay_1").await,
        refused(Code::NotFound, "NO_ORDER")
    );
}

#[tokio::test]
async fn reading_changes_nothing() {
    let mut me = Customer::new().await;
    me.accounts().await;
    me.entries(Savings).await;
    me.payees("").await;
    me.payments(0, 1).await.expect("a list");
    me.payment("pay_1").await.expect("a payment");
    me.orders().await;
    let changes = me.app.control(Method::GET, "/changes", &Value::Null).await;
    assert_eq!(changes, json!({"changes": []}));
}
