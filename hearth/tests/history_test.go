package tests

import (
	"fmt"
	"testing"

	"hearth/src/rules"
)

func (a *app) history(id, measure, per, from, to string) record {
	a.t.Helper()
	return a.call("GET", historyPath(id, measure, per, moment(from), moment(to)), nil)
}

func (a *app) badRange(id, measure, per, from, to string) {
	a.t.Helper()
	a.refused(422, "bad_range", "GET", historyPath(id, measure, per, moment(from), moment(to)), nil)
}

func TestRule14ReadingsAtEachFullAndHalfHourByDeviceNumber(t *testing.T) {
	a := start(t)
	a.forward(at("09:29:59"))
	expect(t, len(topic(t, rules.Readings)), 2)
	a.forward(at("10:00"))
	got := []any{}
	for _, one := range topic(t, rules.Readings) {
		got = append(got, []any{one.value["id"], one.key, one.value["measured_at"]})
	}
	expect(t, got, []any{
		[]any{"rd_1", thermostat, at("09:00")}, []any{"rd_2", meter, at("09:00")}, []any{"rd_3", thermostat, at("09:30")},
		[]any{"rd_4", meter, at("09:30")}, []any{"rd_5", thermostat, at("10:00")}, []any{"rd_6", meter, at("10:00")},
	})
}

func TestRule15TheHistoryHasEachReadingOnce(t *testing.T) {
	a := start(t)
	a.forward(at("09:30"))
	a.happen("reading_twice", thermostat)
	a.happen("reading_twice", thermostat)
	a.happen("offline", thermostat)
	a.forward(at("10:40"))
	a.happen("online", thermostat)
	a.happen("reading_twice", thermostat)
	points := list(a.history(thermostat, "temperature", "reading", at("09:00"), at("11:00")), "points")
	expect(t, pick(points, "measured_at"), []string{at("09:00"), at("09:30"), at("10:00"), at("10:30")})
	expect(t, pick(points, "received_at"), []string{at("09:00"), at("09:30"), at("10:40"), at("10:40")})
	ids := []any{}
	for _, one := range topic(t, rules.Readings) {
		if one.key == thermostat {
			ids = append(ids, one.value["id"])
		}
	}
	expect(t, ids, []string{"rd_1", "rd_3", "rd_3", "rd_3", "rd_5", "rd_7", "rd_7"})
}

func TestRule16TheLimitsOfAPeriod(t *testing.T) {
	a := start(t)
	a.forward("2027-03-27T12:00:00+01:00")
	a.forward("2028-03-27T12:00:00+02:00")
	for _, one := range []struct{ per, from, most, over string }{
		{"reading", "2027-06-01T09:00:07+02:00", "2027-06-08T10:00:07+02:00", "2027-06-08T10:00:08+02:00"},
		{"hour", "2027-06-01T09:00:00+02:00", "2027-07-02T10:00:00+02:00", "2027-07-02T11:00:00+02:00"},
		{"day", "2027-03-27T00:00:00+01:00", "2028-03-27T00:00:00+02:00", "2028-03-28T00:00:00+02:00"},
	} {
		a.history(thermostat, "temperature", one.per, one.from, one.most)
		a.history(meter, "energy_wh", one.per, one.from, one.most)
		a.badRange(thermostat, "temperature", one.per, one.from, one.over)
	}
	now := "2028-03-27T12:00:00+02:00"
	a.history(thermostat, "temperature", "reading", "2028-03-27T11:59:59+02:00", "2028-03-27T12:00:00+02:00")
	a.badRange(thermostat, "temperature", "reading", now, "2028-03-27T13:00:00+02:00")
	a.badRange(thermostat, "temperature", "reading", "2028-03-27T11:00:00+02:00", "2028-03-27T11:00:00+02:00")
	a.badRange(thermostat, "temperature", "reading", "2028-03-27T11:00:00+02:00", "2028-03-27T10:00:00+02:00")
	a.badRange(thermostat, "temperature", "hour", "2028-03-27T10:30:00+02:00", "2028-03-27T11:00:00+02:00")
	a.badRange(thermostat, "temperature", "hour", "2028-03-27T10:00:00+02:00", "2028-03-27T11:00:01+02:00")
	a.badRange(thermostat, "temperature", "day", "2028-03-26T01:00:00+01:00", "2028-03-27T00:00:00+02:00")
	a.badRange(thermostat, "temperature", "day", "2028-03-26T00:00:00Z", "2028-03-27T00:00:00Z")
	a.refused(422, "bad_range", "GET", historyPath(thermostat, "temperature", "reading", moment(at("08:59:59")), moment(at("10:00"))), nil)
	a.history(thermostat, "temperature", "reading", at("09:00"), at("10:00"))
}

