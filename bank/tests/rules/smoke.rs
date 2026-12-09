//! The bank stands up: a signed-in customer pays, and the payment settles the next morning.

use crate::common::{call, full, small, App};
use axum::http::{Method, StatusCode};
use bank::contract::{
    AccountName, CreatePaymentRequest, GetAccountsRequest, GetPaymentRequest, GetStatementRequest,
    PaymentStatus,
};
use serde_json::Value;
use tonic::Code;

#[tokio::test]
async fn a_payment_is_made_settles_and_is_on_the_statement() {
    let mut app = App::new(small()).await;
    let asked = CreatePaymentRequest {
        request_id: "one".to_owned(),
        from_account: AccountName::Current.into(),
        payee_id: "payee_1".to_owned(),
        cents: 30_000,
        reference: "Chairs".to_owned(),
        ..Default::default()
    };
    let made = app
        .bank
        .create_payment(asked.clone())
        .await
        .expect("a payment")
        .into_inner();
    assert_eq!(made.status(), PaymentStatus::Pending);
    assert_eq!(made.settles, "2027-03-23");
    let again = app
        .bank
        .create_payment(asked)
        .await
        .expect("the same payment")
        .into_inner();
    assert_eq!(again, made);

    let seen = app
        .bank
        .get_accounts(GetAccountsRequest {})
        .await
        .expect("accounts")
        .into_inner();
    assert_eq!(seen.accounts[0].balance, Some(100_000));
    assert_eq!(seen.accounts[0].available, Some(70_000));
    assert_eq!(seen.limit_left, Some(170_000));

    app.forward("2027-03-23T05:00:00Z").await;
    let asked = GetPaymentRequest {
        payment_id: made.id,
    };
    let settled = app
        .bank
        .get_payment(asked)
        .await
        .expect("the payment")
        .into_inner();
    assert_eq!(settled.status(), PaymentStatus::Settled);
    let asked = GetStatementRequest {
        account: AccountName::Current.into(),
        from_day: "2027-03-23".to_owned(),
        to_day: "2027-03-23".to_owned(),
        ..Default::default()
    };
    let mut entries = app
        .bank
        .get_statement(asked)
        .await
        .expect("a statement")
        .into_inner();
    let entry = entries
        .message()
        .await
        .expect("no fault")
        .expect("an entry");
    assert_eq!((entry.cents, entry.balance_after), (-30_000, Some(70_000)));
    assert_eq!(entries.message().await.expect("no fault"), None);
    let kinds: Vec<Value> = app
        .changes()
        .await
        .iter()
        .map(|one| one["kind"].clone())
        .collect();
    assert_eq!(kinds, ["payment", "entry"]);
}

#[tokio::test]
async fn without_a_token_only_the_spec_is_given() {
    let mut app = App::new(small()).await;
    let refused = app
        .bare
        .get_accounts(GetAccountsRequest {})
        .await
        .expect_err("a refusal");
    assert_eq!(refused.code(), Code::Unauthenticated);
    assert!(refused.message().starts_with("NOT_SIGNED_IN: "));
    let (status, spec) = call(&app.api, Method::GET, "/spec.json", &Value::Null).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(spec["url"], app.address);
}

#[tokio::test]
async fn the_starting_data_loads() {
    let mut app = App::new(full()).await;
    let seen = app
        .bank
        .get_accounts(GetAccountsRequest {})
        .await
        .expect("accounts")
        .into_inner();
    assert_eq!(seen.today, "2027-03-22");
    assert!(app.changes().await.is_empty());
}
