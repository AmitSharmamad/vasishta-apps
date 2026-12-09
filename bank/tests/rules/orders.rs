//! Standing orders: rules 25 to 29.

use bank::contract::{
    CreateStandingOrderRequest, Frequency, Payment, PaymentStatus, StandingOrder,
};
use serde_json::json;
use tonic::Code;

use crate::common::small;
use crate::customer::{again, holding, invalid, refused, Customer};
use Frequency::{Monthly, Weekly};

/// The payments of the first page that a standing order made, oldest first.
async fn made(me: &mut Customer) -> Vec<Payment> {
    let mut found = me.payments(0, 1).await.expect("a list").payments;
    found.retain(|one| !one.standing_order_id.is_empty());
    found.reverse();
    found
}

/// The day each payment fell due and the day it went out.
async fn days(me: &mut Customer) -> Vec<(String, String)> {
    let found = made(me).await.into_iter();
    found.map(|one| (one.day, one.goes_out)).collect()
}

fn pairs(days: &[(&str, &str)]) -> Vec<(String, String)> {
    let owned = |(due, out): &(&str, &str)| ((*due).to_owned(), (*out).to_owned());
    days.iter().map(owned).collect()
}

#[tokio::test]
async fn rule_25_an_order_is_kept_as_asked() {
    let mut me = Customer::new().await;
    let mut request = again(Monthly, 500, "2027-03-31", "2027-12-31");
    request.reference = "Rent".to_owned();
    let expected = StandingOrder {
        id: "order_1".to_owned(),
        payee_id: "payee_1".to_owned(),
        cents: 500,
        reference: "Rent".to_owned(),
        frequency: Monthly.into(),
        first_day: "2027-03-31".to_owned(),
        last_day: "2027-12-31".to_owned(),
        next_day: "2027-03-31".to_owned(),
        cancelled: Some(false),
    };
    assert_eq!(me.order(request).await, expected);
    assert_eq!(me.orders().await, [expected]);
    assert_eq!(made(&mut me).await, []);
    assert_eq!(me.current().await, (100_000, 100_000));
}

#[tokio::test]
async fn rule_25_the_first_day_is_tomorrow_to_365_days_away() {
    let mut me = Customer::new().await;
    for first in [
        "2027-03-22",
        "2027-03-21",
        "2028-03-22",
        "",
        "2027-02-29",
        "2027-4-1",
    ] {
        let answer = me.ask_order(again(Weekly, 1, first, "")).await;
        assert_eq!(answer, invalid("BAD_DAY"), "{first}");
    }
    for first in ["2027-03-23", "2028-03-21"] {
        assert_eq!(me.order(again(Weekly, 1, first, "")).await.next_day, first);
    }
}

#[tokio::test]
async fn rule_25_the_last_day_is_not_before_the_first() {
    let mut me = Customer::new().await;
    for last in ["2027-04-04", "2027-02-29", "soon", "+10000-01-01"] {
        let answer = me.ask_order(again(Weekly, 1, "2027-04-05", last)).await;
        assert_eq!(answer, invalid("BAD_DAY"), "{last}");
    }
    for last in ["", "2027-04-05", "2035-01-01"] {
        assert_eq!(
            me.order(again(Weekly, 1, "2027-04-05", last))
                .await
                .last_day,
            last
        );
    }
}

#[tokio::test]
async fn rules_4_and_25_amount_reference_and_frequency_are_checked() {
    let mut me = Customer::new().await;
    let good = again(Weekly, 1, "2027-04-05", "");
    for cents in [0, -1, 1_000_000_001] {
        let request = CreateStandingOrderRequest {
            cents,
            ..good.clone()
        };
        assert_eq!(me.ask_order(request).await, invalid("BAD_AMOUNT"));
    }
    let reference = "ü".repeat(141);
    let request = CreateStandingOrderRequest {
        reference,
        ..good.clone()
    };
    assert_eq!(me.ask_order(request).await, invalid("BAD_TEXT"));
    for frequency in [0, 3, -1] {
        let request = CreateStandingOrderRequest {
            frequency,
            ..good.clone()
        };
        assert_eq!(me.ask_order(request).await, invalid("BAD_FREQUENCY"));
    }
    let (cents, reference) = (1_000_000_000, "ü".repeat(140));
    me.order(CreateStandingOrderRequest {
        cents,
        reference,
        ..good
    })
    .await;
}

