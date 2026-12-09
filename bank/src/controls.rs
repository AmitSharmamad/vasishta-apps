//! The test controls, on their own port: reset, time, changes, and what happens from outside.

use std::sync::Arc;

use axum::body::Bytes;
use axum::extract::State;
use axum::http::StatusCode;
use axum::response::{IntoResponse, Response};
use axum::routing::{get, post, put};
use axum::{Json, Router};
use chrono::{DateTime, SubsecRound, Utc};
use serde::de::DeserializeOwned;
use serde::Deserialize;
use serde_json::{json, Value};

use crate::data::Data;
use crate::days::shown;
use crate::records::{CloseAccount, MoneyIn, NewCardPayment};
use crate::refused::{Kind, Refused};
use crate::signin::SignIn;
use crate::store::Store;

#[derive(Clone)]
struct Parts {
    store: Arc<Store>,
    signin: Arc<SignIn>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Time {
    now: DateTime<Utc>,
}

#[derive(Deserialize)]
#[serde(tag = "name", rename_all = "snake_case", deny_unknown_fields)]
enum Happening {
    CardPayment(NewCardPayment),
    MoneyIn(MoneyIn),
    CloseAccount(CloseAccount),
    ExpireTokens {},
    RevokeSignIn {},
}

impl IntoResponse for Refused {
    fn into_response(self) -> Response {
        let status = match self.kind {
            Kind::Invalid => StatusCode::BAD_REQUEST,
            Kind::SignedOut => StatusCode::UNAUTHORIZED,
            Kind::Missing => StatusCode::NOT_FOUND,
            Kind::Exists | Kind::Stopped => StatusCode::CONFLICT,
        };
        let error = json!({"error": {"code": self.code, "message": self.message}});
        (status, Json(error)).into_response()
    }
}

pub fn controls(store: Arc<Store>, signin: Arc<SignIn>) -> Router {
    Router::new()
        .route("/health", get(health))
        .route("/reset", post(reset))
        .route("/time", put(forward))
        .route("/changes", get(changes))
        .route("/happen", post(happen))
        .with_state(Parts { store, signin })
}

fn given<Body: DeserializeOwned>(body: &[u8]) -> Result<Body, Refused> {
    serde_json::from_slice(body).map_err(|fault| Refused::invalid("MALFORMED", fault.to_string()))
}

async fn health(State(parts): State<Parts>) -> Json<Value> {
    Json(json!({"now": shown(parts.store.read(|book| book.now))}))
}

async fn reset(State(parts): State<Parts>, body: Bytes) -> Result<Json<Value>, Refused> {
    let data: Option<Data> = if body.is_empty() {
        None
    } else {
        Some(given(&body)?)
    };
    parts.store.reset(data.as_ref())?;
    Ok(health(State(parts)).await)
}

async fn forward(State(parts): State<Parts>, body: Bytes) -> Result<Json<Value>, Refused> {
    // In whole seconds, as every reply shows it, so that a time it gave can be sent back.
    let to = given::<Time>(&body)?.now.trunc_subsecs(0);
    parts.store.forward(to)?;
    Ok(health(State(parts)).await)
}

async fn changes(State(parts): State<Parts>) -> Json<Value> {
    Json(json!({"changes": parts.store.changes()}))
}

async fn happen(State(parts): State<Parts>, body: Bytes) -> Result<Json<Value>, Refused> {
    let store = &parts.store;
    Ok(Json(match given(&body)? {
        Happening::CardPayment(new) => json!(store.write(|book| book.charge_card(&new))?),
        Happening::MoneyIn(new) => json!(store.write(|book| book.receive(&new))?),
        Happening::CloseAccount(new) => {
            json!({"iban": store.write(|book| book.close_account(&new))?})
        }
        Happening::ExpireTokens {} => {
            parts.signin.expire();
            json!({"done": "expire_tokens"})
        }
        Happening::RevokeSignIn {} => {
            parts.signin.revoke();
            json!({"done": "revoke_sign_in"})
        }
    }))
}
