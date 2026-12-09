//! The card, and the order of things at 06:00: rules 30 to 33.

use bank::contract::{AccountName, Failure, Frequency, PaymentStatus};
use serde_json::{json, Value};

use crate::common::small;
use crate::customer::{again, between, holding, on, to_payee, Customer};
use AccountName::{Current, Savings};

/// The amounts on current's statement, in the order they were written.
async fn written(me: &mut Customer) -> Vec<i64> {
    let entries = me.entries(Current).await.into_iter();
    entries.map(|one| one.cents).collect()
}

/// Made, and the second working day after.
#[tokio::test]
async fn rule_30_a_card_payment_settles_on_the_second_working_day() {
    let days = [
        ("2027-03-22T09:00:00", "2027-03-24"),
        ("2027-03-23T00:00:00", "2027-03-25"),
        ("2027-03-23T23:59:59", "2027-03-25"),
        ("2027-03-24T00:00:00", "2027-03-30"),
        ("2027-03-25T12:00:00", "2027-03-31"),
        ("2027-03-26T12:00:00", "2027-03-31"),
        ("2027-03-28T12:00:00", "2027-03-31"),
        ("2027-03-29T12:00:00", "2027-03-31"),
        ("2027-04-02T12:00:00", "2027-04-06"),
        ("2027-04-04T12:00:00", "2027-04-06"),
        ("2027-10-29T12:00:00", "2027-11-02"),
    ];
    let mut me = Customer::new().await;
    for (made, settles) in days {
        me.app.reset(&small()).await;
        me.at(made).await;
        let record = me.charge(2_500, "Shop").await;
        assert_eq!(record["status"], "PENDING");
        assert_eq!(
            (&record["day"], &record["settles"]),
            (&json!(made[..10]), &json!(settles))
        );
        me.at(&format!("{settles}T05:59:59")).await;
        assert_eq!(me.current().await, (100_000, 97_500), "{made}");
        me.at(&format!("{settles}T06:00:00")).await;
        assert_eq!(me.current().await, (97_500, 97_500), "{made}");
        assert_eq!(me.entries(Current).await[0].day, settles);
        assert_eq!(me.payments(0, 1).await.expect("a list").card_payments, []);
    }
}

#[tokio::test]
async fn rule_31_a_card_payment_is_declined_without_the_money() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 40_000)).await;
    let declined = me.charge(60_001, "Shop").await;
    assert_eq!(
        (&declined["status"], &declined["settles"]),
        (&json!("DECLINED"), &Value::Null)
    );
    assert_eq!(me.charge(60_000, "Shop").await["status"], "PENDING");
    assert_eq!(me.current().await, (100_000, 0));
}

#[tokio::test]
async fn rule_31_a_declined_payment_leaves_only_its_record() {
    let mut me = Customer::new().await;
    let before = me.accounts().await;
    me.charge(100_001, "Shop").await;
    assert_eq!(me.accounts().await, before);
    assert_eq!(me.payments(0, 1).await.expect("a list").card_payments, []);
    me.at("2027-03-31T12:00:00").await;
    assert!(written(&mut me).await.is_empty());
    let changes = me.app.changes().await;
    let [only] = changes.as_slice() else {
        panic!("one record");
    };
    assert_eq!(
        (&only["kind"], &only["after"]["status"]),
        (&json!("card_payment"), &json!("DECLINED"))
    );
}

#[tokio::test]
async fn rules_31_and_32_a_frozen_card_pays_nothing_new_and_settles_the_old() {
    let mut me = Customer::new().await;
    me.charge(1_000, "Old").await;
    let frozen = me.freeze(true).await;
    assert_eq!(
        (frozen.last_digits.as_str(), frozen.frozen),
        ("1234", Some(true))
    );
    assert_eq!(me.accounts().await.card, Some(frozen));
    assert_eq!(me.charge(1, "New").await["status"], "DECLINED");
    me.pay(to_payee("payee_1", 10)).await;
    me.at("2027-03-24T06:00:00").await;
    assert_eq!(written(&mut me).await, [-10, -1_000]);
    assert_eq!(me.freeze(false).await.frozen, Some(false));
    assert_eq!(me.charge(1, "New").await["status"], "PENDING");
}

#[tokio::test]
async fn rule_32_freezing_a_frozen_card_changes_nothing() {
    let mut me = Customer::new().await;
    assert_eq!(me.freeze(false).await.frozen, Some(false));
    assert!(me.app.changes().await.is_empty());
    let first = me.freeze(true).await;
    let changes = me.app.changes().await;
    assert_eq!(me.freeze(true).await, first);
    assert_eq!(me.app.changes().await, changes);
}