#[tokio::test]
async fn rule_26_an_order_on_the_31st_falls_on_the_last_day_of_a_shorter_month() {
    let mut me = Customer::new().await;
    me.order(again(Monthly, 1, "2027-03-31", "")).await;
    let expected = [
        ("2027-03-31", "2027-03-31"),
        ("2027-04-30", "2027-04-30"),
        ("2027-05-31", "2027-05-31"),
        ("2027-06-30", "2027-06-30"),
        ("2027-07-31", "2027-08-02"),
        ("2027-08-31", "2027-08-31"),
        ("2027-09-30", "2027-09-30"),
        ("2027-10-31", "2027-11-01"),
        ("2027-11-30", "2027-11-30"),
        ("2027-12-31", "2027-12-31"),
        ("2028-01-31", "2028-01-31"),
        ("2028-02-29", "2028-02-29"),
        ("2028-03-31", "2028-03-31"),
    ];
    for (_, goes_out) in expected {
        assert_eq!(me.next_day(0).await, goes_out);
        me.at(&format!("{goes_out}T05:59:59")).await;
        assert_eq!(me.next_day(0).await, goes_out);
        me.at(&format!("{goes_out}T06:00:00")).await;
    }
    assert_eq!(days(&mut me).await, pairs(&expected));
}

#[tokio::test]
async fn rule_26_orders_on_the_29th_and_30th_come_back_after_february() {
    let mut me = Customer::new().await;
    me.at("2028-12-01T12:00:00").await;
    me.order(again(Monthly, 1, "2028-12-29", "")).await;
    me.order(again(Monthly, 1, "2028-12-30", "")).await;
    me.at("2029-04-02T12:00:00").await;
    let found = made(&mut me).await;
    let of = |id: &str| -> Vec<String> {
        let mine = found.iter().filter(|one| one.standing_order_id == id);
        mine.map(|one| one.day.clone()).collect()
    };
    assert_eq!(
        of("order_1"),
        ["2028-12-29", "2029-01-29", "2029-02-28", "2029-03-29"]
    );
    assert_eq!(
        of("order_2"),
        ["2028-12-30", "2029-01-30", "2029-02-28", "2029-03-30"]
    );
}

#[tokio::test]
async fn rule_27_an_order_over_easter_goes_out_on_tuesday_and_then_on_its_own_day() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 100, "2027-03-26", "")).await;
    assert_eq!(me.next_day(0).await, "2027-03-30");
    me.at("2027-03-30T05:59:59").await;
    assert_eq!(made(&mut me).await, []);
    me.at("2027-03-30T06:00:00").await;
    let found = made(&mut me).await;
    let [only] = found.as_slice() else {
        panic!("one payment");
    };
    let expected = Payment {
        id: "pay_2".to_owned(),
        status: PaymentStatus::Pending.into(),
        from_account: bank::contract::AccountName::Current.into(),
        payee_id: "payee_1".to_owned(),
        cents: 100,
        day: "2027-03-26".to_owned(),
        goes_out: "2027-03-30".to_owned(),
        settles: "2027-03-31".to_owned(),
        standing_order_id: "order_1".to_owned(),
        made_at: "2027-03-30T04:00:00Z".to_owned(),
        ..Default::default()
    };
    assert_eq!(*only, expected);
    assert_eq!(me.next_day(0).await, "2027-04-02");
    assert_eq!(me.current().await, (100_000, 99_900));
    assert_eq!(me.limit_left().await, 199_900);
}

/// With holidays from Friday to Friday, two of its days go out on the same Monday.
#[tokio::test]
async fn rule_27_two_days_that_go_out_together_make_two_payments() {
    let mut start = small();
    start["holidays"] = json!([
        "2027-03-26",
        "2027-03-29",
        "2027-03-30",
        "2027-03-31",
        "2027-04-01",
        "2027-04-02"
    ]);
    let mut me = Customer::with(start).await;
    me.order(again(Weekly, 100, "2027-03-26", "")).await;
    me.at("2027-04-05T06:00:00").await;
    let expected = [("2027-03-26", "2027-04-05"), ("2027-04-02", "2027-04-05")];
    assert_eq!(days(&mut me).await, pairs(&expected));
    assert_eq!(me.next_day(0).await, "2027-04-09");
}

