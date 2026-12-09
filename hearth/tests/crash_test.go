package tests

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"hearth/src/rules"
	"hearth/src/store"
)

// childEnv holds the database of a child process that moves its home on until it is killed.
const childEnv = "HEARTH_TEST_CHILD"

const (
	childEnd  = "2027-03-27T09:00:00+01:00"
	childStep = 7 * 60
)

func TestMain(m *testing.M) {
	if address := os.Getenv(childEnv); address != "" {
		if err := moveOn(address); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// moveOn steps through several days in small steps.
func moveOn(address string) error {
	ctx := context.Background()
	end, err := rules.ReadMoment(childEnd)
	if err != nil {
		return err
	}
	kept, err := store.Open(ctx, store.Settings{
		Database: address, Broker: store.Broker{Address: kafka, Password: writerPassword, ReaderPassword: readerPassword},
	})
	if err != nil {
		return err
	}
	defer kept.Close()
	for now := rules.Moment(0); now < end; {
		now, err = store.Write(ctx, kept, func(home *rules.Home) (rules.Moment, error) {
			to := min(home.Now+childStep, end)
			return to, home.Forward(to)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// busy is a home with something to tell in every topic while its time moves on.
func busy() record {
	return small(
		record{"at": "2027-03-22T09:00:00+01:00", "do": "add_rule", "name": "Warm", "measure": "temperature", "above": 20.5, "minutes": 0},
		record{"at": "2027-03-22T09:00:00+01:00", "do": "add_rule", "name": "Any", "event": "target_changed"},
		record{"at": "2027-03-22T09:00:00+01:00", "do": "washing_started", "device": washing},
		record{"at": "2027-03-22T09:00:00+01:00", "do": "away", "from": "2027-03-23T09:10:00+01:00", "until": "2027-03-25T09:10:00+01:00", "target": 24},
	)
}

func everyTopic(t *testing.T) map[string][]published {
	t.Helper()
	found := map[string][]published{}
	for _, name := range rules.Topics {
		found[name] = topic(t, name)
	}
	return found
}

func sameTopics(t *testing.T, got, want map[string][]published) {
	t.Helper()
	for _, name := range rules.Topics {
		if len(got[name]) != len(want[name]) || len(want[name]) == 0 {
			t.Fatalf("%s holds %d records, not %d", name, len(got[name]), len(want[name]))
		}
		for at, one := range got[name] {
			if one.key != want[name][at].key || !one.at.Equal(want[name][at].at) {
				t.Fatalf("%s %d is %v, not %v", name, at, one, want[name][at])
			}
			expect(t, one.value, want[name][at].value)
		}
	}
}

// The app is killed again and again at any point of its work. In the end Kafka holds what one run in a
// single step gives.
func TestAKilledAppLosesAndRepeatsNothing(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, busy())
	a.forward(childEnd)
	want, home := everyTopic(t), a.call("GET", "/home", nil)
	a.control("POST", "/reset", nil)
	a.stop()
	kills := 0
	for life := 150 * time.Millisecond; ; life += life / 12 {
		ctx, stop := context.WithTimeout(context.Background(), life)
		child := exec.CommandContext(ctx, os.Args[0])
		child.Env = append(os.Environ(), childEnv+"="+address)
		told, err := child.CombinedOutput()
		killed := ctx.Err() != nil
		stop()
		if err == nil {
			break
		}
		if !killed {
			t.Fatalf("%v: %s", err, told)
		}
		kills++
	}
	t.Logf("killed %d times", kills)
	a = open(t, address, "not used")
	sameTopics(t, everyTopic(t), want)
	expect(t, a.call("GET", "/home", nil), home)
}

// writing is a client signed in as the app, to spoil the topics with.
func writing(t *testing.T) *kgo.Client {
	t.Helper()
	made, err := kgo.NewClient(kgo.SeedBrokers(kafka), kgo.SASL(scram.Auth{User: "hearth", Pass: writerPassword}.AsSha256Mechanism()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(made.Close)
	return made
}

func TestLostTopicsAreFilledAgain(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, busy())
	a.forward("2027-03-24T09:00:00+01:00")
	want := everyTopic(t)
	a.stop()
	if _, err := kadm.NewClient(writing(t)).DeleteTopics(context.Background(), rules.Readings, rules.Alerts); err != nil {
		t.Fatal(err)
	}
	open(t, address, "not used")
	sameTopics(t, everyTopic(t), want)
}

func TestTopicsWithARecordTooManyAreMadeAnew(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, busy())
	a.forward("2027-03-24T09:00:00+01:00")
	want := everyTopic(t)
	a.stop()
	odd := &kgo.Record{Topic: rules.Events, Value: []byte("{}")}
	if err := writing(t).ProduceSync(context.Background(), odd).FirstErr(); err != nil {
		t.Fatal(err)
	}
	open(t, address, "not used")
	sameTopics(t, everyTopic(t), want)
}
