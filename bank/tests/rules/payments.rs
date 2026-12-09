//! Balances and payments: rules 1 to 10.

use bank::contract::{AccountName, Failure, PaymentStatus};
use serde_json::{json, Value};

use crate::common::{small, App};
use crate::customer::{between, holding, invalid, on, refused, to_payee, Customer};
use tonic::Code;
use AccountName::{Current, Savings, Unspecified};

const ANN: &str = "DE00300000000000000001";

#[tokio::test]
async fn rule_1_available_is_the_balance_less_both_kinds_of_held_money() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.charge(5_000, "Shop").await;
    me.pay(on("2027-03-23", to_payee("payee_1", 7_000))).await;
    assert_eq!(me.current().await, (100_000, 65_000));
    assert_eq!(me.savings().await, (50_000, 50_000));
}

#[tokio::test]
async fn rule_2_everything_can_be_spent_and_not_a_cent_more() {
    let mut me = Customer::new().await;
    let refusal = refused(Code::FailedPrecondition, "NO_MONEY");
    assert_eq!(me.ask(to_payee("payee_1", 100_001)).await, refusal);
    assert_eq!(me.ask(between(Current, Savings, 100_001)).await, refusal);
    assert_eq!(me.ask(between(Savings, Current, 50_001)).await, refusal);
    me.pay(to_payee("payee_1", 100_000)).await;
    me.pay(between(Savings, Current, 50_000)).await;
    assert_eq!(me.current().await, (150_000, 50_000));
    assert_eq!(me.savings().await, (0, 0));
}

#[tokio::test]
async fn rule_2_held_money_cannot_be_moved_to_savings() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 60_000)).await;
    let refusal = refused(Code::FailedPrecondition, "NO_MONEY");
    assert_eq!(me.ask(between(Current, Savings, 40_001)).await, refusal);
    me.pay(between(Current, Savings, 40_000)).await;
    assert_eq!(me.current().await, (60_000, 0));
}

#[tokio::test]
async fn rule_3_an_entry_is_written_only_when_money_has_moved() {
    let mut me = Customer::new().await;
    let cancelled = me.pay(to_payee("payee_2", 1_000)).await;
    me.cancel(&cancelled.id).await.expect("cancelled");
    let mut request = to_payee("payee_1", 2_000);
    request.reference = "Chairs".to_owned();
    let paid = me.pay(request).await;
    me.charge(3_000, "Corner shop").await;
    assert_eq!(me.entries(Current).await, []);
    me.receive(4_000).await;
    me.at("2027-03-24T06:00:00").await;
    let entries = me.entries(Current).await;
    let seen: Vec<_> = entries
        .iter()
        .map(|one| {
            (
                one.name.as_str(),
                one.iban.as_str(),
                one.reference.as_str(),
                one.cents,
            )
        })
        .collect();
    let expected = [
        ("Work", "DE00200000000000000001", "", 4_000),
        ("Ann", ANN, "Chairs", -2_000),
        ("Corner shop", "", "", -3_000),
    ];
    assert_eq!(seen, expected);
    let payments: Vec<_> = entries.iter().map(|one| one.payment_id.as_str()).collect();
    assert_eq!(payments, ["", paid.id.as_str(), ""]);
    let after: Vec<_> = entries.iter().map(|one| one.balance_after).collect();
    assert_eq!(after, [Some(104_000), Some(102_000), Some(99_000)]);
}

#[tokio::test]
async fn rule_3_a_move_names_the_other_account_and_the_payer_is_written_first() {
    let mut me = Customer::new().await;
    for (from, to) in [(Current, Savings), (Savings, Current)] {
        let moved = me.pay(between(from, to, 500)).await;
        let changes = me.app.changes().await;
        let entries: Vec<&Value> = changes
            .iter()
            .filter(|one| one["kind"] == "entry")
            .collect();
        let [.., first, second] = entries.as_slice() else {
            panic!("two entries");
        };
        let side = |account| match account {
            Savings => ("SAVINGS", "Savings account", "DE00100000000000000002"),
            _ => ("CURRENT", "Current account", "DE00100000000000000001"),
        };
        for (entry, mine, other, cents) in [(first, from, to, -500), (second, to, from, 500)] {
            let entry = &entry["after"];
            assert_eq!(entry["account"], side(mine).0);
            assert_eq!(entry["name"], side(other).1);
            assert_eq!(entry["iban"], side(other).2);
            assert_eq!(entry["cents"], cents);
            assert_eq!(entry["payment_id"], moved.id.as_str());
        }
    }
}

#[tokio::test]
async fn rule_4_an_amount_is_1_to_1000000000_cents() {
    let mut me = Customer::with(holding(999_999_999, 1)).await;
    for cents in [i64::MIN, -1, 0, 1_000_000_001, i64::MAX] {
        assert_eq!(
            me.ask(to_payee("payee_1", cents)).await,
            invalid("BAD_AMOUNT")
        );
        assert_eq!(
            me.ask(between(Current, Savings, cents)).await,
            invalid("BAD_AMOUNT")
        );
    }
    me.pay(between(Savings, Current, 1)).await;
    me.pay(between(Current, Savings, 1_000_000_000)).await;
    assert_eq!(me.savings().await, (1_000_000_000, 1_000_000_000));
}

