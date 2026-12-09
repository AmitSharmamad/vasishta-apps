//! The sign-in: every call without a good token, and the way through the sign-in page.

use std::sync::atomic::Ordering;

use axum::body::Body;
use axum::http::{Method, Request, StatusCode};
use bank::contract::bank_client::BankClient;
use bank::contract::{
    AddPayeeRequest, CancelPaymentRequest, CancelStandingOrderRequest, CreatePaymentRequest,
    CreateStandingOrderRequest, GetAccountsRequest, GetPaymentRequest, GetStatementRequest,
    ListPayeesRequest, ListPaymentsRequest, ListStandingOrdersRequest, SetCardFrozenRequest,
};
use bank::signin::challenge;
use serde_json::{json, Value};
use tonic::metadata::AsciiMetadataValue;
use tonic::Code;
use tower::ServiceExt;

use crate::common::{call, client, sign_in, small, token, App, BACK};
use crate::customer::{read, refused, Answer, Customer};

const VERIFIER: &str = "another-verifier-of-more-than-forty-three-letters";

/// Where the page sends the browser, with this added to the address.
async fn sent_back(app: &App, more: &str) -> String {
    let query = serde_urlencoded::to_string([
        ("response_type", "code"),
        ("client_id", "test-client"),
        ("redirect_uri", BACK),
        ("code_challenge", &challenge(VERIFIER)),
        ("code_challenge_method", "S256"),
    ]);
    let path = format!("/oauth/authorize?{}{more}", query.expect("a query"));
    let request = Request::get(path).body(Body::empty()).expect("a request");
    let page = app.api.clone().oneshot(request).await.expect("an answer");
    assert_eq!(page.status(), StatusCode::FOUND);
    let back = page.headers()["location"].to_str().expect("plain text");
    back.to_owned()
}

/// A code from the sign-in page, for the verifier above.
async fn code(app: &App) -> String {
    let back = sent_back(app, "").await;
    let (_, rest) = back.split_once("?code=").expect("a code");
    rest.split('&').next().expect("a code").to_owned()
}

async fn exchanged(app: &App, code: &str, back: &str, verifier: &str) -> (StatusCode, Value) {
    let form = [
        ("grant_type", "authorization_code"),
        ("client_id", "test-client"),
        ("client_secret", "test-secret"),
        ("code", code),
        ("redirect_uri", back),
        ("code_verifier", verifier),
    ];
    token(&app.api, &form).await
}

async fn renewed(app: &App, refresh: &str, secret: &str) -> (StatusCode, Value) {
    let form = [
        ("grant_type", "refresh_token"),
        ("client_id", "test-client"),
        ("client_secret", secret),
        ("refresh_token", refresh),
    ];
    token(&app.api, &form).await
}

fn words(tokens: &Value, name: &str) -> String {
    tokens[name].as_str().expect("a token").to_owned()
}

/// GetAccounts with this whole `authorization` value.
async fn with_header(app: &App, header: &str) -> Answer<()> {
    let mut request = tonic::Request::new(GetAccountsRequest {});
    let value = AsciiMetadataValue::try_from(header).expect("plain text");
    request.metadata_mut().insert("authorization", value);
    read(app.bare.clone().get_accounts(request).await).map(drop)
}

fn signed_out<T>() -> Answer<T> {
    refused(Code::Unauthenticated, "NOT_SIGNED_IN")
}

/// Each request is empty, so most are wrong too: rule 38 puts the sign-in first.
#[tokio::test]
async fn rule_38_every_call_without_a_token_is_not_signed_in() {
    let app = App::new(small()).await;
    let mut bare = app.bare.clone();
    let answers: [Answer<()>; 12] = [
        read(bare.get_accounts(GetAccountsRequest::default()).await).map(drop),
        read(bare.get_statement(GetStatementRequest::default()).await).map(drop),
        read(bare.list_payees(ListPayeesRequest::default()).await).map(drop),
        read(bare.add_payee(AddPayeeRequest::default()).await).map(drop),
        read(bare.create_payment(CreatePaymentRequest::default()).await).map(drop),
        read(bare.get_payment(GetPaymentRequest::default()).await).map(drop),
        read(
            bare.list_payments(ListPaymentsRequest {
                status: 9,
                page: -1,
            })
            .await,
        )
        .map(drop),
        read(bare.cancel_payment(CancelPaymentRequest::default()).await).map(drop),
        read(
            bare.create_standing_order(CreateStandingOrderRequest::default())
                .await,
        )
        .map(drop),
        read(
            bare.list_standing_orders(ListStandingOrdersRequest::default())
                .await,
        )
        .map(drop),
        read(
            bare.cancel_standing_order(CancelStandingOrderRequest::default())
                .await,
        )
        .map(drop),
        read(
            bare.set_card_frozen(SetCardFrozenRequest { frozen: true })
                .await,
        )
        .map(drop),
    ];
    for answer in answers {
        assert_eq!(answer, signed_out());
    }
    assert!(app.changes().await.is_empty());
}