func TestRule16OnlyTheMetersDaysGoBackFurther(t *testing.T) {
	a := open(t, newDatabase(t), startingData(t))
	first, begin := "2026-12-01T00:00:00+01:00", "2027-03-08T00:00:00+01:00"
	got := a.history(meterOf(a), "energy_wh", "day", first, "2026-12-03T00:00:00+01:00")
	expect(t, got["points"], []record{
		{"from": first, "to": "2026-12-02T00:00:00+01:00", "readings": 0, "missing": 0, "used_wh": 3347},
		{"from": "2026-12-02T00:00:00+01:00", "to": "2026-12-03T00:00:00+01:00", "readings": 0, "missing": 0, "used_wh": 3664},
	})
	a.badRange(meterOf(a), "energy_wh", "day", "2026-11-30T00:00:00+01:00", "2026-12-03T00:00:00+01:00")
	a.badRange(meterOf(a), "energy_wh", "hour", "2027-03-07T23:00:00+01:00", "2027-03-08T02:00:00+01:00")
	a.badRange("dv_1", "temperature", "day", "2027-03-07T00:00:00+01:00", "2027-03-09T00:00:00+01:00")
	a.history("dv_1", "temperature", "day", begin, "2027-03-09T00:00:00+01:00")
	a.history(meterOf(a), "energy_wh", "hour", begin, "2027-03-08T02:00:00+01:00")
}

// meterOf finds the meter by its kind.
func meterOf(a *app) string {
	a.t.Helper()
	for _, one := range list(a.call("GET", "/home", nil), "devices") {
		if one["kind"] == "meter" {
			return one["id"].(string)
		}
	}
	a.t.Fatal("there is no meter")
	return ""
}

func TestRule16AReadingOfNowAtAFullHour(t *testing.T) {
	a := start(t)
	a.forward(at("11:00"))
	points := list(a.history(thermostat, "humidity", "hour", at("10:00"), at("12:00")), "points")
	expect(t, points, []record{
		{"from": at("10:00"), "to": at("11:00"), "readings": 2, "missing": 0, "average": 50, "lowest": 50, "highest": 50},
		{"from": at("11:00"), "to": at("11:00"), "readings": 1, "missing": 0, "average": 50, "lowest": 50, "highest": 50},
	})
	// When the period ends now, the reading of now is not in it.
	got := a.history(thermostat, "humidity", "hour", at("10:00"), at("11:00"))
	expect(t, []any{len(list(got, "points")), got["whole"].(record)["readings"]}, []int{1, 2})
	expect(t, len(list(a.history(meter, "energy_wh", "hour", at("10:00"), at("12:00")), "points")), 1)
	a.forward(at("11:10"))
	points = list(a.history(thermostat, "humidity", "hour", at("11:00"), at("15:00")), "points")
	expect(t, []any{len(points), points[0]["from"], points[0]["to"]}, []any{1, at("11:00"), at("11:10")})
}

