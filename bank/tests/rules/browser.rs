//! A page in a browser can call the bank, and reads the bank's own date.

use crate::common::{full, App};
use axum::body::{to_bytes, Body};
use axum::http::{Method, Request, Response, StatusCode};
use tower::ServiceExt;

const PATH: &str = "/linden.bank.v1.Bank/GetAccounts";
/// A frame with an empty message: no flags, then its length in four bytes.
const EMPTY: [u8; 5] = [0; 5];

async fn sent(app: &App, method: Method, token: &str) -> Response<Body> {
    let request = Request::builder()
        .method(method)
        .uri(PATH)
        .header("origin", "null")
        .header("content-type", "application/grpc-web+proto")
        .header("authorization", format!("Bearer {token}"))
        .body(Body::from(EMPTY.to_vec()))
        .expect("a request");
    app.api.clone().oneshot(request).await.expect("an answer")
}

fn header<'a>(answer: &'a Response<Body>, name: &str) -> &'a str {
    answer.headers()[name].to_str().expect("text")
}

#[tokio::test]
async fn a_page_asks_first_and_then_calls() {
    let app = App::new(full()).await;
    let asked = sent(&app, Method::OPTIONS, "").await;
    assert_eq!(asked.status(), StatusCode::NO_CONTENT);
    assert_eq!(header(&asked, "access-control-allow-origin"), "*");
    assert!(header(&asked, "access-control-allow-headers").contains("authorization"));

    let token = app.tokens["access_token"].as_str().expect("a token");
    let answer = sent(&app, Method::POST, token).await;
    assert_eq!(answer.status(), StatusCode::OK);
    assert_eq!(header(&answer, "date"), "Mon, 22 Mar 2027 08:00:00 GMT");
    assert_eq!(header(&answer, "access-control-allow-origin"), "*");
    let body = to_bytes(answer.into_body(), usize::MAX)
        .await
        .expect("a body");
    let ended = b"grpc-status:0";
    assert!(body.windows(ended.len()).any(|part| part == ended));
}

#[tokio::test]
async fn a_page_needs_the_sign_in_too() {
    let app = App::new(full()).await;
    let answer = sent(&app, Method::POST, "wrong").await;
    assert_eq!(header(&answer, "grpc-status"), "16");
    assert!(header(&answer, "access-control-expose-headers").contains("grpc-message"));
}
