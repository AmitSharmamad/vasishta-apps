//! Days in Berlin, six o'clock there, and working days.

use std::collections::BTreeSet;

use chrono::{DateTime, Datelike, Days, Months, NaiveDate, SecondsFormat, TimeZone, Utc, Weekday};
use chrono_tz::Europe::Berlin;

use crate::records::Frequency;

const WRITTEN: &str = "%Y-%m-%d";
const WIDTH: usize = 10;

pub type Holidays = BTreeSet<NaiveDate>;

/// A day written exactly like 2027-03-31, so its year has four digits and no sign.
pub fn parsed(text: &str) -> Option<NaiveDate> {
    let day = NaiveDate::parse_from_str(text, WRITTEN).ok()?;
    (text.len() == WIDTH && day.to_string() == text).then_some(day)
}

/// A time as every reply writes it: 2027-03-22T08:00:00Z.
pub fn shown(at: DateTime<Utc>) -> String {
    at.to_rfc3339_opts(SecondsFormat::Secs, true)
}

pub fn in_berlin(at: DateTime<Utc>) -> NaiveDate {
    at.with_timezone(&Berlin).date_naive()
}

/// 06:00 in Berlin, an hour that no clock change skips or repeats.
pub fn six(day: NaiveDate) -> DateTime<Utc> {
    day.and_hms_opt(6, 0, 0)
        .and_then(|local| Berlin.from_local_datetime(&local).single())
        .expect("06:00 happens once a day")
        .to_utc()
}

pub fn is_working(holidays: &Holidays, day: NaiveDate) -> bool {
    !matches!(day.weekday(), Weekday::Sat | Weekday::Sun) && !holidays.contains(&day)
}

/// The day itself when it is a working day, or the next one.
pub fn working(holidays: &Holidays, day: NaiveDate) -> NaiveDate {
    day.iter_days()
        .find(|one| is_working(holidays, *one))
        .expect("a working day comes")
}

/// The first working day after this day.
pub fn next_working(holidays: &Holidays, day: NaiveDate) -> NaiveDate {
    working(holidays, day + Days::new(1))
}

/// The day a standing order falls due after `runs` earlier ones; a short month gives its last day.
pub fn due(first: NaiveDate, frequency: Frequency, runs: u32) -> NaiveDate {
    match frequency {
        Frequency::Weekly => first + Days::new(7 * u64::from(runs)),
        Frequency::Monthly => first + Months::new(runs),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn day(text: &str) -> NaiveDate {
        parsed(text).expect("a day")
    }

    fn easter() -> Holidays {
        [day("2027-03-26"), day("2027-03-29")].into()
    }

    #[test]
    fn a_day_has_one_way_to_be_written() {
        assert!(parsed("2027-03-31").is_some());
        for wrong in [
            "",
            "2027-3-31",
            "2027-02-29",
            "31.03.2027",
            " 2027-03-31",
            "+2027-03-31",
            "+10000-01-01",
            "-262143-01-01",
            "2027-03-31T00:00:00Z",
        ] {
            assert_eq!(parsed(wrong), None, "{wrong}");
        }
    }

    #[test]
    fn six_in_berlin_moves_in_utc_when_the_clocks_change() {
        assert_eq!(
            six(day("2027-03-27")).to_rfc3339(),
            "2027-03-27T05:00:00+00:00"
        );
        assert_eq!(
            six(day("2027-03-28")).to_rfc3339(),
            "2027-03-28T04:00:00+00:00"
        );
        assert_eq!(
            six(day("2026-10-24")).to_rfc3339(),
            "2026-10-24T04:00:00+00:00"
        );
        assert_eq!(
            six(day("2026-10-25")).to_rfc3339(),
            "2026-10-25T05:00:00+00:00"
        );
    }

    #[test]
    fn the_day_in_berlin_starts_before_the_day_in_utc() {
        let at = |text: &str| in_berlin(text.parse().expect("a time")).to_string();
        assert_eq!(at("2027-03-27T22:59:59Z"), "2027-03-27");
        assert_eq!(at("2027-03-27T23:00:00Z"), "2027-03-28");
        assert_eq!(at("2027-03-28T21:59:59Z"), "2027-03-28");
        assert_eq!(at("2027-03-28T22:00:00Z"), "2027-03-29");
    }

    #[test]
    fn working_days_pass_over_weekends_and_holidays() {
        let held = easter();
        assert_eq!(working(&held, day("2027-03-25")), day("2027-03-25"));
        assert_eq!(working(&held, day("2027-03-26")), day("2027-03-30"));
        assert_eq!(next_working(&held, day("2027-03-25")), day("2027-03-30"));
        assert_eq!(next_working(&held, day("2027-03-19")), day("2027-03-22"));
        assert_eq!(next_working(&held, day("2027-03-20")), day("2027-03-22"));
    }

    #[test]
    fn a_monthly_day_comes_back_after_a_short_month() {
        let days: Vec<String> = (0..5)
            .map(|runs| due(day("2027-12-31"), Frequency::Monthly, runs).to_string())
            .collect();
        let expected = [
            "2027-12-31",
            "2028-01-31",
            "2028-02-29",
            "2028-03-31",
            "2028-04-30",
        ];
        assert_eq!(days, expected);
        assert_eq!(
            due(day("2027-03-22"), Frequency::Weekly, 2),
            day("2027-04-05")
        );
    }
}
