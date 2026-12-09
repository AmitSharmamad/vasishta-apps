//! A small bank for one customer. The rules are in `book`, and know nothing of gRPC or HTTP.

pub mod api;
pub mod book;
pub mod browser;
pub mod controls;
pub mod data;
pub mod days;
pub mod morning;
pub mod outside;
pub mod records;
pub mod refused;
pub mod service;
pub mod signin;
pub mod store;

pub mod contract {
    tonic::include_proto!("linden.bank.v1");

    /// The compiled contract with its comments, as `/spec.json` gives it out.
    pub const DESCRIPTORS: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/bank.bin"));
}
