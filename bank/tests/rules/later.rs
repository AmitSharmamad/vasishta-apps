//! Later days, the daily limit and cancelling: rules 11 to 18, and 21.

use axum::http::Method;
use bank::contract::{AccountName, Failure, Frequency, Payment, PaymentStatus};
use serde_json::Value;
use tonic::Code;

use crate::common::small;
use crate::customer::{again, between, holding, invalid, on, refused, to_payee, Customer};
use AccountName::{Current, Savings};

async fn seen(me: &mut Customer, id: &str) -> Payment {
    me.payment(id).await.expect("the payment")
}

#[tokio::test]
async fn rule_11_a_day_is_today_to_365_days_later() {
    let mut me = Customer::new().await;
    for day in ["2027-03-21", "2028-03-22", "2026-03-22"] {
        assert_eq!(
            me.ask(on(day, to_payee("payee_1", 1))).await,
            invalid("BAD_DAY"),
            "{day}"
        );
    }
    let today = me.pay(on("2027-03-22", to_payee("payee_1", 1))).await;
    assert_eq!(today.status(), PaymentStatus::Pending);
    let latest = me.pay(on("2028-03-21", to_payee("payee_1", 1))).await;
    assert_eq!(latest.status(), PaymentStatus::Scheduled);
}

#[tokio::test]
async fn rule_11_a_day_is_written_one_way_only() {
    let mut me = Customer::new().await;
    let wrong = [
        "2027-3-31",
        "2027-04-31",
        "2027-02-29",
        "31.03.2027",
        "2027-03-31T00:00:00Z",
        " 2027-03-31",
        "2027-03-31 ",
        "+2027-03-31",
        "20270331",
        "tomorrow",
        "2027-03",
        "２０２７-03-31",
    ];
    for day in wrong {
        assert_eq!(
            me.ask(on(day, to_payee("payee_1", 1))).await,
            invalid("BAD_DAY"),
            "{day}"
        );
    }
}

#[tokio::test]
async fn rule_11_today_is_the_day_in_berlin() {
    let mut me = Customer::new().await;
    me.app.forward("2027-03-22T22:59:59Z").await;
    assert_eq!(me.accounts().await.today, "2027-03-22");
    me.app.forward("2027-03-22T23:00:00Z").await;
    assert_eq!(me.accounts().await.today, "2027-03-23");
    let refusal = invalid("BAD_DAY");
    assert_eq!(
        me.ask(on("2027-03-22", to_payee("payee_1", 1))).await,
        refusal
    );
    me.app.forward("2027-03-28T21:59:59Z").await;
    assert_eq!(me.accounts().await.today, "2027-03-28");
    me.app.forward("2027-03-28T22:00:00Z").await;
    assert_eq!(me.accounts().await.today, "2027-03-29");
}

#[tokio::test]
async fn rule_12_a_later_payment_holds_nothing_and_checks_nothing() {
    let mut me = Customer::new().await;
    let later = me.pay(on("2027-03-23", to_payee("payee_1", 900_000))).await;
    assert_eq!(later.status(), PaymentStatus::Scheduled);
    let moved = me
        .pay(on("2027-03-23", between(Savings, Current, 900_000)))
        .await;
    assert_eq!(moved.status(), PaymentStatus::Scheduled);
    assert_eq!(me.current().await, (100_000, 100_000));
    assert_eq!(me.savings().await, (50_000, 50_000));
    assert_eq!(me.limit_left().await, 200_000);
}