/// Everything is made in the same second, so only the order of the calls can decide.
#[tokio::test]
async fn rule_33_payments_and_card_payments_settle_in_the_order_they_were_made() {
    let mut me = Customer::new().await;
    for cents in [1, 3, 5, 7] {
        me.pay(on("2027-03-23", to_payee("payee_1", cents))).await;
        me.charge(cents + 1, "Shop").await;
    }
    me.at("2027-03-24T06:00:00").await;
    assert_eq!(written(&mut me).await, [-1, -2, -3, -4, -5, -6, -7, -8]);
    me.app.reset(&small()).await;
    for cents in [1, 3, 5, 7] {
        me.charge(cents, "Shop").await;
        me.pay(on("2027-03-23", to_payee("payee_1", cents + 1)))
            .await;
    }
    me.at("2027-03-24T06:00:00").await;
    assert_eq!(written(&mut me).await, [-1, -2, -3, -4, -5, -6, -7, -8]);
}

/// All settle on Tuesday 30 March: made on Monday, Wednesday, Thursday, and over Easter.
#[tokio::test]
async fn rule_33_a_scheduled_payment_was_made_when_it_was_asked_for() {
    let mut me = Customer::new().await;
    me.at("2027-03-23T12:00:00").await;
    me.pay(on("2027-03-25", to_payee("payee_1", 1))).await;
    me.at("2027-03-24T12:00:00").await;
    me.charge(2, "Shop").await;
    me.pay(on("2027-03-25", to_payee("payee_2", 3))).await;
    me.at("2027-03-25T12:00:00").await;
    me.pay(to_payee("payee_1", 4)).await;
    me.at("2027-03-28T12:00:00").await;
    me.pay(to_payee("payee_2", 5)).await;
    me.at("2027-03-30T06:00:00").await;
    assert_eq!(written(&mut me).await, [-1, -2, -3, -4, -5]);
}

#[tokio::test]
async fn rule_33_a_payment_of_an_order_was_made_at_six() {
    let mut me = Customer::new().await;
    me.order(again(Frequency::Weekly, 2, "2027-03-25", ""))
        .await;
    me.at("2027-03-24T12:00:00").await;
    me.charge(1, "Shop").await;
    me.at("2027-03-25T06:00:00").await;
    me.pay(to_payee("payee_2", 3)).await;
    me.at("2027-03-30T06:00:00").await;
    assert_eq!(written(&mut me).await, [-1, -2, -3]);
}

/// A closed account frees its money in the first part of the morning, in time for the second.
#[tokio::test]
async fn rule_33_money_freed_at_six_can_go_out_at_six() {
    let mut me = Customer::new().await;
    me.pay(on("2027-03-23", to_payee("payee_2", 100_000))).await;
    me.pay(to_payee("payee_1", 100_000)).await;
    me.close("DE00300000000000000001").await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Pending);
    assert_eq!(me.status("pay_3").await, PaymentStatus::Failed);
}

#[tokio::test]
async fn rule_33_scheduled_payments_go_out_by_number_and_then_the_orders() {
    let mut me = Customer::with(holding(100, 1_000)).await;
    me.order(again(Frequency::Weekly, 600, "2027-03-23", ""))
        .await;
    me.order(again(Frequency::Weekly, 600, "2027-03-23", ""))
        .await;
    me.pay(on("2027-03-23", to_payee("payee_1", 101))).await;
    me.pay(on("2027-03-23", between(Savings, Current, 1_000)))
        .await;
    me.pay(on("2027-03-23", to_payee("payee_1", 102))).await;
    me.at("2027-03-23T06:00:00").await;
    let mut seen = Vec::new();
    for number in 2..=6 {
        let one = me
            .payment(&format!("pay_{number}"))
            .await
            .expect("a payment");
        seen.push((one.status(), one.failure(), one.standing_order_id));
    }
    let outcome = |status, failure, order: &str| (status, failure, order.to_owned());
    let expected = [
        outcome(PaymentStatus::Failed, Failure::NoMoney, ""),
        outcome(PaymentStatus::Settled, Failure::Unspecified, ""),
        outcome(PaymentStatus::Pending, Failure::Unspecified, ""),
        outcome(PaymentStatus::Pending, Failure::Unspecified, "order_1"),
        outcome(PaymentStatus::Failed, Failure::NoMoney, "order_2"),
    ];
    assert_eq!(seen, expected);
}

/// Payment 10 must not go out before payment 9, as it would if the ids were compared as text.
#[tokio::test]
async fn rule_33_number_10_comes_after_number_9() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    for number in 2..=11 {
        me.pay(on("2027-03-23", between(Current, Savings, number)))
            .await;
    }
    for number in 1..=11 {
        me.order(again(
            Frequency::Weekly,
            100 + number,
            "2027-03-23",
            "2027-03-23",
        ))
        .await;
    }
    me.at("2027-03-24T06:00:00").await;
    let numbers = (2..=11).map(|one| -one).chain((101..=111).map(|one| -one));
    assert_eq!(written(&mut me).await, numbers.collect::<Vec<i64>>());
}