#[tokio::test]
async fn a_wrong_token_is_not_signed_in() {
    let app = App::new(small()).await;
    let good = words(&app.tokens, "access_token");
    let refresh = words(&app.tokens, "refresh_token");
    assert_eq!(with_header(&app, &format!("Bearer {good}")).await, Ok(()));
    for header in [
        String::new(),
        "Bearer".to_owned(),
        "Bearer ".to_owned(),
        good.clone(),
        "Bearer wrong".to_owned(),
        format!("Basic {good}"),
        format!("Bearer {good}x"),
        format!("Bearer {}", good.to_uppercase()),
        format!("Bearer {refresh}"),
    ] {
        assert_eq!(with_header(&app, &header).await, signed_out(), "{header}");
    }
}

#[tokio::test]
async fn an_expired_token_stops_and_a_renewed_one_lasts_five_minutes() {
    let app = App::new(small()).await;
    app.clock.fetch_add(299, Ordering::SeqCst);
    let old = format!("Bearer {}", words(&app.tokens, "access_token"));
    assert_eq!(with_header(&app, &old).await, Ok(()));
    app.clock.fetch_add(1, Ordering::SeqCst);
    assert_eq!(with_header(&app, &old).await, signed_out());
    let refresh = words(&app.tokens, "refresh_token");
    let (status, tokens) = renewed(&app, &refresh, "test-secret").await;
    assert_eq!(
        (status, &tokens["expires_in"]),
        (StatusCode::OK, &json!(300))
    );
    let new = format!("Bearer {}", words(&tokens, "access_token"));
    app.clock.fetch_add(299, Ordering::SeqCst);
    assert_eq!(with_header(&app, &new).await, Ok(()));
    app.clock.fetch_add(1, Ordering::SeqCst);
    assert_eq!(with_header(&app, &new).await, signed_out());
}

#[tokio::test]
async fn tokens_live_by_real_time_and_not_by_the_banks() {
    let mut me = Customer::new().await;
    me.at("2028-03-22T12:00:00").await;
    assert_eq!(me.accounts().await.today, "2028-03-22");
}

#[tokio::test]
async fn expire_tokens_ends_every_access_token_and_no_refresh_token() {
    let app = App::new(small()).await;
    let other = sign_in(&app.api).await;
    app.happen(&json!({"name": "expire_tokens"})).await;
    for tokens in [&app.tokens, &other] {
        let header = format!("Bearer {}", words(tokens, "access_token"));
        assert_eq!(with_header(&app, &header).await, signed_out());
        let (_, new) = renewed(&app, &words(tokens, "refresh_token"), "test-secret").await;
        let header = format!("Bearer {}", words(&new, "access_token"));
        assert_eq!(with_header(&app, &header).await, Ok(()));
    }
    assert!(app.changes().await.is_empty());
}

#[tokio::test]
async fn revoke_sign_in_ends_every_token_until_the_next_sign_in() {
    let app = App::new(small()).await;
    let other = sign_in(&app.api).await;
    app.happen(&json!({"name": "revoke_sign_in"})).await;
    let gone = (StatusCode::BAD_REQUEST, json!({"error": "invalid_grant"}));
    for tokens in [&app.tokens, &other] {
        let header = format!("Bearer {}", words(tokens, "access_token"));
        assert_eq!(with_header(&app, &header).await, signed_out());
        let refresh = words(tokens, "refresh_token");
        assert_eq!(renewed(&app, &refresh, "test-secret").await, gone);
    }
    let new = sign_in(&app.api).await;
    let header = format!("Bearer {}", words(&new, "access_token"));
    assert_eq!(with_header(&app, &header).await, Ok(()));
}

#[tokio::test]
async fn a_code_needs_its_own_verifier_and_address_and_works_once() {
    let app = App::new(small()).await;
    let gone = (StatusCode::BAD_REQUEST, json!({"error": "invalid_grant"}));
    let first = code(&app).await;
    assert_eq!(exchanged(&app, &first, BACK, "wrong").await, gone);
    let second = code(&app).await;
    assert_eq!(
        exchanged(&app, &second, "http://127.0.0.1:9/other", VERIFIER).await,
        gone
    );
    assert_eq!(exchanged(&app, "wrong", BACK, VERIFIER).await, gone);
    let third = code(&app).await;
    assert_eq!(
        exchanged(&app, &third, BACK, VERIFIER).await.0,
        StatusCode::OK
    );
    assert_eq!(exchanged(&app, &third, BACK, VERIFIER).await, gone);
}

