//! The same request sent twice: rules 19 and 20.

use bank::contract::{
    AccountName, CreatePaymentRequest, CreateStandingOrderRequest, Frequency, PaymentStatus,
};
use tonic::Code;

use crate::common::small;
use crate::customer::{again, between, invalid, on, refused, to_payee, Answer, Customer};
use AccountName::{Current, Savings};

fn named(id: &str, request: CreatePaymentRequest) -> CreatePaymentRequest {
    CreatePaymentRequest {
        request_id: id.to_owned(),
        ..request
    }
}

fn order(id: &str) -> CreateStandingOrderRequest {
    CreateStandingOrderRequest {
        request_id: id.to_owned(),
        reference: "Rent".to_owned(),
        ..again(Frequency::Weekly, 100, "2027-03-23", "2027-04-30")
    }
}

fn used<T>() -> Answer<T> {
    refused(Code::AlreadyExists, "REQUEST_ID_USED")
}

#[tokio::test]
async fn rules_19_and_39_a_request_id_is_1_to_64_characters() {
    let mut me = Customer::new().await;
    for id in [String::new(), "a".repeat(65), "ü".repeat(65)] {
        let answer = me.send(named(&id, to_payee("payee_1", 1))).await;
        assert_eq!(answer, invalid("BAD_REQUEST_ID"));
        assert_eq!(me.send_order(order(&id)).await, invalid("BAD_REQUEST_ID"));
    }
    for id in [
        "a".to_owned(),
        "a".repeat(64),
        "ü".repeat(64),
        "🌳".repeat(64),
    ] {
        me.send(named(&id, to_payee("payee_1", 1)))
            .await
            .expect("a payment");
        me.send_order(order(&id)).await.expect("an order");
    }
}

#[tokio::test]
async fn rule_19_the_same_payment_comes_back_as_it_is_now() {
    let mut me = Customer::new().await;
    let request = named("one", to_payee("payee_1", 60_000));
    let made = me.send(request.clone()).await;
    assert_eq!(me.send(request.clone()).await, made);
    assert_eq!(me.current().await, (100_000, 40_000));
    assert_eq!(me.limit_left().await, 140_000);
    me.at("2027-03-23T06:00:00").await;
    let now = me.send(request).await.expect("the first payment");
    assert_eq!(
        (now.id.as_str(), now.status()),
        ("pay_2", PaymentStatus::Settled)
    );
    assert_eq!(me.payments(0, 1).await.expect("a list").payments.len(), 2);
}

#[tokio::test]
async fn rule_19_a_cancelled_payment_comes_back_cancelled() {
    let mut me = Customer::new().await;
    let request = named("one", on("2027-03-23", to_payee("payee_1", 60_000)));
    me.send(request.clone()).await.expect("a payment");
    let cancelled = me.cancel("pay_2").await;
    assert_eq!(me.send(request).await, cancelled);
}

/// Its day is in the past by now, but the id is looked up before the day is checked.
#[tokio::test]
async fn rule_19_the_id_is_looked_up_before_the_day_is_checked() {
    let mut me = Customer::new().await;
    let request = named("one", on("2027-03-22", to_payee("payee_1", 100)));
    me.send(request.clone()).await.expect("a payment");
    me.send_order(order("one")).await.expect("an order");
    me.at("2027-04-08T12:00:00").await;
    assert_eq!(
        me.send(request).await.expect("the first payment").id,
        "pay_2"
    );
    let found = me.send_order(order("one")).await.expect("the first order");
    assert_eq!(
        (found.id.as_str(), found.next_day.as_str()),
        ("order_1", "2027-04-13")
    );
}

#[tokio::test]
async fn rule_19_another_message_with_the_same_id_is_refused() {
    let mut me = Customer::new().await;
    let first = named("one", to_payee("payee_1", 100));
    me.send(first.clone()).await.expect("a payment");
    let mut reference = first.clone();
    reference.reference = "x".to_owned();
    let others = [
        named("one", to_payee("payee_2", 100)),
        named("one", to_payee("payee_99", 100)),
        named("one", to_payee("payee_1", 101)),
        named("one", to_payee("payee_1", 0)),
        named("one", on("2027-03-22", to_payee("payee_1", 100))),
        named("one", on("never", to_payee("payee_1", 100))),
        named("one", between(Current, Savings, 100)),
        named("one", between(Savings, Savings, 100)),
        reference,
    ];
    for other in others {
        assert_eq!(me.send(other.clone()).await, used(), "{other:?}");
    }
    assert_eq!(me.send(first).await.expect("the first").id, "pay_2");
}

