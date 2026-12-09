//! Requests at the same time: none is lost, and none gets past a rule.

use bank::contract::{
    AccountName, CancelPaymentRequest, CreatePaymentRequest, Payment, PaymentStatus,
};
use tokio::task::JoinSet;
use tonic::transport::Channel;
use tonic::Code;

use crate::common::{client, Client};
use crate::customer::{between, holding, read, refused, to_payee, Answer, Customer};
use AccountName::{Current, Savings};

async fn another(me: &Customer) -> Client {
    let wire = Channel::from_shared(me.app.address.clone()).expect("an address");
    let wire = wire.connect().await.expect("the bank answers");
    client(
        &wire,
        me.app.tokens["access_token"].as_str().expect("a token"),
    )
}

/// Sends every payment at once, each from a client of its own.
async fn at_once(me: &Customer, requests: Vec<CreatePaymentRequest>) -> Vec<Answer<Payment>> {
    let mut sent = JoinSet::new();
    for request in requests {
        let mut bank = another(me).await;
        sent.spawn(async move { read(bank.create_payment(request).await) });
    }
    sent.join_all().await
}

fn numbered(count: usize, request: &CreatePaymentRequest) -> Vec<CreatePaymentRequest> {
    let named = |number: usize| CreatePaymentRequest {
        request_id: format!("at once {number}"),
        ..request.clone()
    };
    (0..count).map(named).collect()
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_19_one_request_sent_thirty_times_at_once_pays_once() {
    let mut me = Customer::new().await;
    let request = numbered(1, &to_payee("payee_1", 100)).swap_remove(0);
    let answers = at_once(&me, vec![request; 30]).await;
    let first = me.payment("pay_2").await;
    assert!(answers.iter().all(|one| *one == first));
    assert_eq!(me.current().await, (100_000, 99_900));
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_2_payments_at_once_never_spend_more_than_there_is() {
    let mut me = Customer::new().await;
    let answers = at_once(&me, numbered(30, &between(Current, Savings, 9_000))).await;
    let refusal = refused(Code::FailedPrecondition, "NO_MONEY");
    assert_eq!(answers.iter().filter(|one| one.is_ok()).count(), 11);
    assert_eq!(answers.iter().filter(|one| **one == refusal).count(), 19);
    assert_eq!(me.current().await, (1_000, 1_000));
    assert_eq!(me.savings().await, (149_000, 149_000));
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_15_payments_at_once_never_pass_the_limit() {
    let mut me = Customer::with(holding(1_000_000, 1)).await;
    let answers = at_once(&me, numbered(30, &to_payee("payee_1", 30_000))).await;
    let refusal = refused(Code::FailedPrecondition, "OVER_LIMIT");
    assert_eq!(answers.iter().filter(|one| one.is_ok()).count(), 6);
    assert_eq!(answers.iter().filter(|one| **one == refusal).count(), 24);
    assert_eq!(me.limit_left().await, 20_000);
}

#[tokio::test(flavor = "multi_thread")]
async fn rule_21_a_payment_cancelled_at_once_from_all_sides_is_cancelled_once() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 100)).await;
    let mut sent = JoinSet::new();
    for _ in 0..20 {
        let mut bank = another(&me).await;
        let payment_id = "pay_2".to_owned();
        let request = CancelPaymentRequest { payment_id };
        sent.spawn(async move { read(bank.cancel_payment(request).await) });
    }
    let answers = sent.join_all().await;
    assert_eq!(answers.iter().filter(|one| one.is_ok()).count(), 1);
    assert_eq!(me.status("pay_2").await, PaymentStatus::Cancelled);
    assert_eq!(me.current().await, (100_000, 100_000));
    assert_eq!(me.limit_left().await, 200_000);
}