#[tokio::test]
async fn rule_27_an_order_goes_on_after_a_failed_payment() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 150_000, "2027-03-23", "")).await;
    me.at("2027-03-23T06:00:00").await;
    me.receive(50_000).await;
    me.at("2027-03-30T06:00:00").await;
    me.at("2027-03-31T06:00:00").await;
    let found: Vec<_> = made(&mut me).await.iter().map(Payment::status).collect();
    assert_eq!(found, [PaymentStatus::Failed, PaymentStatus::Settled]);
    assert_eq!(me.next_day(0).await, "2027-04-06");
}

#[tokio::test]
async fn rule_28_a_day_up_to_the_last_day_pays_even_when_moved_past_it() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 1, "2027-03-26", "2027-03-26")).await;
    me.order(again(Weekly, 2, "2027-03-23", "2027-03-29")).await;
    me.order(again(Weekly, 3, "2027-03-23", "2027-03-30")).await;
    me.order(again(Monthly, 4, "2027-03-31", "2027-04-30"))
        .await;
    me.order(again(Monthly, 5, "2027-03-31", "2027-04-29"))
        .await;
    assert_eq!(me.next_day(0).await, "2027-03-30");
    me.at("2027-06-30T12:00:00").await;
    let found = made(&mut me).await;
    let times = |cents| found.iter().filter(|one| one.cents == cents).count();
    assert_eq!([1, 2, 3, 4, 5].map(times), [1, 1, 2, 2, 1]);
    assert!(me.orders().await.iter().all(|one| one.next_day.is_empty()));
    assert!(me
        .orders()
        .await
        .iter()
        .all(|one| one.cancelled == Some(false)));
}

#[tokio::test]
async fn rule_29_cancelling_stops_what_is_to_come_and_leaves_what_is_pending() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 100, "2027-03-23", "")).await;
    me.at("2027-03-23T06:00:00").await;
    let cancelled = me.cancel_order("order_1").await.expect("cancelled");
    assert_eq!(
        (cancelled.cancelled, cancelled.next_day.as_str()),
        (Some(true), "")
    );
    assert_eq!(me.orders().await, [cancelled]);
    assert_eq!(
        me.cancel_order("order_1").await,
        refused(Code::FailedPrecondition, "TOO_LATE")
    );
    assert_eq!(me.status("pay_2").await, PaymentStatus::Pending);
    me.at("2027-04-30T12:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Settled);
    assert_eq!(made(&mut me).await.len(), 1);
}

/// It fell due on Good Friday, but its payment is made on Tuesday, so it is still to come.
#[tokio::test]
async fn rule_29_an_order_cancelled_before_its_moved_payment_is_made_pays_nothing() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 100, "2027-03-26", "")).await;
    me.at("2027-03-30T05:59:59").await;
    me.cancel_order("order_1").await.expect("cancelled");
    me.at("2027-04-30T12:00:00").await;
    assert_eq!(made(&mut me).await, []);
}

#[tokio::test]
async fn rule_29_an_ended_order_cannot_be_cancelled() {
    let mut me = Customer::with(holding(1_000, 1)).await;
    me.order(again(Weekly, 100, "2027-03-23", "2027-03-29"))
        .await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(me.next_day(0).await, "");
    let late = refused(Code::FailedPrecondition, "TOO_LATE");
    assert_eq!(me.cancel_order("order_1").await, late);
    assert_eq!(me.orders().await[0].cancelled, Some(false));
}

#[tokio::test]
async fn cancelling_a_payment_of_an_order_leaves_the_order() {
    let mut me = Customer::new().await;
    me.order(again(Weekly, 100, "2027-03-23", "")).await;
    me.at("2027-03-23T06:00:00").await;
    me.cancel("pay_2").await.expect("cancelled");
    assert_eq!(me.next_day(0).await, "2027-03-30");
    assert_eq!(me.current().await, (100_000, 100_000));
}

/// Its only day was Good Friday; the payment is made on Tuesday at 06:00, and then it has ended.
#[tokio::test]
async fn rule_29_an_order_can_be_cancelled_until_its_last_payment_is_made() {
    let mut me = Customer::new().await;
    for _ in 0..2 {
        me.order(again(Weekly, 100, "2027-03-26", "2027-03-26"))
            .await;
    }
    me.at("2027-03-30T05:59:59").await;
    me.cancel_order("order_1").await.expect("cancelled");
    me.at("2027-03-30T06:00:00").await;
    assert_eq!(made(&mut me).await.len(), 1);
    let late = refused(Code::FailedPrecondition, "TOO_LATE");
    assert_eq!(me.cancel_order("order_1").await, late);
    assert_eq!(me.cancel_order("order_2").await, late);
}
