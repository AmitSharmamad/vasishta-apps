package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"hearth/src/rules"
	"hearth/src/store"
)

func limited(t *testing.T) context.Context {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(stop)
	return ctx
}

// Point 4 of what must always hold: the times never go back, and no record is there twice.
func TestHolds4RecordsAreInOrder(t *testing.T) {
	a := open(t, newDatabase(t), busy())
	a.happen("offline", thermostat)
	a.forward("2027-03-23T12:00:00+01:00")
	a.happen("online", thermostat)
	a.happen("reading_twice", meter)
	for name, records := range everyTopic(t) {
		ids := map[any]int{}
		for place, one := range records {
			ids[one.value["id"]]++
			if one.offset != int64(place) || place > 0 && one.at.Before(records[place-1].at) || one.key != one.value["device_id"] {
				t.Errorf("%s %d: %v", name, place, one)
			}
		}
		if name != rules.Readings {
			expect(t, len(ids), len(records))
		} else {
			expect(t, len(ids), len(records)-1)
		}
	}
}

func TestReadingFromATime(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.forward(at("11:00"))
	a.forward(at("11:10"))
	a.happen("online", thermostat)
	a.forward(at("11:30"))
	ctx := limited(t)
	for _, one := range []struct {
		since string
		first any
	}{
		{at("09:00"), "rd_1"}, {at("09:00:01"), "rd_4"}, {at("11:10"), "rd_3"}, {at("11:10:01"), "rd_11"},
	} {
		from := kgo.NewOffset().AfterMilli(moment(one.since) * 1000)
		client := reader(t, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{rules.Readings: {0: from}}))
		got := client.PollFetches(ctx)
		if err := got.Err(); err != nil {
			t.Fatal(err)
		}
		first := read(t, got.Records()[0])
		expect(t, first.value["id"], one.first)
		client.Close()
	}
}

// A group goes on where it stopped, two members share the topics, and records that come are handed on once.
func TestAGroupGoesOnWhereItStopped(t *testing.T) {
	a := open(t, newDatabase(t), busy())
	a.forward(at("12:00"))
	ctx := limited(t)
	name := fmt.Sprintf("group %d", time.Now().UnixNano())
	taken := map[string]int{}
	take := func(want int) {
		t.Helper()
		group := reader(t, kgo.ConsumerGroup(name), kgo.ConsumeTopics(rules.Topics...), kgo.DisableAutoCommit(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
		for count := 0; count < want; {
			got := group.PollFetches(ctx)
			if err := got.Err(); err != nil {
				t.Fatal(err)
			}
			got.EachRecord(func(one *kgo.Record) { taken[fmt.Sprint(one.Topic, one.Offset)]++ })
			count += got.NumRecords()
		}
		if err := group.CommitUncommittedOffsets(ctx); err != nil {
			t.Fatal(err)
		}
		group.Close()
	}
	held := func() int {
		sum := 0
		for _, count := range everyCount(t) {
			sum += count
		}
		return sum
	}
	first := held()
	take(first)
	a.forward("2027-03-23T12:00:00+01:00")
	take(held() - first)
	expect(t, len(taken), held())
	for where, count := range taken {
		if count != 1 {
			t.Errorf("%s came %d times", where, count)
		}
	}
	if groups, err := kadm.NewClient(reader(t)).ListGroups(ctx); err != nil || len(groups) == 0 {
		t.Error(groups, err)
	}
}

func TestTheReaderIsRefusedAllButReading(t *testing.T) {
	a := open(t, newDatabase(t), busy())
	a.forward(at("12:00"))
	before := everyTopic(t)
	ctx := limited(t)
	client := reader(t)
	admin := kadm.NewClient(client)
	refused := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("the reader can %s", what)
		}
	}
	for _, name := range rules.Topics {
		refused("write to "+name, client.ProduceSync(ctx, &kgo.Record{Topic: name, Value: []byte("{}")}).FirstErr())
		_, err := admin.DeleteTopic(ctx, name)
		refused("delete "+name, err)
		gone, err := admin.DeleteRecords(ctx, kadm.OffsetsFromRecords(kgo.Record{Topic: name, Offset: 1}))
		if err == nil {
			err = gone[name][0].Err
		}
		refused("cut off "+name, err)
		altered, err := admin.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: kadm.StringPtr("1")}}, name)
		if err == nil {
			err = altered[0].Err
		}
		refused("change "+name, err)
		more, err := admin.CreatePartitions(ctx, 1, name)
		if err == nil {
			err = more[name].Err
		}
		refused("add a partition to "+name, err)
	}
	_, err := admin.CreateTopic(ctx, 1, 1, nil, "mine")
	refused("make a topic", err)
	scrams, err := admin.AlterUserSCRAMs(ctx, nil, []kadm.UpsertSCRAM{{User: store.Reader, Mechanism: kadm.ScramSha256, Iterations: 4096, Password: "other"}})
	if err == nil {
		err = scrams.Error()
	}
	refused("change a password", err)
	rights := kadm.NewACLs().Allow("User:" + store.Reader).AllowHosts().Topics(rules.Topics...).Operations(kadm.OpWrite).ResourcePatternType(kadm.ACLPatternLiteral)
	made, err := admin.CreateACLs(ctx, rights)
	if err == nil {
		err = made[0].Err
	}
	refused("give itself rights", err)
	sameRecords(t, everyTopic(t), before)
}

