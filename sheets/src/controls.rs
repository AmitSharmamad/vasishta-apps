//! The test controls, on their own port: reset, time, changes, and what happens from outside.

use std::sync::Arc;

use axum::{
    body::Bytes,
    extract::{DefaultBodyLimit, State},
    http::StatusCode,
    response::{IntoResponse, Response},
    routing::{get, post, put},
    Json, Router,
};
use serde::{de::DeserializeOwned, Deserialize};
use serde_json::{json, Value};

use crate::{
    changes::Change,
    data::{moment, shown, Data},
    errors::{refused, Code, Outcome, Refused},
    store::Store,
};

const LARGEST_BODY: usize = 32 * 1024 * 1024;

type Answer = Outcome<Json<Value>>;
type Held = State<Arc<Store>>;

pub fn controls(store: Arc<Store>) -> Router {
    Router::new()
        .route("/health", get(health))
        .route("/reset", post(reset))
        .route("/time", put(time))
        .route("/changes", get(changes))
        .route("/happen", post(happen))
        .layer(DefaultBodyLimit::max(LARGEST_BODY))
        .with_state(store)
}

impl IntoResponse for Refused {
    fn into_response(self) -> Response {
        let error = json!({"code": self.code.name(), "message": self.message});
        (StatusCode::BAD_REQUEST, Json(json!({"error": error}))).into_response()
    }
}

fn read<T: DeserializeOwned>(body: &[u8]) -> Outcome<T> {
    Ok(serde_json::from_slice(body)?)
}

async fn health(State(store): Held) -> Json<Value> {
    Json(json!({"now": store.read(|desk| shown(desk.now))}))
}

async fn reset(State(store): Held, body: Bytes) -> Answer {
    let data: Option<Data> = if body.is_empty() { None } else { Some(read(&body)?) };
    store.reset(data.as_ref())?;
    Ok(health(State(store)).await)
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Time {
    now: String,
}

async fn time(State(store): Held, body: Bytes) -> Answer {
    store.forward(moment(&read::<Time>(&body)?.now)?)?;
    Ok(health(State(store)).await)
}

async fn changes(State(store): Held) -> Json<Value> {
    Json(json!({"changes": store.changes()}))
}

async fn happen(State(store): Held, body: Bytes) -> Answer {
    let mut given: serde_json::Map<String, Value> = read(&body)?;
    let name = given.remove("name").unwrap_or_default();
    match name.as_str() {
        Some("edit") => {
            // The change in an object of its own, or flat beside its method's name.
            let change = match given.remove("change") {
                Some(Value::String(method)) => json!({method: given}),
                Some(change) if given.is_empty() => change,
                _ => return Err(refused(Code::Malformed, "'edit' takes one 'change'")),
            };
            let change: Change = serde_json::from_value(change)?;
            return Ok(Json(json!(store.change("", &change)?)));
        }
        Some("revoke_key") if given.is_empty() => store.revoke_key(true)?,
        Some("restore_key") if given.is_empty() => store.revoke_key(false)?,
        _ => {
            let message = "'name' is edit, revoke_key or restore_key; only edit has other fields";
            return Err(refused(Code::Malformed, message));
        }
    }
    Ok(Json(json!({"done": name})))
}