#[tokio::test]
async fn rule_19_todays_date_and_no_day_are_not_the_same() {
    let mut me = Customer::new().await;
    let dated = named("one", on("2027-03-22", to_payee("payee_1", 100)));
    me.send(dated).await.expect("a payment");
    assert_eq!(
        me.send(named("one", to_payee("payee_1", 100))).await,
        used()
    );
}

#[tokio::test]
async fn rule_19_another_standing_order_with_the_same_id_is_refused() {
    let mut me = Customer::new().await;
    let made = me.send_order(order("one")).await;
    assert_eq!(me.send_order(order("one")).await, made);
    let changes: [fn(&mut CreateStandingOrderRequest); 8] = [
        |one| one.payee_id = "payee_2".to_owned(),
        |one| one.cents = 101,
        |one| one.cents = 0,
        |one| one.reference = String::new(),
        |one| one.frequency = Frequency::Monthly.into(),
        |one| one.frequency = Frequency::Unspecified.into(),
        |one| one.first_day = "2027-03-24".to_owned(),
        |one| one.last_day = String::new(),
    ];
    for change in changes {
        let mut other = order("one");
        change(&mut other);
        assert_eq!(me.send_order(other.clone()).await, used(), "{other:?}");
    }
    assert_eq!(me.orders().await.len(), 1);
}

#[tokio::test]
async fn rule_19_a_cancelled_order_comes_back_cancelled() {
    let mut me = Customer::new().await;
    me.send_order(order("one")).await.expect("an order");
    let cancelled = me.cancel_order("order_1").await;
    assert_eq!(me.send_order(order("one")).await, cancelled);
}

#[tokio::test]
async fn rule_19_ids_are_kept_until_the_next_reset() {
    let mut me = Customer::new().await;
    me.send(named("one", to_payee("payee_1", 100)))
        .await
        .expect("a payment");
    me.send_order(order("one")).await.expect("an order");
    me.at("2028-06-01T12:00:00").await;
    assert_eq!(
        me.send(named("one", to_payee("payee_1", 101))).await,
        used()
    );
    me.app.reset(&small()).await;
    let made = me.send(named("one", to_payee("payee_1", 101))).await;
    assert_eq!(made.expect("a new payment").cents, 101);
    let mut other = order("one");
    other.cents = 7;
    assert_eq!(me.send_order(other).await.expect("a new order").cents, 7);
}

#[tokio::test]
async fn rule_20_the_id_of_a_refused_request_is_free() {
    let mut me = Customer::new().await;
    let refusals = [
        (to_payee("payee_1", 0), "BAD_AMOUNT"),
        (to_payee("payee_9", 1), "NO_PAYEE"),
        (to_payee("payee_1", 100_001), "NO_MONEY"),
    ];
    for (request, code) in refusals {
        let (_, found) = me.send(named("one", request)).await.expect_err("a refusal");
        assert_eq!(found, code);
    }
    me.send(named("one", to_payee("payee_1", 100)))
        .await
        .expect("a payment");
    let mut wrong = order("two");
    wrong.payee_id = "payee_9".to_owned();
    assert_eq!(
        me.send_order(wrong).await,
        refused(Code::NotFound, "NO_PAYEE")
    );
    me.send_order(order("two")).await.expect("an order");
}

#[tokio::test]
async fn rule_20_the_same_request_works_once_the_money_is_there() {
    let mut me = Customer::new().await;
    let request = named("one", to_payee("payee_1", 100_001));
    let refusal = refused(Code::FailedPrecondition, "NO_MONEY");
    assert_eq!(me.send(request.clone()).await, refusal);
    me.receive(1).await;
    me.send(request).await.expect("a payment");
}

#[tokio::test]
async fn rule_20_payments_and_orders_keep_their_ids_apart() {
    let mut me = Customer::new().await;
    me.send(named("one", to_payee("payee_1", 100)))
        .await
        .expect("a payment");
    me.send_order(order("one")).await.expect("an order");
    assert_eq!(me.orders().await.len(), 1);
}

#[tokio::test]
async fn rules_19_and_38_an_unknown_number_is_refused_before_the_id_is_looked_up() {
    let mut me = Customer::new().await;
    let request = named("one", to_payee("payee_1", 1));
    me.send(request.clone()).await.expect("a payment");
    let unknown = CreatePaymentRequest {
        to_account: 9,
        ..request
    };
    assert_eq!(me.send(unknown).await, invalid("BAD_ACCOUNT"));
    me.send_order(order("one")).await.expect("an order");
    let unknown = CreateStandingOrderRequest {
        frequency: 9,
        ..order("one")
    };
    assert_eq!(me.send_order(unknown).await, invalid("BAD_FREQUENCY"));
}