/// The day asked for, the day it goes out, and the day it settles.
#[tokio::test]
async fn rule_13_a_later_payment_goes_out_at_six_on_a_working_day() {
    let days = [
        ("2027-03-23", "2027-03-23", "2027-03-24"),
        ("2027-03-25", "2027-03-25", "2027-03-30"),
        ("2027-03-26", "2027-03-30", "2027-03-31"),
        ("2027-03-27", "2027-03-30", "2027-03-31"),
        ("2027-03-28", "2027-03-30", "2027-03-31"),
        ("2027-03-29", "2027-03-30", "2027-03-31"),
        ("2027-03-30", "2027-03-30", "2027-03-31"),
        ("2027-04-02", "2027-04-02", "2027-04-05"),
        ("2027-04-03", "2027-04-05", "2027-04-06"),
        ("2027-10-30", "2027-11-01", "2027-11-02"),
    ];
    let mut me = Customer::new().await;
    for (day, goes_out, settles) in days {
        me.app.reset(&small()).await;
        for (id, request, arrives) in [
            ("pay_2", to_payee("payee_1", 100), settles),
            ("pay_3", between(Current, Savings, 100), goes_out),
        ] {
            let made = me.pay(on(day, request)).await;
            let shown = (made.id.as_str(), made.day.as_str(), made.goes_out.as_str());
            assert_eq!(shown, (id, day, goes_out));
            assert_eq!(made.settles, arrives, "{day}");
        }
        me.at(&format!("{goes_out}T05:59:59")).await;
        assert_eq!(me.status("pay_2").await, PaymentStatus::Scheduled, "{day}");
        assert_eq!(me.status("pay_3").await, PaymentStatus::Scheduled, "{day}");
        me.at(&format!("{goes_out}T06:00:00")).await;
        let sent = seen(&mut me, "pay_2").await;
        assert_eq!(
            (sent.status(), sent.settles.as_str()),
            (PaymentStatus::Pending, settles)
        );
        assert_eq!((sent.day.as_str(), sent.goes_out.as_str()), (day, goes_out));
        assert_eq!(sent.made_at, "2027-03-22T08:00:00Z");
        assert_eq!(me.status("pay_3").await, PaymentStatus::Settled);
        assert_eq!(me.current().await, (99_900, 99_800));
        me.at(&format!("{settles}T06:00:00")).await;
        assert_eq!(me.status("pay_2").await, PaymentStatus::Settled, "{day}");
    }
}

#[tokio::test]
async fn rule_14_a_later_payment_without_money_fails_once_and_for_all() {
    let mut me = Customer::new().await;
    me.pay(on("2027-03-23", to_payee("payee_1", 100_001))).await;
    me.pay(on("2027-03-23", between(Savings, Current, 50_001)))
        .await;
    me.pay(on("2027-03-23", to_payee("payee_1", 100_000))).await;
    me.at("2027-03-23T06:00:00").await;
    for id in ["pay_2", "pay_3"] {
        let failed = seen(&mut me, id).await;
        assert_eq!(
            (failed.status(), failed.failure()),
            (PaymentStatus::Failed, Failure::NoMoney)
        );
        assert_eq!(
            (failed.settles.as_str(), failed.goes_out.as_str()),
            ("", "2027-03-23")
        );
    }
    assert_eq!(me.status("pay_4").await, PaymentStatus::Pending);
    me.receive(1_000_000).await;
    me.at("2027-03-31T12:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Failed);
}

#[tokio::test]
async fn rule_14_the_limit_fails_a_later_payment_unless_the_money_lacks_too() {
    let mut me = Customer::with(holding(300_000, 1)).await;
    for cents in [200_001, 300_001, 200_000, 1, 100_001] {
        me.pay(on("2027-03-23", to_payee("payee_1", cents))).await;
    }
    me.at("2027-03-23T06:00:00").await;
    let expected = [
        (PaymentStatus::Failed, Failure::OverLimit),
        (PaymentStatus::Failed, Failure::NoMoney),
        (PaymentStatus::Pending, Failure::Unspecified),
        (PaymentStatus::Failed, Failure::OverLimit),
        (PaymentStatus::Failed, Failure::NoMoney),
    ];
    for (place, outcome) in expected.into_iter().enumerate() {
        let one = seen(&mut me, &format!("pay_{}", place + 2)).await;
        assert_eq!((one.status(), one.failure()), outcome, "{}", one.id);
        assert_eq!(one.settles.is_empty(), outcome.0 == PaymentStatus::Failed);
    }
}

#[tokio::test]
async fn rules_15_and_17_the_limit_is_200000_cents_to_the_cent() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    assert_eq!(me.accounts().await.daily_limit, 200_000);
    let refusal = refused(Code::FailedPrecondition, "OVER_LIMIT");
    assert_eq!(me.ask(to_payee("payee_1", 200_001)).await, refusal);
    me.pay(to_payee("payee_1", 165_000)).await;
    assert_eq!(me.limit_left().await, 35_000);
    let mut request = to_payee("payee_2", 35_001);
    request.request_id = "by hand".to_owned();
    let status = me
        .app
        .bank
        .create_payment(request)
        .await
        .expect_err("a refusal");
    assert_eq!(
        status.message(),
        "OVER_LIMIT: 35000 cents are left of today's limit"
    );
    assert_eq!(me.payments(0, 1).await.expect("a list").payments.len(), 2);
    me.pay(to_payee("payee_2", 35_000)).await;
    assert_eq!(me.limit_left().await, 0);
    assert_eq!(me.ask(to_payee("payee_1", 1)).await, refusal);
}