func TestAWrongOrMissingSignInIsRefused(t *testing.T) {
	start(t)
	ask := func(options ...kgo.Opt) error {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		client, err := kgo.NewClient(append(options, kgo.SeedBrokers(kafka), kgo.RequestRetries(0))...)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		answer, err := kmsg.NewPtrMetadataRequest().RequestWith(ctx, client)
		if err == nil && len(answer.Topics) == 0 {
			return fmt.Errorf("it shows nothing")
		}
		return err
	}
	with := func(user, password string) sasl.Mechanism {
		return scram.Auth{User: user, Pass: password}.AsSha256Mechanism()
	}
	if err := ask(kgo.SASL(with(store.Reader, readerPassword))); err != nil {
		t.Fatal(err)
	}
	for name, options := range map[string][]kgo.Opt{
		"no sign-in":          {},
		"a wrong password":    {kgo.SASL(with(store.Reader, "wrong"))},
		"no password":         {kgo.SASL(with(store.Reader, " "))},
		"an unknown user":     {kgo.SASL(with("nobody", readerPassword))},
		"the REST key":        {kgo.SASL(with(store.Reader, key))},
		"the writer's name":   {kgo.SASL(with("hearth", readerPassword))},
		"a plain password":    {kgo.SASL(plain.Auth{User: store.Reader, Pass: readerPassword}.AsMechanism())},
		"the right name only": {kgo.SASL(with("hearth-reader ", readerPassword))},
	} {
		if err := ask(options...); err == nil {
			t.Errorf("%s is let in", name)
		}
	}
}

// Nothing is thrown away by age or size, and each topic has one partition.
func TestTheTopicsKeepAll(t *testing.T) {
	start(t)
	ctx := limited(t)
	admin := kadm.NewClient(writing(t))
	topics, err := admin.ListTopics(ctx, rules.Topics...)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := admin.DescribeTopicConfigs(ctx, rules.Topics...)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range rules.Topics {
		expect(t, len(topics[name].Partitions), 1)
		found, err := settings.On(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range found.Configs {
			if (one.Key == "retention.ms" || one.Key == "retention.bytes") && one.MaybeValue() != "-1" || one.Key == "cleanup.policy" && one.MaybeValue() != "delete" {
				t.Errorf("%s: %s is %s", name, one.Key, one.MaybeValue())
			}
		}
	}
}

// A reader that stayed connected over a reset, and one that connects anew.
func TestAfterAResetANewReaderFindsTheStartingRecords(t *testing.T) {
	a := open(t, newDatabase(t), busy())
	want := everyTopic(t)
	for range 3 {
		a.forward("2027-03-24T12:00:00+01:00")
		a.control("POST", "/reset", nil)
		sameRecords(t, everyTopic(t), want)
	}
}

func sameRecords(t *testing.T, got, want map[string][]published) {
	t.Helper()
	for _, name := range rules.Topics {
		expect(t, len(got[name]), len(want[name]))
		for place, one := range got[name] {
			expect(t, []any{one.offset, one.key, one.at.UnixMilli(), one.value}, []any{place, want[name][place].key, want[name][place].at.UnixMilli(), want[name][place].value})
		}
	}
}

// REST, history and the topics tell the same of one device.
func TestAllThreeWaysAgree(t *testing.T) {
	a := open(t, newDatabase(t), startingData(t))
	a.forward("2027-03-28T12:00:00+02:00")
	last, count := map[string]record{}, map[string]int{}
	for _, one := range topic(t, rules.Readings) {
		if before := last[one.key]; before == nil || before["id"] != one.value["id"] {
			count[one.key]++
		}
		last[one.key] = one.value
	}
	states := map[string]any{}
	for _, one := range topic(t, rules.Events) {
		states[one.key] = one.value["state"]
	}
	for _, one := range list(a.call("GET", "/home", nil), "devices") {
		id, state := one["id"].(string), one["state"].(record)
		for _, measure := range measures[one["kind"].(string)] {
			expect(t, []any{state[measure], state["measured_at"]}, []any{last[id][measure], last[id]["measured_at"]})
			points := list(a.history(id, measure, "reading", "2027-03-22T00:00:00+01:00", "2027-03-28T13:00:00+02:00"), "points")
			newest := points[len(points)-1]
			expect(t, []any{newest["reading_id"], newest["value"], newest["measured_at"]}, []any{last[id]["id"], last[id][measure], last[id]["measured_at"]})
			whole := a.history(id, measure, "day", "2027-03-08T00:00:00+01:00", "2027-03-29T00:00:00+02:00")["whole"].(record)
			expect(t, whole["readings"], count[id])
		}
		if told, has := states[id]; has && len(measures[one["kind"].(string)]) == 0 {
			expect(t, state, told)
		}
	}
	expect(t, len(topic(t, rules.Alerts)), len(a.alerts("")))
}
