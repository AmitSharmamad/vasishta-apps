package rules

import (
	"reflect"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// used is the meter's use since the home began.
func used(h *Home) int64 { return h.Devices[7].Energy/wattHour - 1000 }

// From 07:00 to 09:00 the rest of the flat takes 250 W. The other numbers stand in rule 24.
func TestTheMeterCounts(t *testing.T) {
	h := small()
	h.Devices[1].Air = 170 // Nothing heats.
	on := true
	_, err := h.Command("dv_4", Order{Action: SetLight, On: &on}, User)
	must(t, err)
	must(t, h.Forward(beginning+hour))
	if got := used(h); got != 250+5 {
		t.Fatal(got)
	}
	must(t, h.Forward(beginning+hour+7))
	must(t, h.Happen(Happening{Name: WashingStarted, DeviceID: "dv_7"}))
	must(t, h.Forward(beginning+3*hour))
	if got := used(h); got != 250+5+250+5+90+5+900 {
		t.Fatal(got)
	}
	if done := h.Events[len(h.Events)-1]; done.Type != WashingDone || done.At != beginning+2*hour+step+7 {
		t.Fatal(done)
	}
	must(t, h.Happen(Happening{Name: Turned, DeviceID: "dv_1", Target: 209}))
	must(t, h.Forward(beginning+6*hour))
	if got := used(h); got != 1505+3*95+3*10 {
		t.Fatal(got, "with three half hours of the pump")
	}
}

func TestTheAirMoves(t *testing.T) {
	h := small()
	air := func(want ...Tenths) {
		t.Helper()
		for _, one := range want {
			must(t, h.Forward(h.Now+step))
			if h.Devices[0].Air != one {
				t.Fatalf("at %s it is %s and not %s", h.Now, h.Devices[0].Air, one)
			}
		}
	}
	must(t, h.Happen(Happening{Name: Turned, DeviceID: "dv_1", Target: 210}))
	air(204, 208, 210, 210)
	must(t, h.Happen(Happening{Name: Turned, DeviceID: "dv_1", Target: 205}))
	air(208, 206, 205, 205)
	must(t, h.Happen(Happening{Name: Opened, DeviceID: "dv_3"}))
	air(195, 185, 175, 165, 155, 145, 135, 125, 120, 110) // Outside it is 12 °C until 16:00, then 11.
}

func TestAnAwayPeriod(t *testing.T) {
	h := small()
	must(t, h.Happen(Happening{Name: Offline, DeviceID: "dv_2"}))
	must(t, h.SetAway(h.Now+hour, h.Now+5*hour, 160))
	must(t, h.Forward(beginning+3*hour))
	if h.Devices[0].Reported.Target != 160 || h.Devices[1].Really.Target != 170 {
		t.Fatal(h.Devices)
	}
	must(t, h.Happen(Happening{Name: Turned, DeviceID: "dv_1", Target: 250}))
	must(t, h.Forward(beginning+5*hour))
	if h.Devices[0].Reported.Target != 200 || h.Away != nil {
		t.Fatal(h.Devices[0], h.Away)
	}
	var statuses []string
	for _, one := range h.Commands {
		statuses = append(statuses, one.DeviceID+" "+one.Status+" "+one.By)
	}
	want := []string{"dv_1 done away", "dv_2 failed away", "dv_1 done away", "dv_2 waiting away"}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatal(statuses)
	}
}

func TestWhatIsLostWhileOffline(t *testing.T) {
	h := small()
	must(t, h.Happen(Happening{Name: Offline, DeviceID: "dv_1"}))
	must(t, h.Forward(beginning+30*hour))
	must(t, h.Happen(Happening{Name: Online, DeviceID: "dv_1"}))
	found, err := h.History(Asked{"dv_1", Temperature, PerReading, beginning, beginning + 31*hour})
	must(t, err)
	if whole := found.Whole.(Weather); whole.Readings != 1+48 || whole.Missing != 12 {
		t.Fatal(whole)
	}
	if first := found.Points[1].(Point); first.MeasuredAt != beginning+6*hour+step || first.ReceivedAt != h.Now {
		t.Fatal(first)
	}
}

// What was done to an offline device is told at once when it is back, in the order of rule 13.
func TestEventsWhenADeviceIsBack(t *testing.T) {
	h := small()
	must(t, h.Happen(Happening{Name: Offline, DeviceID: "dv_5"}))
	for _, name := range []string{Opened, BatteryLow, Closed, Opened} {
		must(t, h.Happen(Happening{Name: name, DeviceID: "dv_5"}))
	}
	_, err := h.Command("dv_5", Order{Action: LockIt}, User)
	must(t, err)
	must(t, h.Happen(Happening{Name: Online, DeviceID: "dv_5"}))
	var types []string
	for _, one := range h.Events {
		types = append(types, one.Type)
	}
	if want := []string{DeviceLost, DeviceBack, BatteryLow, Unlocked, Opened}; !reflect.DeepEqual(types, want) {
		t.Fatal(types)
	}
	if h.Commands[0].Status != failed || h.Commands[0].Reason == nil {
		t.Fatal(h.Commands[0])
	}
}

// The 48 readings an offline device keeps are enough for the longest rule, at the next reading.
func TestTheLongestRuleAfterALongTimeOffline(t *testing.T) {
	for offline, want := range map[Moment]Moment{23 * hour: 24 * hour, 24 * hour: 24*hour + step, 40 * hour: 40*hour + step} {
		h := small()
		measure, minutes, limit, device := Temperature, 24*60, Tenths(150), "dv_1"
		_, err := h.AddRule(NewRule{Name: "Warm", DeviceID: &device, Measure: &measure, Above: &limit, Minutes: &minutes})
		must(t, err)
		must(t, h.Happen(Happening{Name: Offline, DeviceID: device}))
		must(t, h.Forward(beginning+offline+minute))
		must(t, h.Happen(Happening{Name: Online, DeviceID: device}))
		must(t, h.Forward(beginning+3*day))
		if len(h.Alerts) != 1 || h.Alerts[0].At != beginning+want {
			t.Errorf("offline for %d hours: %+v", offline/hour, h.Alerts)
		}
	}
}