#[tokio::test]
async fn rules_4_and_39_a_reference_is_140_characters_however_many_bytes() {
    let mut me = Customer::new().await;
    for letter in ["a", "ü", "漢", "🌳"] {
        let mut request = to_payee("payee_1", 1);
        request.reference = letter.repeat(140);
        assert_eq!(me.pay(request.clone()).await.reference, request.reference);
        request.reference = letter.repeat(141);
        assert_eq!(me.ask(request).await, invalid("BAD_TEXT"));
    }
}

#[tokio::test]
async fn rule_5_a_payment_for_today_is_pending_and_shows_its_days() {
    let mut me = Customer::new().await;
    let made = me.pay(to_payee("payee_1", 30_000)).await;
    assert_eq!(made.id, "pay_2");
    assert_eq!(made.status(), PaymentStatus::Pending);
    assert_eq!(made.failure(), Failure::Unspecified);
    assert_eq!(
        (made.from_account(), made.to_account()),
        (Current, Unspecified)
    );
    assert_eq!((made.payee_id.as_str(), made.cents), ("payee_1", 30_000));
    assert_eq!(
        (made.day.as_str(), made.goes_out.as_str()),
        ("2027-03-22", "2027-03-22")
    );
    assert_eq!(
        (made.settles.as_str(), made.standing_order_id.as_str()),
        ("2027-03-23", "")
    );
    assert_eq!(made.made_at, "2027-03-22T08:00:00Z");
    assert_eq!(me.payment("pay_2").await, Ok(made));
}

/// Made, the day it settles, and the last second before it does, all in Berlin.
#[tokio::test]
async fn rule_6_a_payment_settles_at_six_on_the_next_working_day() {
    let days = [
        ("2027-03-22T09:00:00", "2027-03-23"),
        ("2027-03-23T00:00:00", "2027-03-24"),
        ("2027-03-23T05:59:59", "2027-03-24"),
        ("2027-03-23T06:00:00", "2027-03-24"),
        ("2027-03-23T23:59:59", "2027-03-24"),
        ("2027-03-24T12:00:00", "2027-03-25"),
        ("2027-03-25T12:00:00", "2027-03-30"),
        ("2027-03-26T12:00:00", "2027-03-30"),
        ("2027-03-28T01:30:00", "2027-03-30"),
        ("2027-03-28T03:00:00", "2027-03-30"),
        ("2027-03-29T23:59:59", "2027-03-30"),
        ("2027-03-30T00:00:00", "2027-03-31"),
        ("2027-04-02T12:00:00", "2027-04-05"),
        ("2027-04-03T12:00:00", "2027-04-05"),
        ("2027-04-04T12:00:00", "2027-04-05"),
        ("2027-10-29T12:00:00", "2027-11-01"),
        ("2027-10-31T01:30:00", "2027-11-01"),
    ];
    let mut me = Customer::new().await;
    for (made, settles) in days {
        me.app.reset(&small()).await;
        me.at(made).await;
        let payment = me.pay(to_payee("payee_1", 100)).await;
        assert_eq!(payment.settles, settles, "made at {made}");
        assert_eq!(payment.goes_out, made[..10], "made at {made}");
        me.at(&format!("{settles}T05:59:59")).await;
        assert_eq!(me.status("pay_2").await, PaymentStatus::Pending, "{made}");
        me.at(&format!("{settles}T06:00:00")).await;
        let settled = me.payment("pay_2").await.expect("the payment");
        assert_eq!(settled.status(), PaymentStatus::Settled, "{made}");
        assert_eq!(settled.settles, settles);
        assert_eq!(me.entries(Current).await[0].day, settles);
    }
}

/// The same moments in UTC: 06:00 in Berlin is 05:00 before 28 March and 04:00 after.
#[tokio::test]
async fn rule_6_six_in_berlin_moves_with_the_clocks() {
    let mut me = Customer::new().await;
    me.app.forward("2027-03-24T12:00:00Z").await;
    me.pay(to_payee("payee_1", 100)).await;
    me.app.forward("2027-03-25T04:59:59Z").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Pending);
    me.app.forward("2027-03-25T05:00:00Z").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Settled);
    me.pay(to_payee("payee_1", 100)).await;
    me.app.forward("2027-03-30T03:59:59Z").await;
    assert_eq!(me.status("pay_3").await, PaymentStatus::Pending);
    me.app.forward("2027-03-30T04:00:00Z").await;
    assert_eq!(me.status("pay_3").await, PaymentStatus::Settled);
}

#[tokio::test]
async fn rule_7_a_move_for_today_settles_at_once_even_on_a_holiday() {
    let mut me = Customer::new().await;
    me.at("2027-03-28T12:00:00").await;
    for day in ["", "2027-03-28"] {
        let moved = me.pay(on(day, between(Savings, Current, 10_000))).await;
        assert_eq!(moved.status(), PaymentStatus::Settled);
        assert_eq!(
            (moved.from_account(), moved.to_account()),
            (Savings, Current)
        );
        assert_eq!(
            (moved.day.as_str(), moved.goes_out.as_str()),
            ("2027-03-28", "2027-03-28")
        );
        assert_eq!(
            (moved.settles.as_str(), moved.payee_id.as_str()),
            ("2027-03-28", "")
        );
    }
    assert_eq!(me.current().await, (120_000, 120_000));
    assert_eq!(me.savings().await, (30_000, 30_000));
}