#[tokio::test]
async fn rule_15_the_limit_starts_again_at_midnight_in_berlin() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    for (last, first) in [
        ("2027-03-22T22:59:59Z", "2027-03-22T23:00:00Z"),
        ("2027-03-27T22:59:59Z", "2027-03-27T23:00:00Z"),
        ("2027-03-28T21:59:59Z", "2027-03-28T22:00:00Z"),
    ] {
        me.app.forward(last).await;
        let left = me.limit_left().await;
        me.pay(to_payee("payee_1", left)).await;
        assert_eq!(me.limit_left().await, 0, "{last}");
        me.app.forward(first).await;
        assert_eq!(me.limit_left().await, 200_000, "{first}");
        me.pay(to_payee("payee_1", 100)).await;
    }
}

#[tokio::test]
async fn rule_15_a_later_payment_counts_on_the_day_it_goes_out() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.pay(on("2027-03-26", to_payee("payee_1", 150_000))).await;
    me.at("2027-03-26T12:00:00").await;
    assert_eq!(me.limit_left().await, 200_000);
    me.at("2027-03-30T05:59:59").await;
    assert_eq!(me.limit_left().await, 200_000);
    me.at("2027-03-30T06:00:00").await;
    assert_eq!(me.limit_left().await, 50_000);
}

#[tokio::test]
async fn rule_15_what_was_paid_before_six_counts_against_what_goes_out_at_six() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.pay(on("2027-03-23", to_payee("payee_1", 100_001))).await;
    me.at("2027-03-23T00:00:00").await;
    me.pay(to_payee("payee_2", 100_000)).await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(seen(&mut me, "pay_2").await.failure(), Failure::OverLimit);
    assert_eq!(me.limit_left().await, 100_000);
}

#[tokio::test]
async fn rule_16_moves_and_card_payments_do_not_count() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.pay(between(Current, Savings, 300_000)).await;
    me.pay(between(Savings, Current, 250_000)).await;
    me.pay(on("2027-03-23", between(Current, Savings, 300_000)))
        .await;
    me.charge(210_000, "Shop").await;
    assert_eq!(me.limit_left().await, 200_000);
    me.pay(to_payee("payee_1", 200_000)).await;
    me.pay(between(Current, Savings, 1_000)).await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(me.limit_left().await, 200_000);
    assert_eq!(me.status("pay_4").await, PaymentStatus::Settled);
}

