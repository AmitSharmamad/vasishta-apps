//! The tests' own clock and working days, worked out apart from the bank's.

use chrono::{
    DateTime, Datelike, Days, NaiveDate, NaiveDateTime, SecondsFormat, TimeDelta, Utc, Weekday,
};

fn last_sunday(year: i32, month: u32) -> NaiveDateTime {
    let last = NaiveDate::from_ymd_opt(year, month, 31).expect("March and October have 31 days");
    let back = u64::from(last.weekday().num_days_from_sunday());
    let sunday = last - Days::new(back);
    sunday.and_hms_opt(1, 0, 0).expect("a time")
}

/// Berlin is one hour ahead of UTC, and two from the last Sunday of March to that of October.
fn ahead(now: NaiveDateTime) -> TimeDelta {
    let summer = last_sunday(now.year(), 3)..last_sunday(now.year(), 10);
    TimeDelta::hours(if summer.contains(&now) { 2 } else { 1 })
}

pub fn berlin(now: DateTime<Utc>) -> NaiveDateTime {
    now.naive_utc() + ahead(now.naive_utc())
}

/// The moment when Berlin's clocks show this; no test asks for an hour that is skipped or repeated.
pub fn utc(local: NaiveDateTime) -> DateTime<Utc> {
    let winter = local - TimeDelta::hours(1);
    let now = local - ahead(winter);
    now.and_utc()
}

pub fn written(now: DateTime<Utc>) -> String {
    now.to_rfc3339_opts(SecondsFormat::Secs, true)
}

pub fn day(text: &str) -> NaiveDate {
    text.parse().expect("a day")
}

/// The day itself when the bank works on it, or else the next day it does.
pub fn working(from: NaiveDate, holidays: &[NaiveDate]) -> NaiveDate {
    let open = |one: &NaiveDate| {
        !matches!(one.weekday(), Weekday::Sat | Weekday::Sun) && !holidays.contains(one)
    };
    from.iter_days().find(open).expect("a working day")
}

pub fn next_working(after: NaiveDate, holidays: &[NaiveDate]) -> NaiveDate {
    working(after + Days::new(1), holidays)
}

/// The same day of the month some months later, or the last day of a month without it (rule 26).
pub fn months_later(first: NaiveDate, months: u32) -> NaiveDate {
    let month = first.month0() + months;
    let year = first.year() + i32::try_from(month / 12).expect("a small number");
    let on = |number| NaiveDate::from_ymd_opt(year, month % 12 + 1, number);
    (28..=first.day())
        .rev()
        .chain([first.day()])
        .find_map(on)
        .expect("a day")
}

#[test]
fn berlin_changes_its_clocks_on_28_march_and_31_october_2027() {
    let shown = [
        ("2027-03-28T00:59:59Z", "2027-03-28T01:59:59"),
        ("2027-03-28T01:00:00Z", "2027-03-28T03:00:00"),
        ("2027-10-31T00:59:59Z", "2027-10-31T02:59:59"),
        ("2027-10-31T01:00:00Z", "2027-10-31T02:00:00"),
    ];
    for (now, local) in shown {
        let expected: NaiveDateTime = local.parse().expect("a time");
        assert_eq!(berlin(now.parse().expect("a time")), expected);
    }
}

#[test]
fn a_month_without_the_day_gives_its_last_day() {
    let first = day("2027-12-31");
    assert_eq!(months_later(first, 2), day("2028-02-29"));
    assert_eq!(months_later(first, 3), day("2028-03-31"));
    assert_eq!(months_later(day("2027-03-05"), 10), day("2028-01-05"));
}