#[tokio::test]
async fn rule_8_any_other_way_to_pay_is_bad_account() {
    let mut me = Customer::new().await;
    let ways = [
        (Savings, "payee_1", Unspecified),
        (Savings, "payee_99", Unspecified),
        (Unspecified, "payee_1", Unspecified),
        (Unspecified, "", Current),
        (Unspecified, "", Savings),
        (Current, "payee_1", Savings),
        (Savings, "payee_1", Current),
        (Current, "", Unspecified),
        (Savings, "", Unspecified),
        (Current, "", Current),
        (Savings, "", Savings),
    ];
    for day in ["", "2027-03-23"] {
        for (from, payee, to) in ways {
            let mut request = on(day, between(from, to, 100));
            request.payee_id = payee.to_owned();
            let answer = me.ask(request).await;
            assert_eq!(answer, invalid("BAD_ACCOUNT"), "{from:?} {payee} {to:?}");
        }
    }
}

#[tokio::test]
async fn rule_9_a_payment_without_the_money_is_not_made() {
    let mut me = Customer::new().await;
    let refusal = refused(Code::FailedPrecondition, "NO_MONEY");
    assert_eq!(me.ask(to_payee("payee_1", 100_001)).await, refusal);
    assert_eq!(me.payments(0, 1).await.expect("a list").payments.len(), 1);
    assert_eq!(me.limit_left().await, 200_000);
    assert_eq!(me.pay(to_payee("payee_1", 1)).await.id, "pay_2");
}

#[tokio::test]
async fn rule_10_a_closed_account_fails_the_payment_when_it_should_settle() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.close(ANN).await;
    me.pay(to_payee("payee_1", 10_000)).await;
    me.at("2027-03-23T05:59:59").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Pending);
    assert_eq!(me.current().await, (100_000, 60_000));
    me.at("2027-03-23T06:00:00").await;
    for id in ["pay_2", "pay_3"] {
        let failed = me.payment(id).await.expect("the payment");
        assert_eq!(failed.status(), PaymentStatus::Failed);
        assert_eq!(failed.failure(), Failure::AccountClosed);
        assert_eq!(
            (failed.settles.as_str(), failed.goes_out.as_str()),
            ("", "2027-03-22")
        );
    }
    assert_eq!(me.current().await, (100_000, 100_000));
    assert_eq!(me.entries(Current).await, []);
}

#[tokio::test]
async fn rule_10_an_account_that_closes_after_settling_changes_nothing() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.at("2027-03-23T06:00:00").await;
    me.close(ANN).await;
    me.at("2027-03-24T06:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Settled);
    assert_eq!(me.current().await, (70_000, 70_000));
}

#[tokio::test]
async fn rule_10_an_account_closed_before_it_was_a_payee_still_fails() {
    let mut me = Customer::new().await;
    me.close("gb00 abcd 1234 5678 90").await;
    let cleo = me.add("Cleo", "GB00ABCD1234567890").await.expect("a payee");
    me.pay(to_payee(&cleo.id, 100)).await;
    me.at("2027-03-23T06:00:00").await;
    let failed = me.payment("pay_2").await.expect("the payment");
    assert_eq!(failed.failure(), Failure::AccountClosed);
}

/// The history is done again by the same rules, so it must end where the same calls end.
#[tokio::test]
async fn the_history_gives_what_the_same_calls_give() {
    let mut me = Customer::new().await;
    me.pay(on("2027-03-27", to_payee("payee_2", 20_000))).await;
    me.charge(1_500, "Shop").await;
    me.at("2027-03-25T12:00:00").await;
    me.pay(to_payee("payee_1", 30_000)).await;
    me.at("2027-03-31T09:00:00").await;

    let mut start = small();
    let history = start["history"].as_array_mut().expect("a history");
    let (monday, thursday) = ("2027-03-22T09:00:00", "2027-03-25T12:00:00");
    history.extend([
        json!({"at": monday, "what": {"create_payment": {"from_account": "CURRENT",
            "payee_id": "payee_2", "cents": 20_000, "day": "2027-03-27"}}}),
        json!({"at": monday, "what": {"card_payment": {"shop": "Shop", "cents": 1_500}}}),
        json!({"at": thursday, "what": {"create_payment": {"from_account": "CURRENT",
            "payee_id": "payee_1", "cents": 30_000}}}),
    ]);
    start["now"]["local"] = json!("2027-03-31T09:00:00");
    start["balances"]["current"] = json!(48_500);
    let mut loaded = Customer::of(App::new(start).await);
    assert_eq!(loaded.current().await, (48_500, 48_500));
    assert_eq!(loaded.payments(0, 1).await, me.payments(0, 1).await);
    assert_eq!(loaded.entries(Current).await, me.entries(Current).await);
}
