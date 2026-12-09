//! What a page in a browser needs: leave to call from anywhere, and to read the answer's headers.
//! The `date` is the app's own time, so that no real date contradicts the data.

use std::sync::Arc;

use axum::extract::{Request, State};
use axum::http::header::{
    ACCESS_CONTROL_ALLOW_HEADERS, ACCESS_CONTROL_ALLOW_ORIGIN, ACCESS_CONTROL_EXPOSE_HEADERS, DATE,
};
use axum::http::{HeaderValue, Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};

use crate::store::Store;

const SEEN: &str = "date, grpc-status, grpc-message";

pub async fn open(State(store): State<Arc<Store>>, request: Request, next: Next) -> Response {
    let mut answer = if request.method() == Method::OPTIONS {
        StatusCode::NO_CONTENT.into_response()
    } else {
        next.run(request).await
    };
    let now = store.read(|book| book.now.format("%a, %d %b %Y %H:%M:%S GMT").to_string());
    let headers = answer.headers_mut();
    headers.insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
    headers.insert(
        ACCESS_CONTROL_ALLOW_HEADERS,
        HeaderValue::from_static("authorization, content-type, x-grpc-web"),
    );
    headers.insert(
        ACCESS_CONTROL_EXPOSE_HEADERS,
        HeaderValue::from_static(SEEN),
    );
    if let Ok(date) = HeaderValue::try_from(now) {
        headers.insert(DATE, date);
    }
    answer
}
