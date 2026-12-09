//! A CSV text cut into fields, and what each field means.

use crate::{number::Number, value::Value};

/// The lines of the text, each with as many fields as the first; or what is wrong with it.
pub fn lines(text: &str, separator: char) -> Result<Vec<Vec<String>>, String> {
    let mut rest = text.strip_prefix('\u{feff}').unwrap_or(text);
    let mut found: Vec<Vec<String>> = Vec::new();
    let mut number = 1;
    while !rest.is_empty() {
        if let Some(after) = line_end(rest) {
            rest = after;
            number += 1;
            continue;
        }
        let before = rest;
        let (fields, after) =
            line(rest, separator).map_err(|fault| format!("line {number}: {fault}"))?;
        let wanted = found.first().map_or(fields.len(), Vec::len);
        if fields.len() != wanted {
            let count = fields.len();
            return Err(format!("line {number}: it has {count} fields and the first has {wanted}"));
        }
        found.push(fields);
        rest = after;
        number += before[..before.len() - rest.len()].matches('\n').count();
    }
    if found.is_empty() {
        return Err("there is no field in the text".into());
    }
    Ok(found)
}

/// What follows a line end at the front of the text, if there is one.
fn line_end(text: &str) -> Option<&str> {
    text.strip_prefix("\r\n").or_else(|| text.strip_prefix('\n'))
}

/// The fields of the first line, and the text after its line end.
fn line(text: &str, separator: char) -> Result<(Vec<String>, &str), String> {
    let mut fields = Vec::new();
    let mut rest = text;
    loop {
        let (field, after) = match rest.strip_prefix('"') {
            Some(quoted) => quoted_field(quoted)?,
            None => plain_field(rest, separator),
        };
        fields.push(field);
        if let Some(next) = after.strip_prefix(separator) {
            rest = next;
        } else if after.is_empty() {
            return Ok((fields, after));
        } else if let Some(next) = line_end(after) {
            return Ok((fields, next));
        } else {
            return Err("a separator or the line's end must follow a closing quote".into());
        }
    }
}

fn plain_field(text: &str, separator: char) -> (String, &str) {
    let mut end = text.find([separator, '\n']).unwrap_or(text.len());
    if text[end..].starts_with('\n') && text[..end].ends_with('\r') {
        end -= 1;
    }
    (text[..end].into(), &text[end..])
}

/// The field after its opening quote, and the text after its closing one.
fn quoted_field(text: &str) -> Result<(String, &str), String> {
    let mut field = String::new();
    let mut rest = text;
    loop {
        let (part, after) = rest.split_once('"').ok_or("a quote is never closed")?;
        field += part;
        let Some(next) = after.strip_prefix('"') else { return Ok((field, after)) };
        field.push('"');
        rest = next;
    }
}

pub fn meaning(field: &str, decimal_comma: bool) -> Value {
    if field.is_empty() {
        return Value::Empty;
    }
    let (decimal, thousands) = if decimal_comma { (',', '.') } else { ('.', ',') };
    let (whole, decimals) = match field.split_once(decimal) {
        Some((whole, decimals)) => (whole, Some(decimals)),
        None => (field, None),
    };
    if grouped(whole, thousands) {
        let mut plain = whole.replace(thousands, "");
        if let Some(decimals) = decimals {
            plain = format!("{plain}.{decimals}");
        }
        if let Some(number) = Number::written(&plain) {
            return Value::Number(number);
        }
    }
    Value::truth_or_text(field)
}

/// Whether the thousands marks, if there are any, stand at every third digit.
fn grouped(whole: &str, mark: char) -> bool {
    let mut parts = whole.strip_prefix('-').unwrap_or(whole).split(mark);
    let first = parts.next().map_or(0, str::len);
    let others: Vec<usize> = parts.map(str::len).collect();
    others.is_empty() || ((1..=3).contains(&first) && others.iter().all(|one| *one == 3))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn read(text: &str) -> Result<Vec<Vec<String>>, String> {
        lines(text, ',')
    }

    #[test]
    fn quotes_keep_separators_line_ends_and_quotes() {
        assert_eq!(read("a,b\r\nc,d").unwrap(), [["a", "b"], ["c", "d"]]);
        assert_eq!(read("\u{feff}a,\n\n\r\n,b\n").unwrap(), [["a", ""], ["", "b"]]);
        assert_eq!(read("\"a,\"\"b\"\"\r\nc\",d").unwrap(), [["a,\"b\"\r\nc", "d"]]);
        assert_eq!(read("5\" pipe, \"x\"\n").unwrap(), [["5\" pipe", " \"x\""]]);
        assert_eq!(read("\"\"").unwrap(), [[""]]);
        assert_eq!(read("a\rb,\r").unwrap(), [["a\rb", "\r"]]);
        assert_eq!(lines("a;b,c", ';').unwrap(), [["a", "b,c"]]);
    }

    #[test]
    fn what_is_wrong_names_the_line() {
        for (text, line) in [
            ("a,b\nc", "line 2"),
            ("a\n\n\"b", "line 3"),
            ("\"a\nb\"\n\"c\"d", "line 3"),
            ("\"a\" ,b", "line 1"),
        ] {
            assert!(read(text).unwrap_err().starts_with(line), "{text}");
        }
        assert!(read("").is_err() && read("\n\r\n").is_err() && read("\u{feff}").is_err());
    }

    #[test]
    fn numbers_may_have_thousands_marks_and_a_decimal_comma() {
        for (field, comma, number) in [
            ("1,234.50", false, "1234.5"),
            ("1.234,50", true, "1234.5"),
            ("-1.234.567", true, "-1234567"),
            ("12,5", true, "12.5"),
            ("238.40", false, "238.4"),
            ("1.234", true, "1234"),
            ("999", true, "999"),
        ] {
            assert_eq!(meaning(field, comma), Value::plain(number), "{field}");
        }
        for (field, comma) in [
            ("1234,567.5", false),
            ("1,23", false),
            ("01.04.2027", true),
            ("2.0", true),
            ("1.234.50", true),
            ("1,234,5", true),
            (",5", true),
            ("5,", true),
            (",123", false),
            ("0,123", false),
            ("1,5.5", true),
            ("=A1", false),
            ("'5", false),
            ("-", false),
        ] {
            assert_eq!(meaning(field, comma), Value::Text(field.into()), "{field}");
        }
        assert_eq!(meaning("True", false), Value::Truth(true));
        assert_eq!(meaning("", false), Value::Empty);
    }
}
