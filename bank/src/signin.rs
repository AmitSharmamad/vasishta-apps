//! OAuth for the one customer: a code with PKCE, a token for five minutes, a refresh token.
//!
//! Tokens live by the real clock, never by the bank's own date, and outlive a reset.

use std::collections::{HashMap, HashSet};
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::time::{SystemTime, UNIX_EPOCH};

use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine};
use serde::Serialize;
use sha2::{Digest, Sha256};

pub const TOKEN_S: u64 = 300;
const CODE_S: u64 = 300;

/// A sign-in step turned down, by OAuth's own name for the reason.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Denied(pub &'static str);

/// Seconds since 1970, or whatever a test says.
pub type Clock = Box<dyn Fn() -> u64 + Send + Sync>;

#[derive(Debug, Serialize)]
pub struct Tokens {
    pub access_token: String,
    pub token_type: &'static str,
    pub expires_in: u64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub refresh_token: Option<String>,
}

struct Code {
    redirect: String,
    challenge: String,
    until: u64,
}

#[derive(Default)]
struct Given {
    codes: HashMap<String, Code>,
    access: HashMap<String, u64>,
    refresh: HashSet<String>,
}

pub struct SignIn {
    client_id: String,
    client_secret: String,
    clock: Clock,
    given: Mutex<Given>,
}

pub fn real_clock() -> Clock {
    Box::new(|| {
        let since = SystemTime::now().duration_since(UNIX_EPOCH);
        since.expect("it is after 1970").as_secs()
    })
}

pub fn challenge(verifier: &str) -> String {
    URL_SAFE_NO_PAD.encode(Sha256::digest(verifier))
}

fn secret() -> String {
    let mut bytes = [0; 32];
    getrandom::getrandom(&mut bytes).expect("the system gives random bytes");
    URL_SAFE_NO_PAD.encode(bytes)
}

impl SignIn {
    pub fn new(client_id: String, client_secret: String, clock: Clock) -> Self {
        Self {
            client_id,
            client_secret,
            clock,
            given: Mutex::default(),
        }
    }

    fn lock(&self) -> MutexGuard<Given> {
        self.given.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// The code the browser goes back with.
    pub fn authorize(
        &self,
        client_id: &str,
        redirect: &str,
        challenge: &str,
        method: &str,
    ) -> Result<String, Denied> {
        if client_id != self.client_id {
            return Err(Denied("unauthorized_client"));
        }
        let reachable = !redirect.is_empty() && !redirect.contains('#');
        if method != "S256" || challenge.is_empty() || !reachable {
            return Err(Denied("invalid_request"));
        }
        let code = secret();
        let held = Code {
            redirect: redirect.to_owned(),
            challenge: challenge.to_owned(),
            until: (self.clock)() + CODE_S,
        };
        self.lock().codes.insert(code.clone(), held);
        Ok(code)
    }

    pub fn client(&self, client_id: &str, client_secret: &str) -> Result<(), Denied> {
        if client_id == self.client_id && client_secret == self.client_secret {
            return Ok(());
        }
        Err(Denied("invalid_client"))
    }

    /// A code works once, for its own address and verifier.
    pub fn exchange(&self, code: &str, redirect: &str, verifier: &str) -> Result<Tokens, Denied> {
        let mut given = self.lock();
        given
            .codes
            .remove(code)
            .filter(|held| held.until > (self.clock)())
            .filter(|held| held.redirect == redirect && held.challenge == challenge(verifier))
            .ok_or(Denied("invalid_grant"))?;
        let refresh = secret();
        given.refresh.insert(refresh.clone());
        Ok(self.issue(&mut given, Some(refresh)))
    }

    pub fn renew(&self, refresh: &str) -> Result<Tokens, Denied> {
        let mut given = self.lock();
        if !given.refresh.contains(refresh) {
            return Err(Denied("invalid_grant"));
        }
        Ok(self.issue(&mut given, None))
    }

    fn issue(&self, given: &mut Given, refresh_token: Option<String>) -> Tokens {
        let access_token = secret();
        given
            .access
            .insert(access_token.clone(), (self.clock)() + TOKEN_S);
        Tokens {
            access_token,
            token_type: "Bearer",
            expires_in: TOKEN_S,
            refresh_token,
        }
    }

    /// Whether this `authorization` value is good now.
    pub fn valid(&self, header: &str) -> bool {
        let Some((kind, token)) = header.split_once(' ') else {
            return false;
        };
        let until = self.lock().access.get(token).copied();
        kind.eq_ignore_ascii_case("bearer") && until.is_some_and(|one| one > (self.clock)())
    }

    pub fn expire(&self) {
        self.lock().access.clear();
    }

    pub fn revoke(&self) {
        *self.lock() = Given::default();
    }
}

#[cfg(test)]
mod tests {
    use super::challenge;

    #[test]
    fn the_challenge_is_the_one_in_the_standard() {
        let verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk";
        assert_eq!(
            challenge(verifier),
            "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
        );
    }
}