#[tokio::test]
async fn the_token_endpoint_knows_its_client() {
    let app = App::new(small()).await;
    let refresh = words(&app.tokens, "refresh_token");
    let (status, answer) = renewed(&app, &refresh, "wrong").await;
    assert_eq!(
        (status, &answer["error"]),
        (StatusCode::UNAUTHORIZED, &json!("invalid_client"))
    );
    let (status, _) = renewed(&app, "wrong", "test-secret").await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
}

#[tokio::test]
async fn the_sign_in_page_needs_pkce_and_the_right_client() {
    let app = App::new(small()).await;
    for (id, challenge) in [("wrong", "abc"), ("test-client", "")] {
        let query = serde_urlencoded::to_string([
            ("response_type", "code"),
            ("client_id", id),
            ("redirect_uri", BACK),
            ("code_challenge", challenge),
            ("code_challenge_method", "S256"),
        ]);
        let path = format!("/oauth/authorize?{}", query.expect("a query"));
        let (status, answer) = call(&app.api, Method::GET, &path, &Value::Null).await;
        assert_eq!(status, StatusCode::BAD_REQUEST, "{answer}");
    }
}

#[tokio::test]
async fn the_spec_says_where_and_how_to_sign_in() {
    let app = App::new(small()).await;
    let (status, spec) = call(&app.api, Method::GET, "/spec.json", &Value::Null).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(
        spec["auth"]["authorize_url"],
        format!("{}/oauth/authorize", app.address)
    );
    assert_eq!(
        spec["auth"]["token_url"],
        format!("{}/oauth/token", app.address)
    );
}

/// The code must reach the caller: with no address or inside a fragment, it never would.
#[tokio::test]
async fn the_sign_in_page_needs_an_address_to_send_the_browser_back_to() {
    let app = App::new(small()).await;
    for back in ["", "http://127.0.0.1:9/back#part"] {
        let query = serde_urlencoded::to_string([
            ("response_type", "code"),
            ("client_id", "test-client"),
            ("redirect_uri", back),
            ("code_challenge", &challenge(VERIFIER)),
            ("code_challenge_method", "S256"),
        ]);
        let path = format!("/oauth/authorize?{}", query.expect("a query"));
        let request = Request::get(path).body(Body::empty()).expect("a request");
        let page = app.api.clone().oneshot(request).await.expect("an answer");
        assert_eq!(page.status(), StatusCode::BAD_REQUEST, "{back}");
    }
}

#[tokio::test]
async fn the_state_comes_back_as_given_and_only_when_given() {
    let app = App::new(small()).await;
    assert!(!sent_back(&app, "").await.contains("state"));
    assert!(sent_back(&app, "&state=").await.ends_with("&state="));
    assert!(sent_back(&app, "&state=a%26b")
        .await
        .ends_with("&state=a%26b"));
}

#[tokio::test]
async fn an_unreadable_sign_in_step_is_refused_in_the_form_of_oauth() {
    let app = App::new(small()).await;
    let wrong = (StatusCode::BAD_REQUEST, json!({"error": "invalid_request"}));
    let twice = "/oauth/authorize?client_id=test-client&client_id=test-client";
    assert_eq!(
        call(&app.api, Method::GET, twice, &Value::Null).await,
        wrong
    );
    let twice = [("client_id", "test-client"), ("client_id", "test-client")];
    assert_eq!(token(&app.api, &twice).await, wrong);
    let json = json!({"grant_type": "refresh_token"});
    let answer = call(&app.api, Method::POST, "/oauth/token", &json).await;
    assert_eq!(answer, wrong, "a body that is no form");
}

/// The test controls are on their own port only.
#[tokio::test]
async fn the_banks_port_has_no_test_controls() {
    let app = App::new(small()).await;
    for path in ["/changes", "/reset", "/time", "/happen"] {
        let request = Request::get(path).body(Body::empty()).expect("a request");
        let answer = app.api.clone().oneshot(request).await.expect("an answer");
        // A gRPC server may say so in its own way, with 200 and a status that is not 0.
        let status = answer
            .headers()
            .get("grpc-status")
            .map(|one| one.as_bytes() != b"0");
        assert!(
            answer.status() == StatusCode::NOT_FOUND || status == Some(true),
            "{path}"
        );
    }
}

#[tokio::test]
async fn two_sign_ins_work_side_by_side() {
    let app = App::new(small()).await;
    let other = sign_in(&app.api).await;
    let channel = tonic::transport::Channel::from_shared(app.address.clone()).expect("an address");
    let wire = channel.connect().await.expect("the bank answers");
    let mut second = client(&wire, &words(&other, "access_token"));
    read(second.get_accounts(GetAccountsRequest {}).await).expect("the accounts");
    let first = format!("Bearer {}", words(&app.tokens, "access_token"));
    assert_eq!(with_header(&app, &first).await, Ok(()));
    let mut bare = BankClient::new(wire);
    assert_eq!(
        read(bare.get_accounts(GetAccountsRequest {}).await),
        signed_out()
    );
}
