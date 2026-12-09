//! The app's own starting data: what RULES.md says of it, and a second bank that reads it too.

use bank::contract::{AccountName, Failure, Frequency, Payment, PaymentStatus};
use serde_json::{json, Value};
use tonic::Code;

use crate::common::full;
use crate::compared::same;
use crate::customer::{between, refused, to_payee, Customer};
use crate::model::Model;
use AccountName::{Current, Savings};

/// The order that will fail pays this much on 31 March.
const INSTALMENT: i64 = 175_000;

async fn payments(me: &mut Customer, status: PaymentStatus) -> Vec<Payment> {
    me.payments(status.into(), 1)
        .await
        .expect("a page")
        .payments
}

#[tokio::test]
async fn it_is_monday_22_march_2027_nine_in_berlin() {
    let mut me = Customer::with(full()).await;
    let health = me
        .app
        .control(axum::http::Method::GET, "/health", &Value::Null)
        .await;
    assert_eq!(health, json!({"now": "2027-03-22T08:00:00Z"}));
    let seen = me.accounts().await;
    let balances: Vec<_> = seen
        .accounts
        .iter()
        .map(|one| (one.name(), one.balance))
        .collect();
    let start = full();
    let given = |name: &str| start["balances"][name].as_i64();
    assert_eq!(
        balances,
        [(Current, given("current")), (Savings, given("savings"))]
    );
}

#[tokio::test]
async fn the_bank_and_the_model_read_the_same_history() {
    let mut me = Customer::with(full()).await;
    let mut model = Model::new(&full());
    same(&mut me, &model).await;
    for month in 4..=9 {
        me.app
            .forward(&format!("2027-{month:02}-15T12:00:00Z"))
            .await;
        model.forward(
            format!("2027-{month:02}-15T12:00:00Z")
                .parse()
                .expect("a time"),
        );
        same(&mut me, &model).await;
    }
}

#[tokio::test]
async fn there_are_eight_payees_two_with_nearly_the_same_name() {
    let mut me = Customer::with(full()).await;
    assert_eq!(me.payees("").await.len(), 8);
    let names: Vec<_> = me
        .payees("Kestrel")
        .await
        .into_iter()
        .map(|one| one.name)
        .collect();
    assert_eq!(names, ["Kestrel Studio", "Studio Kestrel"]);
}

#[tokio::test]
async fn there_are_four_orders_and_one_has_ended() {
    let mut me = Customer::with(full()).await;
    let orders = me.orders().await;
    let next: Vec<_> = orders.iter().map(|one| one.next_day.as_str()).collect();
    assert_eq!(next, ["2027-04-01", "2027-03-30", "", "2027-03-31"]);
    assert!(orders.iter().all(|one| one.cancelled == Some(false)));
    assert_eq!(orders[3].frequency(), Frequency::Monthly);
    assert_eq!(
        me.cancel_order("order_3").await,
        refused(Code::FailedPrecondition, "TOO_LATE")
    );
}

/// The payment the fourth order makes on 31 March.
async fn instalment(me: &mut Customer) -> Payment {
    me.at("2027-03-31T06:00:00").await;
    let mut made = me.payments(0, 1).await.expect("a page").payments;
    made.retain(|one| one.standing_order_id == "order_4");
    assert_eq!(made.len(), 1);
    made.swap_remove(0)
}

#[tokio::test]
async fn one_order_fails_for_lack_of_money_unless_money_is_moved() {
    let mut me = Customer::with(full()).await;
    let failed = instalment(&mut me).await;
    assert_eq!(
        (failed.cents, failed.failure()),
        (INSTALMENT, Failure::NoMoney)
    );
    let (_, available) = me.current().await;
    let lacking = INSTALMENT - available;
    assert!(lacking > 1);
    for (moved, status) in [
        (lacking - 1, PaymentStatus::Failed),
        (lacking, PaymentStatus::Pending),
    ] {
        me.app.reset(&full()).await;
        me.pay(between(Savings, Current, moved)).await;
        assert_eq!(instalment(&mut me).await.status(), status);
    }
}

#[tokio::test]
async fn some_payments_are_pending_scheduled_failed_and_cancelled() {
    let mut me = Customer::with(full()).await;
    for status in [
        PaymentStatus::Pending,
        PaymentStatus::Scheduled,
        PaymentStatus::Failed,
        PaymentStatus::Cancelled,
    ] {
        assert!(!payments(&mut me, status).await.is_empty(), "{status:?}");
    }
    assert!(!me
        .payments(0, 1)
        .await
        .expect("a page")
        .card_payments
        .is_empty());
}

#[tokio::test]
async fn the_four_holidays_are_known() {
    let start = full();
    let expected = ["2026-12-25", "2027-01-01", "2027-03-26", "2027-03-29"];
    assert_eq!(start["holidays"], json!(expected));
    let mut me = Customer::with(start).await;
    me.at("2027-03-25T09:00:00").await;
    assert_eq!(me.pay(to_payee("payee_3", 1)).await.settles, "2027-03-30");
}