#[tokio::test]
async fn rule_18_cancelling_gives_back_the_limit_of_its_own_day_only() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.at("2027-03-25T12:00:00").await;
    me.pay(to_payee("payee_1", 150_000)).await;
    me.pay(to_payee("payee_1", 20_000)).await;
    me.cancel("pay_2").await.expect("cancelled");
    assert_eq!(me.limit_left().await, 180_000);
    me.at("2027-03-27T12:00:00").await;
    me.pay(to_payee("payee_2", 60_000)).await;
    me.cancel("pay_3").await.expect("cancelled");
    assert_eq!(me.limit_left().await, 140_000);
}

/// The payment that fails counted on Monday, so nothing comes back on Monday or on Tuesday.
#[tokio::test]
async fn rule_18_a_failed_settlement_gives_nothing_back() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.pay(to_payee("payee_1", 150_000)).await;
    me.close("DE00300000000000000001").await;
    me.at("2027-03-23T05:00:00").await;
    me.pay(to_payee("payee_2", 120_000)).await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(
        seen(&mut me, "pay_2").await.failure(),
        Failure::AccountClosed
    );
    assert_eq!(me.limit_left().await, 80_000);
}

#[tokio::test]
async fn rule_21_a_scheduled_and_a_pending_payment_can_be_cancelled_once() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.pay(on("2027-03-23", to_payee("payee_1", 10_000))).await;
    me.pay(on("2027-03-23", between(Current, Savings, 10_000)))
        .await;
    let late = refused(Code::FailedPrecondition, "TOO_LATE");
    for id in ["pay_2", "pay_3", "pay_4"] {
        let before = seen(&mut me, id).await;
        let cancelled = me.cancel(id).await.expect("cancelled");
        let expected = Payment {
            status: PaymentStatus::Cancelled.into(),
            settles: String::new(),
            ..before
        };
        assert_eq!(cancelled, expected);
        assert_eq!(me.cancel(id).await, late);
    }
    assert_eq!(me.current().await, (100_000, 100_000));
    assert_eq!(me.limit_left().await, 200_000);
    me.at("2027-03-25T12:00:00").await;
    assert_eq!(me.entries(Current).await, []);
}

#[tokio::test]
async fn rule_21_settled_and_failed_payments_cannot_be_cancelled() {
    let mut me = Customer::new().await;
    let late = refused(Code::FailedPrecondition, "TOO_LATE");
    me.pay(to_payee("payee_1", 30_000)).await;
    me.pay(on("2027-03-23", to_payee("payee_1", 900_000))).await;
    me.at("2027-03-23T06:00:00").await;
    let before = me.app.control(Method::GET, "/changes", &Value::Null).await;
    for id in ["pay_1", "pay_2", "pay_3"] {
        assert_eq!(me.cancel(id).await, late, "{id}");
    }
    let after = me.app.control(Method::GET, "/changes", &Value::Null).await;
    assert_eq!(after, before);
}

#[tokio::test]
async fn rule_21_the_last_moment_to_cancel_is_before_six() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.at("2027-03-23T05:59:59").await;
    me.cancel("pay_2").await.expect("cancelled");
    assert_eq!(me.current().await, (100_000, 100_000));
}

#[tokio::test]
async fn rules_14_and_27_a_standing_order_meets_the_same_limit() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    me.order(again(Frequency::Weekly, 100_001, "2027-03-23", ""))
        .await;
    me.pay(on("2027-03-23", to_payee("payee_2", 100_000))).await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Pending);
    let failed = seen(&mut me, "pay_3").await;
    assert_eq!(
        (failed.failure(), failed.settles.as_str()),
        (Failure::OverLimit, "")
    );
    assert_eq!(failed.standing_order_id, "order_1");
}

#[tokio::test]
async fn rule_18_a_payment_settles_on_a_later_day_than_it_counts_on() {
    let mut me = Customer::new().await;
    for day in 22..=31 {
        me.at(&format!("2027-03-{day}T12:00:00")).await;
        let made = me.pay(to_payee("payee_1", 1)).await;
        assert_eq!(made.goes_out, format!("2027-03-{day}"));
        assert!(made.settles > made.goes_out, "{day}");
    }
}
