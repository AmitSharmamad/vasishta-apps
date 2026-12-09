//! A page in a browser can call the app, and reads the app's own date.

use std::{path::Path, sync::Arc};

use axum::{
    body::Body,
    http::{Method, Request, Response, StatusCode},
};
use http_body_util::BodyExt;
use tower::ServiceExt;

use crate::app::{small, KEY};
use sheets::{
    api::{api, KEY_HEADER},
    store::Store,
};

/// A frame with an empty message: no flags, then its length in four bytes.
const EMPTY: [u8; 5] = [0; 5];

async fn sent(method: Method, key: &str) -> Response<Body> {
    let data = serde_json::from_value(small()).unwrap();
    let store = Arc::new(Store::open(Path::new(":memory:"), data).unwrap());
    let request = Request::builder()
        .method(method)
        .uri("/gridline.sheets.v1.Sheets/ListWorkbooks")
        .header("origin", "null")
        .header("content-type", "application/grpc-web+proto")
        .header(KEY_HEADER, key)
        .body(Body::from(EMPTY.to_vec()))
        .unwrap();
    api(store, KEY.into(), "http://127.0.0.1").oneshot(request).await.unwrap()
}

fn header<'a>(answer: &'a Response<Body>, name: &str) -> &'a str {
    answer.headers()[name].to_str().unwrap()
}

#[tokio::test]
async fn a_page_asks_first_and_then_calls() {
    let asked = sent(Method::OPTIONS, "").await;
    assert_eq!(asked.status(), StatusCode::NO_CONTENT);
    assert_eq!(header(&asked, "access-control-allow-origin"), "*");
    assert!(header(&asked, "access-control-allow-headers").contains(KEY_HEADER));

    let answer = sent(Method::POST, KEY).await;
    assert_eq!(answer.status(), StatusCode::OK);
    assert_eq!(header(&answer, "date"), "Mon, 22 Mar 2027 08:00:00 GMT");
    assert_eq!(header(&answer, "access-control-allow-origin"), "*");
    let body = answer.into_body().collect().await.unwrap().to_bytes();
    let ended = b"grpc-status:0";
    assert!(body.windows(ended.len()).any(|part| part == ended));
}

#[tokio::test]
async fn a_page_needs_the_key_too() {
    let answer = sent(Method::POST, "wrong").await;
    assert_eq!(header(&answer, "grpc-status"), "16");
    assert!(header(&answer, "access-control-expose-headers").contains("grpc-message"));
}
