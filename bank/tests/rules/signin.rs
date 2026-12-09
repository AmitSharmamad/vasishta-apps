//! Tokens run out by the clock, are renewed, and can be revoked.

use std::sync::atomic::Ordering;

use axum::http::StatusCode;
use bank::contract::GetAccountsRequest;
use bank::signin::TOKEN_S;
use serde_json::{json, Value};

use crate::common::{small, token, App};

async fn signed_in(app: &mut App) -> bool {
    app.bank.get_accounts(GetAccountsRequest {}).await.is_ok()
}

async fn renewed(app: &App) -> (StatusCode, Value) {
    let refresh = app.tokens["refresh_token"]
        .as_str()
        .expect("a refresh token");
    let form = [
        ("grant_type", "refresh_token"),
        ("client_id", "test-client"),
        ("client_secret", "test-secret"),
        ("refresh_token", refresh),
    ];
    token(&app.api, &form).await
}

#[tokio::test]
async fn a_token_lasts_five_minutes_and_outlives_a_reset() {
    let mut app = App::new(small()).await;
    assert_eq!(app.tokens["expires_in"], 300);
    app.reset(&Value::Null).await;
    app.clock.fetch_add(TOKEN_S - 1, Ordering::SeqCst);
    assert!(signed_in(&mut app).await);
    app.clock.fetch_add(1, Ordering::SeqCst);
    assert!(!signed_in(&mut app).await);
    assert_eq!(renewed(&app).await.0, StatusCode::OK);
}

#[tokio::test]
async fn tokens_expire_and_are_revoked_from_outside() {
    let mut app = App::new(small()).await;
    app.happen(&json!({"name": "expire_tokens"})).await;
    assert!(!signed_in(&mut app).await);
    assert_eq!(renewed(&app).await.0, StatusCode::OK);
    app.happen(&json!({"name": "revoke_sign_in"})).await;
    assert_eq!(
        renewed(&app).await,
        (StatusCode::BAD_REQUEST, json!({"error": "invalid_grant"}))
    );
}