// The use from 9 to 18 is 90 W, so 45 Wh each half hour, with nothing else on.
func TestRule17And19EnergyOfAPeriod(t *testing.T) {
	a := start(t)
	a.forward(at("11:00"))
	got := a.history(meter, "energy_wh", "hour", at("09:00"), at("11:00"))
	expect(t, got["whole"], record{"from": at("09:00"), "to": at("11:00"), "readings": 5, "missing": 0, "used_wh": 180})
	expect(t, got["points"], []record{
		{"from": at("09:00"), "to": at("10:00"), "readings": 3, "missing": 0, "used_wh": 90},
		{"from": at("10:00"), "to": at("11:00"), "readings": 3, "missing": 0, "used_wh": 90},
	})
	single := a.history(meter, "energy_wh", "reading", at("09:30"), at("10:30"))
	expect(t, single["points"], []record{
		{"reading_id": "rd_4", "measured_at": at("09:30"), "received_at": at("09:30"), "value": 1045},
		{"reading_id": "rd_6", "measured_at": at("10:00"), "received_at": at("10:00"), "value": 1090},
	})
	expect(t, single["whole"], record{"from": at("09:30"), "to": at("10:30"), "readings": 3, "missing": 0, "used_wh": 90})
}

func TestRule17APointWithNoReadingHasNull(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.forward(at("11:10"))
	got := a.history(thermostat, "temperature", "hour", at("10:00"), at("12:00"))
	expect(t, got["points"], []record{
		{"from": at("10:00"), "to": at("11:00"), "readings": 0, "missing": 2, "average": nil, "lowest": nil, "highest": nil},
		{"from": at("11:00"), "to": at("11:10"), "readings": 0, "missing": 1, "average": nil, "lowest": nil, "highest": nil},
	})
	expect(t, got["whole"], record{"from": at("10:00"), "to": at("11:10"), "readings": 0, "missing": 3, "average": nil, "lowest": nil, "highest": nil})
	expect(t, a.history(thermostat, "temperature", "reading", at("10:00"), at("12:00"))["points"], []any{})
}

// 20, 20.4 (09:30) and 20.5 (10:00) after a target of 20.5: two make 20.2, all three 20.3.
func TestRule18AnAverageIsRoundedAHalfUpwards(t *testing.T) {
	a := start(t)
	a.command(thermostat, "set_target", record{"target": 20.5})
	a.forward(at("11:00"))
	whole := a.history(thermostat, "temperature", "reading", at("09:30"), at("10:30"))["whole"].(record)
	// 20.4 and 20.5 are 20.45.
	expect(t, []any{whole["average"], whole["lowest"], whole["highest"]}, []any{20.5, 20.4, 20.5})
	whole = a.history(thermostat, "temperature", "hour", at("09:00"), at("11:00"))["whole"].(record)
	// 20, 20.4, 20.5 and 20.5 are 20.35. Of the hours' averages 20.2 and 20.5 it would be the same, but not of three readings.
	expect(t, whole["average"], 20.4)
	// 20, 20.4 and 20.5 are 20.3; over the averages 20.2 and 20.5 it would be 20.35.
	whole = a.history(thermostat, "temperature", "reading", at("09:00"), at("10:30"))["whole"].(record)
	expect(t, whole["average"], 20.3)
}

func TestRule19AMissingReadingMovesUseToALaterPoint(t *testing.T) {
	a := start(t)
	a.forward(at("09:30"))
	a.happen("offline", meter)
	// 48 readings are kept, so those of 10:00, 10:30 and 11:00 are lost.
	a.forward("2027-03-23T11:00:00+01:00")
	a.happen("online", meter)
	got := a.history(meter, "energy_wh", "hour", at("09:00"), at("13:00"))
	expect(t, got["points"], []record{
		{"from": at("09:00"), "to": at("10:00"), "readings": 2, "missing": 1, "used_wh": 45},
		{"from": at("10:00"), "to": at("11:00"), "readings": 0, "missing": 3, "used_wh": 0},
		{"from": at("11:00"), "to": at("12:00"), "readings": 2, "missing": 1, "used_wh": 225},
		{"from": at("12:00"), "to": at("13:00"), "readings": 3, "missing": 0, "used_wh": 90},
	})
	expect(t, got["whole"], record{"from": at("09:00"), "to": at("13:00"), "readings": 6, "missing": 3, "used_wh": 360})
}

