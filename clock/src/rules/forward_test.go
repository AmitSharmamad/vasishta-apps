package rules

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func at(text string) time.Time {
	read, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return read
}

func book(t *testing.T) Book {
	t.Helper()
	made, err := NewBook("2027-03-22T09:00:00", "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestEverythingDueAtOneSecondGoesOffInOrder(t *testing.T) {
	b := book(t)
	b.AddTimer("first", 60)
	if _, err := b.Forward(at("2027-03-22T08:01:00Z")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Snooze("rg_1", 59); err != nil {
		t.Fatal(err)
	}
	b.AddTimer("third", 59*60)
	for _, label := range []string{"one", "two"} {
		if _, err := b.AddAlarm(NewAlarm{Kind: "alarm", Label: label, Time: "10:00", Date: "2027-03-22"}); err != nil {
			t.Fatal(err)
		}
	}
	rang, err := b.Forward(at("2027-03-22T09:30:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	var order string
	for _, ring := range rang {
		order += ring.ID + ring.Label + ring.State + " "
	}
	if order != "rg_1firstringing rg_2oneringing rg_3tworinging rg_4thirdringing " {
		t.Fatal(order)
	}
	for _, ring := range b.Rings {
		if ring.State != Missed || !ring.EndedAt.Equal(at("2027-03-22T09:10:00Z")) {
			t.Fatal(ring)
		}
	}
	if len(b.FindAlarms("", new(bool), "")) != 2 {
		t.Fatal("an alarm that rang once is still on")
	}
}

func TestADayRingsOnceAcrossMoves(t *testing.T) {
	b := book(t)
	daily := &Repeat{Every: "day", Interval: 1}
	for _, clock := range []string{"08:00", "12:00"} {
		if _, err := b.AddAlarm(NewAlarm{Kind: "alarm", Label: clock, Time: clock, Date: "2027-03-23", Repeat: daily}); err != nil {
			t.Fatal(err)
		}
	}
	step := func(to string) []Ring {
		rang, err := b.Forward(at(to))
		if err != nil {
			t.Fatal(err)
		}
		return rang
	}
	move := func(zone string) []Ring {
		missed, err := b.Move(zone)
		if err != nil {
			t.Fatal(err)
		}
		return missed
	}
	if rang := step("2027-03-23T08:00:00Z"); len(rang) != 1 {
		t.Fatal(rang)
	}
	// 04:00 in New York: the 08:00 alarm has had its day, the other rings at noon there.
	if missed := move("America/New_York"); len(missed) != 0 {
		t.Fatal(missed)
	}
	if rang := step("2027-03-23T15:59:59Z"); len(rang) != 0 {
		t.Fatal(rang)
	}
	// 00:59 the next day in Tokyo: noon of the 23rd is jumped over.
	missed := move("Asia/Tokyo")
	if len(missed) != 1 || missed[0].SourceID != "al_2" || !missed[0].Due.Equal(at("2027-03-23T03:00:00Z")) {
		t.Fatal(missed)
	}
	if missed := move("America/New_York"); len(missed) != 0 {
		t.Fatal(missed)
	}
	if rang := step("2027-03-24T12:00:00Z"); len(rang) != 1 || rang[0].SourceID != "al_1" {
		t.Fatal(rang)
	}
}

// A move of 25 hours can jump over two days, also when the second is the last one.
func TestAMoveOverTwoDays(t *testing.T) {
	b, err := NewBook("2027-03-22T09:30:00", "Pacific/Pago_Pago")
	if err != nil {
		t.Fatal(err)
	}
	until := "2027-03-23"
	daily := &Repeat{Every: "day", Interval: 1, Until: &until}
	if _, err := b.AddAlarm(NewAlarm{Kind: "alarm", Label: "x", Time: "10:00", Date: "2027-03-22", Repeat: daily}); err != nil {
		t.Fatal(err)
	}
	missed, err := b.Move("Pacific/Kiritimati")
	if err != nil || len(missed) != 2 || b.Alarms[0].On || *b.Alarms[0].LastDay != until {
		t.Fatal(missed, err, b.Alarms)
	}
}

// One big step and many small ones give the same data, through both clock changes.
func TestOneStepOrManyGiveTheSameData(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		one, err := NewBook("2027-03-22T09:00:00", "Europe/Berlin")
		if err != nil {
			t.Fatal(err)
		}
		for n := range rapid.IntRange(1, 6).Draw(t, "alarms") {
			name := fmt.Sprint(n)
			until := "2027-11-10"
			alarm, err := one.AddAlarm(NewAlarm{
				Kind: rapid.SampledFrom([]string{"alarm", "reminder"}).Draw(t, "kind"+name), Label: "x",
				Time: rapid.SampledFrom([]string{"00:00", "02:00", "02:30", "03:00", "23:59"}).Draw(t, "time"+name),
				Date: "2027-03-23",
				Repeat: &Repeat{
					Every:    rapid.SampledFrom([]string{"day", "week", "month"}).Draw(t, "every"+name),
					Interval: rapid.IntRange(1, 3).Draw(t, "interval"+name), Until: &until,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			skip := rapid.Bool().Draw(t, "skip"+name)
			if _, err := one.ChangeAlarm(alarm.ID, AlarmChange{SkipNext: &skip}); err != nil {
				t.Fatal(err)
			}
		}
		one.AddTimer("x", rapid.IntRange(1, 86400).Draw(t, "seconds"))
		many := one.Copy()
		end := at("2027-11-20T00:00:00Z")
		whole, err := one.Forward(end)
		if err != nil {
			t.Fatal(err)
		}
		parts := 0
		for many.Now.Before(end) {
			to := many.Now.Add(time.Duration(rapid.IntRange(1, 40*86400).Draw(t, "step")) * time.Second)
			if to.After(end) {
				to = end
			}
			rang, err := many.Forward(to)
			if err != nil {
				t.Fatal(err)
			}
			parts += len(rang)
		}
		first, _ := json.Marshal(one)
		second, _ := json.Marshal(many)
		if string(first) != string(second) || len(whole) != parts {
			t.Fatalf("%s\n%s", first, second)
		}
		for _, alarm := range one.Alarms {
			if alarm.On {
				t.Fatalf("still on after its end: %v", alarm)
			}
		}
	})
}
