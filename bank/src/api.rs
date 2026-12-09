//! The port the agent's side uses: gRPC and gRPC-Web behind the sign-in, the sign-in itself, and `/spec.json`.

use std::sync::Arc;

use axum::extract::rejection::{FormRejection, QueryRejection};
use axum::extract::{Query, State};
use axum::http::header::LOCATION;
use axum::http::{HeaderValue, StatusCode};
use axum::middleware::from_fn_with_state;
use axum::response::{IntoResponse, Response};
use axum::routing::{get, post};
use axum::{Form, Json, Router};
use base64::{engine::general_purpose::STANDARD, Engine};
use serde::Deserialize;
use serde_json::{json, Value};
use tonic::service::Routes;
use tonic::{Request, Status};

use crate::browser;
use crate::contract::{bank_server::BankServer, DESCRIPTORS};
use crate::refused::{Kind, Refused};
use crate::service::Service;
use crate::signin::{Denied, SignIn, Tokens};
use crate::store::Store;

#[derive(Default, Deserialize)]
#[serde(default)]
struct Asked {
    client_id: String,
    redirect_uri: String,
    code_challenge: String,
    code_challenge_method: String,
    state: Option<String>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Grant {
    grant_type: String,
    client_id: String,
    client_secret: String,
    code: String,
    redirect_uri: String,
    code_verifier: String,
    refresh_token: String,
}

impl IntoResponse for Denied {
    fn into_response(self) -> Response {
        let status = match self.0 {
            "invalid_client" => StatusCode::UNAUTHORIZED,
            _ => StatusCode::BAD_REQUEST,
        };
        (status, Json(json!({"error": self.0}))).into_response()
    }
}

/// `address` is where the bank is reached from outside, such as http://127.0.0.1:4106.
pub fn api(store: Arc<Store>, signin: Arc<SignIn>, address: &str) -> Router {
    let guard = Arc::clone(&signin);
    let signed = move |request: Request<()>| {
        let header = request.metadata().get("authorization");
        let given = header.and_then(|value| value.to_str().ok());
        if given.is_some_and(|value| guard.valid(value)) {
            return Ok(request);
        }
        let message = "sign in again: the token is missing, wrong or expired";
        Err(Status::from(Refused::new(
            Kind::SignedOut,
            "NOT_SIGNED_IN",
            message,
        )))
    };
    let bank = BankServer::with_interceptor(
        Service {
            store: Arc::clone(&store),
        },
        signed,
    );
    let file = spec(address);
    let web = Router::new()
        .route("/oauth/authorize", get(authorize))
        .route("/oauth/token", post(token))
        .route("/spec.json", get(|| async { Json(file) }))
        .with_state(signin);
    Routes::new(tonic_web::enable(bank))
        .into_axum_router()
        .merge(web)
        .layer(from_fn_with_state(store, browser::open))
}

/// The file that installs the bank: where it is, how to sign in, and the compiled contract.
fn spec(address: &str) -> Value {
    json!({
        "url": address,
        "version": env!("CARGO_PKG_VERSION"),
        "auth": {
            "type": "oauth",
            "grant": "authorization_code",
            "authorize_url": format!("{address}/oauth/authorize"),
            "token_url": format!("{address}/oauth/token"),
            "scopes": ["bank"],
        },
        "descriptors": STANDARD.encode(DESCRIPTORS),
    })
}

/// The sign-in page: it approves the one customer at once and sends the browser back.
async fn authorize(
    State(signin): State<Arc<SignIn>>,
    asked: Result<Query<Asked>, QueryRejection>,
) -> Result<Response, Denied> {
    let Query(asked) = asked.map_err(|_| Denied("invalid_request"))?;
    let redirect = &asked.redirect_uri;
    let code = signin.authorize(
        &asked.client_id,
        redirect,
        &asked.code_challenge,
        &asked.code_challenge_method,
    )?;
    let query =
        serde_urlencoded::to_string([("code", Some(&code)), ("state", asked.state.as_ref())])
            .map_err(|_| Denied("invalid_request"))?;
    let join = if redirect.contains('?') { '&' } else { '?' };
    let back = HeaderValue::try_from(format!("{redirect}{join}{query}"))
        .map_err(|_| Denied("invalid_request"))?;
    Ok((StatusCode::FOUND, [(LOCATION, back)]).into_response())
}

async fn token(
    State(signin): State<Arc<SignIn>>,
    asked: Result<Form<Grant>, FormRejection>,
) -> Result<Json<Tokens>, Denied> {
    let Form(asked) = asked.map_err(|_| Denied("invalid_request"))?;
    signin.client(&asked.client_id, &asked.client_secret)?;
    let tokens = match asked.grant_type.as_str() {
        "authorization_code" => {
            signin.exchange(&asked.code, &asked.redirect_uri, &asked.code_verifier)
        }
        "refresh_token" => signin.renew(&asked.refresh_token),
        _ => Err(Denied("unsupported_grant_type")),
    };
    tokens.map(Json)
}