func TestRule20MissingCountsOnlyUpToNow(t *testing.T) {
	a := start(t)
	a.happen("offline", meter)
	a.happen("offline", thermostat)
	a.forward(at("10:00"))
	whole := a.history(meter, "energy_wh", "hour", at("09:00"), at("20:00"))["whole"]
	expect(t, whole, record{"from": at("09:00"), "to": at("10:00"), "readings": 1, "missing": 2, "used_wh": 0})
	warm := a.history(thermostat, "temperature", "hour", at("09:00"), at("20:00"))["whole"].(record)
	expect(t, []any{warm["readings"], warm["missing"]}, []int{1, 2})
	warm = a.history(thermostat, "temperature", "hour", at("09:00"), at("10:00"))["whole"].(record)
	expect(t, []any{warm["readings"], warm["missing"]}, []int{1, 1})
	a.happen("online", meter)
	whole = a.history(meter, "energy_wh", "hour", at("09:00"), at("20:00"))["whole"]
	expect(t, whole, record{"from": at("09:00"), "to": at("10:00"), "readings": 3, "missing": 0, "used_wh": 90})
}

func TestHistoryRefusesInTheOrderOfTheErrors(t *testing.T) {
	a := start(t)
	a.forward(at("12:00"))
	from, to := inQuery(moment(at("11:00"))), inQuery(moment(at("09:30")))
	query := func(measure, per, more string) string {
		return fmt.Sprintf("/history?measure=%s&per=%s&from=%s&to=%s%s", measure, per, from, to, more)
	}
	a.refused(400, "malformed", "GET", "/devices/dv_99"+query("energy_wh", "week", ""), nil)
	a.refused(400, "malformed", "GET", "/devices/dv_99"+query("pressure", "hour", ""), nil)
	a.refused(400, "malformed", "GET", "/devices/dv_99"+query("energy_wh", "hour", "&page=1"), nil)
	a.refused(404, "not_found", "GET", "/devices/dv_99"+query("energy_wh", "hour", ""), nil)
	a.refused(422, "cannot_do", "GET", "/devices/"+light+query("energy_wh", "hour", ""), nil)
	a.refused(422, "bad_range", "GET", "/devices/"+meter+query("energy_wh", "hour", ""), nil)
}

// The night when the clocks go forward has 23 hours, and 02:00 to 03:00 is not there.
func TestRule16TheClockChangeOf28March(t *testing.T) {
	a := start(t)
	a.forward("2027-03-29T12:00:00+02:00")
	days := a.history(meter, "energy_wh", "day", "2027-03-27T00:00:00+01:00", "2027-03-30T00:00:00+02:00")
	// In Wh: 7 x 60 + 2 x 250 + 9 x 90 + 3 x 330 + 3 x 150 = 3170, less an hour at 60 W on the 28th. The 29th has 7 x 60 + 2 x 250 + 3 x 90.
	expect(t, days["points"], []record{
		{"from": "2027-03-27T00:00:00+01:00", "to": "2027-03-28T00:00:00+01:00", "readings": 49, "missing": 0, "used_wh": 3170},
		{"from": "2027-03-28T00:00:00+01:00", "to": "2027-03-29T00:00:00+02:00", "readings": 47, "missing": 0, "used_wh": 3110},
		{"from": "2027-03-29T00:00:00+02:00", "to": "2027-03-29T12:00:00+02:00", "readings": 25, "missing": 0, "used_wh": 1190},
	})
	hours := list(a.history(thermostat, "humidity", "hour", "2027-03-28T00:00:00+01:00", "2027-03-29T00:00:00+02:00"), "points")
	expect(t, len(hours), 23)
	expect(t, []any{hours[1]["from"], hours[1]["to"], hours[2]["from"]}, []string{"2027-03-28T01:00:00+01:00", "2027-03-28T03:00:00+02:00", "2027-03-28T03:00:00+02:00"})
	single := list(a.history(thermostat, "humidity", "reading", "2027-03-28T01:30:00+01:00", "2027-03-28T04:00:00+02:00"), "points")
	expect(t, pick(single, "measured_at"), []string{"2027-03-28T01:30:00+01:00", "2027-03-28T03:00:00+02:00", "2027-03-28T03:30:00+02:00"})
	// From 06:00 summer time, rule 23 adds 4.
	damp := list(a.history(thermostat, "humidity", "hour", "2027-03-28T05:00:00+02:00", "2027-03-28T07:00:00+02:00"), "points")
	expect(t, pick(damp, "average"), []int{50, 54})
}
